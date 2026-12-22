// P3-06 performance profile. Extends Codex's tests/load/k6 profiles (which use
// one shared token and one rider) with per-actor tokens seeded through the
// eval hook, open-loop arrival rates and p50/p95/p99 summaries. Run in-network
// against an isolated EVAL_MODE stack (scripts/p3/run_perf.sh):
//
//   k6 run -e BASE_URL=http://api:8080 -e WEBHOOK_SECRET=... -e PHASE=orders -e RATE=20 -e DURATION=60s p3-perf.js
//
// PHASE: orders (create + signed payment), gps (location pings spread across
// RIDERS riders), offers (offer polling across RIDERS riders), support
// (deterministic grounded support questions on seeded orders), track_snapshot
// (GET /api/orders/{id}: canonical read path). Each phase reports its own
// trend; nothing is extrapolated beyond the measured rate.
import http from 'k6/http';
import crypto from 'k6/crypto';
import { check } from 'k6';
import { Trend, Counter } from 'k6/metrics';

const BASE = __ENV.BASE_URL || 'http://api:8080';
const PHASE = __ENV.PHASE || 'orders';
const RATE = parseInt(__ENV.RATE || '20', 10);
const DURATION = __ENV.DURATION || '60s';
const RIDERS = parseInt(__ENV.RIDERS || '100', 10);
const SECRET = __ENV.WEBHOOK_SECRET || '';

const opLatency = new Trend('op_latency_ms', true);
const opFailures = new Counter('op_failures');

export const options = {
  scenarios: {
    [PHASE]: {
      executor: 'constant-arrival-rate', rate: RATE, timeUnit: '1s', duration: DURATION,
      preAllocatedVUs: Math.max(20, RATE * 2), maxVUs: Math.min(1500, Math.max(200, RATE * 4)), // capped to protect the shared VM; drops are reported
    },
  },
  summaryTrendStats: ['min', 'med', 'avg', 'p(90)', 'p(95)', 'p(99)', 'max'],
  setupTimeout: '180s',
};

function json(r) { try { return r.json(); } catch (e) { return null; } }

function sign(body) {
  const t = Math.floor(Date.now() / 1000).toString();
  return `t=${t},v1=${crypto.hmac('sha256', SECRET, `${t}.${body}`, 'hex')}`;
}

function createPaidOrder(customer, restaurant, i) {
  const body = JSON.stringify({ restaurant_id: restaurant.id, total: 499.0,
    dropoff: { lat: 12.9761 + (i % 50) * 0.0002, lng: 77.6012 }, items: [{ name: 'Load meal', quantity: 1, price: 499.0 }] });
  const r = http.post(`${BASE}/api/orders`, body, { headers: { 'Content-Type': 'application/json',
    Authorization: `Bearer ${customer.token}`, 'Idempotency-Key': `p3-${typeof __VU === "undefined" ? 0 : __VU}-${typeof __ITER === "undefined" ? "setup" : __ITER}-${i}-${Date.now()}` }, tags: { op: 'create_order' } });
  const o = json(r);
  if (r.status !== 201 || !o) { return { ok: false, create: r }; }
  const pay = JSON.stringify({ id: `evt_${o.id}`, type: 'payment.succeeded', data: { order_id: o.id, amount: 499.0 } });
  const p = http.post(`${BASE}/api/payments/webhook`, pay, { headers: { 'Content-Type': 'application/json', 'X-Signature': sign(pay) }, tags: { op: 'payment' } });
  return { ok: p.status === 200, id: o.id, create: r, pay: p };
}

export function setup() {
  const seed = http.post(`${BASE}/api/eval/actors`, JSON.stringify({ riders: RIDERS, rider_capacity: 2, restaurants: 10, customers: 200,
    near: { lat: 12.9716, lng: 77.5946 } }), { headers: { 'Content-Type': 'application/json' }, timeout: '120s' });
  const a = json(seed);
  if (seed.status !== 201 || !a) { throw new Error(`eval seed failed: ${seed.status} ${String(seed.body).slice(0, 200)}`); }
  // Riders ping once so they are fresh (and dispatchable) during the phase.
  for (const r of a.riders) {
    http.post(`${BASE}/api/riders/${r.id}/location`, JSON.stringify({ lat: 12.9716, lng: 77.5946 }),
      { headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${r.token}` }, tags: { name: 'POST /api/riders/{id}/location', op: 'setup_ping' } });
  }
  const orders = [];
  if (PHASE === 'support' || PHASE === 'track_snapshot') {
    for (let i = 0; i < 40; i++) {
      const c = a.customers[i % a.customers.length];
      const res = createPaidOrder(c, a.restaurants[i % a.restaurants.length], i);
      if (res.ok) { orders.push({ id: res.id, token: c.token }); }
    }
  }
  return { a, orders };
}

export default function (data) {
  const a = data.a;
  let r;
  const start = Date.now();
  if (PHASE === 'orders') {
    const i = __VU * 100000 + __ITER;
    const res = createPaidOrder(a.customers[i % a.customers.length], a.restaurants[i % a.restaurants.length], i);
    opLatency.add(Date.now() - start, { op: 'create_and_pay' });
    if (!res.ok) { opFailures.add(1, { op: 'create_and_pay', status: String(res.pay ? res.pay.status : res.create.status) }); }
    check(res, { 'order created and paid': (x) => x.ok });
    return;
  }
  if (PHASE === 'gps') {
    const rider = a.riders[(__VU * 7919 + __ITER) % a.riders.length];
    r = http.post(`${BASE}/api/riders/${rider.id}/location`, JSON.stringify({ lat: 12.9716 + (__ITER % 100) * 0.00001, lng: 77.5946 }),
      { headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${rider.token}` }, tags: { name: 'POST /api/riders/{id}/location', op: 'gps' } });
  } else if (PHASE === 'offers') {
    const rider = a.riders[(__VU * 7919 + __ITER) % a.riders.length];
    r = http.get(`${BASE}/api/riders/${rider.id}/offers`, { headers: { Authorization: `Bearer ${rider.token}` }, tags: { name: 'GET /api/riders/{id}/offers', op: 'offers' } });
  } else if (PHASE === 'support') {
    const o = data.orders[(__VU + __ITER) % data.orders.length];
    r = http.post(`${BASE}/api/support/ask`, JSON.stringify({ order_id: o.id, question: 'Why is my order late?' }),
      { headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${o.token}` }, tags: { op: 'support' } });
  } else if (PHASE === 'track_snapshot') {
    const o = data.orders[(__VU + __ITER) % data.orders.length];
    r = http.get(`${BASE}/api/orders/${o.id}`, { headers: { Authorization: `Bearer ${o.token}` }, tags: { name: 'GET /api/orders/{id}', op: 'order_read' } });
  }
  opLatency.add(Date.now() - start, { op: PHASE });
  const ok = r && r.status >= 200 && r.status < 300;
  if (!ok) { opFailures.add(1, { op: PHASE, status: String(r ? r.status : 0) }); }
  check(r, { [`${PHASE} 2xx`]: () => ok });
}

export function handleSummary(data) {
  const out = __ENV.SUMMARY_OUT || '/out/k6-summary.json';
  // setup_data holds the seeded actors' JWTs: never write it to evidence.
  const safe = Object.assign({}, data);
  delete safe.setup_data;
  return { [out]: JSON.stringify(safe, null, 2), stdout: '' };
}
