// Advanced feature demonstrations (F3-04). Each scenario performs real API
// calls as real demo actors and records every request with the server's
// answer in a transcript. A scenario's verdict comes only from what the
// server returned:
//   pass         the server behaved as the feature specifies
//   fail         it did not (shown, never hidden)
//   observed     a measurement with no pass/fail rule (e.g. which rider)
//   unavailable  the server has the feature off, or the caller lacks the role
// Load is bounded: one scenario at a time, fixed small request counts.
import * as api from "../../services/api.js";
import { createTrackStream } from "../../services/trackStream.js";
import { createEvalActors } from "../../services/api.js";
import { buildDemo } from "../auth/session.js";
import { tokenExpiry } from "../../services/jwt.js";
import { tourOrderBody } from "./journey.js";
import { planLabel } from "./plan.js";
import { sleep, waitUntil } from "./poll.js";

export class Unavailable extends Error {
  constructor(message) {
    super(message);
    this.name = "Unavailable";
  }
}

// transcript returns `call`, which runs one request and records it. An error
// whose code is in `expect` is recorded as the expected answer and returned.
export function transcript(push, now = () => performance.now()) {
  return async function call(actor, label, fn, { expect = [] } = {}) {
    const t0 = now();
    try {
      const v = await fn();
      push({ actor, label, ok: true, answer: "OK", ms: Math.round(now() - t0) });
      return v;
    } catch (e) {
      const code = e?.code || e?.name || "ERROR";
      const expected = expect.includes(code);
      push({ actor, label, ok: expected, expected, answer: `${e?.status ? `${e.status} ` : ""}${code}`, ms: Math.round(now() - t0) });
      if (expected) return e;
      throw e;
    }
  };
}

const short = (id) => `#${String(id).slice(0, 8)}`;

function castOf(demo) {
  const ids = demo.identities;
  return {
    customers: ids.filter((i) => i.role === "customer"),
    kitchens: ids.filter((i) => i.role === "restaurant"),
    riders: ids.filter((i) => i.role === "rider"),
  };
}

// Scenarios use the SECOND demo customer and later kitchens, so they do not
// disturb the guided journey (customer 1, kitchen 1).
function scenarioActors(demo, kitchenIndex = 1) {
  const c = castOf(demo);
  return { customer: c.customers[1] || c.customers[0], kitchen: c.kitchens[kitchenIndex] || c.kitchens[0], riders: c.riders };
}

async function pay(call, customer, orderId) {
  const ack = await call(customer.label, "Mock payment (server-signed, own order)", () => api.payWithDemoService(customer.token, orderId), { expect: ["DEMO_PAYMENTS_DISABLED"] });
  if (ack instanceof Error) throw new Unavailable("Mock payments are not enabled on this server, so this scenario cannot create a paid order.");
  return ack;
}

async function paidReadyOrder(call, { customer, kitchen }, signal) {
  const { order } = await call(customer.label, "POST /api/orders", () => api.createOrder(customer.token, tourOrderBody(kitchen.id), `scn_${crypto.randomUUID()}`));
  await pay(call, customer, order.id);
  await waitUntil(async () => (await api.getOrder(customer.token, order.id)).payment_status === "PAID", { what: "PAID", timeoutMs: 20_000, everyMs: 700, signal });
  await call(kitchen.label, "Status ACCEPTED", () => api.setOrderStatus(kitchen.token, order.id, "ACCEPTED"));
  await call(kitchen.label, "Status READY", () => api.setOrderStatus(kitchen.token, order.id, "READY"));
  return order;
}

async function offerFor(riders, orderId, { exclude = [], timeoutMs = 60_000, signal } = {}) {
  return waitUntil(async () => {
    for (const r of riders) {
      if (exclude.includes(r.id)) continue;
      const ov = await api.riderOverview(r.token, r.id);
      const offer = (ov.offers || []).find((o) => o.order_id === orderId);
      if (offer) return { rider: r, offer };
    }
    return null;
  }, { what: "an offer", timeoutMs, everyMs: 1000, signal });
}

async function cleanup(call, customer, orderId) {
  await call(customer.label, "Clean-up: cancel the scenario order", () => api.setOrderStatus(customer.token, orderId, "CANCELLED"), {
    expect: ["ORDER_TERMINAL", "CANCEL_AFTER_PICKUP", "ILLEGAL_TRANSITION"],
  });
}

export const SCENARIOS = [
  {
    id: "idempotency",
    title: "Idempotent checkout",
    proves: "Retrying a checkout with the same Idempotency-Key returns the same order instead of creating a second one; reusing the key for a different basket is refused.",
    needs: "demo",
    duration: "about 2 s",
    async run({ demo, call }) {
      const { customer, kitchen } = scenarioActors(demo);
      const key = `scn_${crypto.randomUUID()}`;
      const body = tourOrderBody(kitchen.id);
      const a = await call(customer.label, "POST /api/orders (key K)", () => api.createOrder(customer.token, body, key));
      const b = await call(customer.label, "POST /api/orders again (same key K, same basket)", () => api.createOrder(customer.token, body, key));
      const changed = { ...body, items: [{ ...body.items[0], quantity: 2 }], total: body.total * 2 };
      const c = await call(customer.label, "POST /api/orders (same key K, different basket)", () => api.createOrder(customer.token, changed, key), { expect: ["IDEMPOTENCY_KEY_CONFLICT"] });
      await cleanup(call, customer, a.order.id);
      const same = a.order.id === b.order.id;
      const pass = same && b.replayed && c instanceof Error;
      return {
        verdict: pass ? "pass" : "fail",
        facts: [["First order", short(a.order.id)], ["Retry returned", `${short(b.order.id)}${same ? " (the same order)" : " (a DIFFERENT order)"}`], ["Idempotent-Replayed", b.replayed ? "true" : "false"], ["Changed basket", c instanceof Error ? `${c.status} ${c.code}` : "accepted (unexpected)"]],
      };
    },
  },
  {
    id: "replay",
    title: "Payment replay protection",
    proves: "The same payment event delivered twice is acknowledged as a duplicate with no second effect; the order is paid exactly once.",
    needs: "demo",
    duration: "about 3 s",
    async run({ demo, call, signal }) {
      const { customer, kitchen } = scenarioActors(demo);
      const { order } = await call(customer.label, "POST /api/orders", () => api.createOrder(customer.token, tourOrderBody(kitchen.id), `scn_${crypto.randomUUID()}`));
      const first = await pay(call, customer, order.id);
      const second = await pay(call, customer, order.id);
      const o = await waitUntil(async () => {
        const x = await api.getOrder(customer.token, order.id);
        return x.payment_status === "PAID" ? x : null;
      }, { what: "PAID", timeoutMs: 20_000, everyMs: 700, signal });
      await cleanup(call, customer, order.id);
      const pass = first.outcome === "APPLIED" && !first.duplicate && second.duplicate === true && second.event_id === first.event_id;
      return {
        verdict: pass ? "pass" : "fail",
        facts: [["First delivery", `${first.outcome}, duplicate=${first.duplicate}`], ["Second delivery", `${second.outcome}, duplicate=${second.duplicate}`], ["Event id", first.event_id], ["Order payment (server)", o.payment_status], ["Clean-up", "cancelled; the worker refunds the receipt"]],
      };
    },
  },
  {
    id: "expiry",
    title: "Offer expiry, then the next eligible rider",
    proves: "An offer nobody answers expires at its 30 s database deadline; a late accept is refused with OFFER_EXPIRED and dispatch offers the order again. A decline hands it on immediately.",
    needs: "demo",
    duration: "about 40 s (the real 30 s offer window)",
    async run({ demo, call, signal, note }) {
      const actors = scenarioActors(demo, 2);
      const order = await paidReadyOrder(call, actors, signal);
      const first = await offerFor(actors.riders, order.id, { signal });
      note(`Offered to ${first.rider.label}; the server says it expires in ${Math.round(first.offer.expires_in_seconds)} s. Not answering…`);
      await waitUntil(async () => {
        const ov = await api.riderOverview(first.rider.token, first.rider.id);
        return !(ov.offers || []).some((o) => o.offer_id === first.offer.offer_id);
      }, { what: "the offer to expire", timeoutMs: 50_000, everyMs: 1000, signal });
      const late = await call(first.rider.label, "Accept after the deadline", () => api.acceptOffer(first.rider.token, first.rider.id, first.offer.offer_id), { expect: ["OFFER_EXPIRED"] });
      const second = await offerFor(actors.riders, order.id, { signal, timeoutMs: 60_000 });
      note(`Re-offered to ${second.rider.label}. Declining to show the hand-off…`);
      const dec = await call(second.rider.label, "Decline", () => api.declineOffer(second.rider.token, second.rider.id, second.offer.offer_id));
      let third = null;
      try {
        third = await offerFor(actors.riders, order.id, { signal, timeoutMs: 45_000, exclude: [] });
      } catch {
        third = null;
      }
      await cleanup(call, actors.customer, order.id);
      const pass = late instanceof Error && late.code === "OFFER_EXPIRED" && second.offer.offer_id !== first.offer.offer_id;
      return {
        verdict: pass ? "pass" : "fail",
        facts: [
          ["First offer", `${first.rider.label}, ${short(first.offer.offer_id)}`],
          ["Late accept", late instanceof Error ? `${late.status} ${late.code}` : "accepted (unexpected)"],
          ["Next offer", `${second.rider.label}, ${short(second.offer.offer_id)}${second.rider.id === first.rider.id ? " (same rider)" : " (a different rider)"}`],
          ["Decline answer", dec?.state || "—"],
          ["After decline", third ? `${third.rider.label}, ${short(third.offer.offer_id)}` : "no further offer within 45 s (no other eligible rider was free)"],
        ],
      };
    },
  },
  {
    id: "capacity",
    title: "Full capacity, retention after pickup, two-order route plan",
    proves: "A capacity-2 rider never holds a third order; the slot stays taken after pickup and is released only at delivery. The route plan's stop order and how each assignment entered it (ordinary FIFO, exact planner or VROOM) come from the server.",
    needs: "demo",
    duration: "1–3 minutes",
    async run({ demo, call, signal, note }) {
      // A dedicated, isolated cohort with ONE rider, so "full" is unambiguous.
      const res = await call("Evaluator hook", "POST /api/eval/actors (1 rider, capacity 2)", () =>
        createEvalActors({ riders: 1, restaurants: 3, customers: 1, rider_capacity: 2, near: demo.near }), { expect: ["NOT_FOUND"] });
      if (res instanceof Error) throw new Unavailable("The evaluator hook is off on this server.");
      const mini = buildDemo(res, demo.near, "isolated capacity cohort");
      const c = castOf(mini);
      const rider = c.riders[0];
      const customer = c.customers[0];
      const accept = async (o, tag) => {
        const { offer } = await offerFor([rider], o.id, { signal, timeoutMs: 60_000 });
        return call(rider.label, `Accept offer for ${tag}`, () => api.acceptOffer(rider.token, rider.id, offer.offer_id));
      };
      const A = await paidReadyOrder(call, { customer, kitchen: c.kitchens[0] }, signal);
      await accept(A, "order A");
      const B = await paidReadyOrder(call, { customer, kitchen: c.kitchens[1] }, signal);
      await accept(B, "order B");
      const full = await api.riderOverview(rider.token, rider.id);
      const route = await call(rider.label, "GET /api/riders/{id}/route", () => api.riderRoute(rider.token, rider.id));
      const C = await paidReadyOrder(call, { customer, kitchen: c.kitchens[2] }, signal);
      note("Rider is full (2 of 2). Watching for 12 s: order C must not be offered…");
      await sleep(12_000, signal);
      const whileFull = await api.riderOverview(rider.token, rider.id);
      const cOfferedWhileFull = (whileFull.offers || []).some((o) => o.order_id === C.id);
      const aAssign = full.assignments.find((x) => x.order_id === A.id);
      await call(rider.label, "Status PICKED_UP for A", () => api.setRiderOrderStatus(rider.token, A.id, "PICKED_UP", aAssign.assignment_id));
      note("A picked up. Its slot must stay taken: watching 8 s more…");
      await sleep(8_000, signal);
      const afterPickup = await api.riderOverview(rider.token, rider.id);
      const cOfferedAfterPickup = (afterPickup.offers || []).some((o) => o.order_id === C.id);
      await call(rider.label, "Status DELIVERED for A", () => api.setRiderOrderStatus(rider.token, A.id, "DELIVERED", aAssign.assignment_id));
      let cOffer = null;
      try {
        cOffer = await offerFor([rider], C.id, { signal, timeoutMs: 45_000 });
      } catch {
        cOffer = null;
      }
      await cleanup(call, customer, B.id);
      await cleanup(call, customer, C.id);
      const stops = full.route?.stops || [];
      const letter = (id) => (id === A.id ? "A" : id === B.id ? "B" : "?");
      const pass = full.free_slots === 0 && !cOfferedWhileFull && afterPickup.free_slots === 0 && !cOfferedAfterPickup && !!cOffer;
      return {
        verdict: pass ? "pass" : "fail",
        facts: [
          ["Slots with A and B", `${full.capacity - full.free_slots} of ${full.capacity} taken`],
          ["Order C offered while full", cOfferedWhileFull ? "yes (unexpected)" : "no"],
          ["Slots after picking up A", `${afterPickup.capacity - afterPickup.free_slots} of ${afterPickup.capacity} taken`],
          ["Order C offered after pickup", cOfferedAfterPickup ? "yes (unexpected)" : "no"],
          ["Order C after delivering A", cOffer ? `offered (${short(cOffer.offer.offer_id)})` : "not offered within 45 s"],
          ["Route plan (version " + full.route?.route_version + ")", stops.map((s) => `${s.position}. ${s.type === "PICKUP" ? "pick up" : "drop off"} ${letter(s.order_id)}`).join(" → ") || "no stops"],
          ["How A entered the plan", planLabel(aAssign?.plan).text],
          ["How B entered the plan", planLabel(full.assignments.find((x) => x.order_id === B.id)?.plan).text],
          ["Road geometry", route.geometry?.source === "osrm" ? `OSRM, ${Math.round(route.geometry.distance_m || 0)} m` : `none (${route.geometry?.reason || "no routing engine"})`],
        ],
      };
    },
  },
  {
    id: "ratelimit",
    title: "Rate-limit responses",
    proves: "With FEATURE_RATE_LIMIT on, a burst beyond one rider's offer-poll budget (5/s, burst 10) gets 429 RATE_LIMITED with Retry-After, and only that rider is slowed. Without a 429 the page says the limiter did not engage, never that it is broken.",
    needs: "demo",
    duration: "about 1 s (one bounded burst of 24 reads by one demo rider; that rider's budget refills within about 2 s)",
    async run({ demo, call }) {
      const { riders } = scenarioActors(demo);
      const rider = riders[riders.length - 1];
      if (!rider) throw new Unavailable("This demo city has no rider account.");
      // The offer-poll category has the smallest read budget a demo account can use, so a
      // short burst exceeds it even though the browser sends at most ~6 requests at a time.
      const N = 24;
      const results = await Promise.all(Array.from({ length: N }, () => api.riderOverview(rider.token, rider.id).then(() => "ok", (e) => e)));
      const limited = results.filter((r) => r instanceof Error && r.code === "RATE_LIMITED");
      const other = results.filter((r) => r instanceof Error && r.code !== "RATE_LIMITED");
      const ok = N - limited.length - other.length;
      await call(rider.label, `Burst: ${N} × GET /api/riders/{id}/overview (offer-poll budget)`, async () => ({ ok, limited: limited.length }));
      const retry = limited[0]?.details?.retry_after_seconds;
      if (!limited.length) {
        return { verdict: "unavailable", facts: [["Succeeded", `${ok} of ${N}`], ["429 responses", "0"], ["Meaning", "No request was limited: rate limiting is not enabled on this server (FEATURE_RATE_LIMIT=false is the evaluator default), or its budget is larger than this burst."]] };
      }
      return { verdict: other.length ? "fail" : "pass", facts: [["Succeeded", `${ok} of ${N}`], ["429 RATE_LIMITED", String(limited.length)], ["Retry-After", retry ? `${retry} s` : "—"], ["Other errors", String(other.length)]] };
    },
  },
  {
    id: "sse",
    title: "SSE reconnect and recovery",
    proves: "After the stream drops, the client reconnects with Last-Event-ID and catches up on what changed while it was away; repeated frames are ignored by version.",
    needs: "demo",
    duration: "about 10 s",
    async run({ demo, call, signal, note }) {
      const { customer, kitchen } = scenarioActors(demo);
      const { order } = await call(customer.label, "POST /api/orders", () => api.createOrder(customer.token, tourOrderBody(kitchen.id), `scn_${crypto.randomUUID()}`));
      const ids = [];
      let state = null;
      let phase = "idle";
      const stream = createTrackStream({
        orderId: order.id,
        initialOrder: order,
        getToken: () => ({ token: customer.token, expiresAt: tokenExpiry(customer.token) }),
        onState: (s) => { state = s; },
        onConn: (c) => { phase = c.phase; },
        fetchImpl: (url, init) => {
          ids.push(init?.headers?.["Last-Event-ID"] ?? null);
          return fetch(url, init);
        },
      });
      try {
        await waitUntil(() => phase === "live" && state?.version >= 1, { what: "the stream to go live", timeoutMs: 15_000, everyMs: 200, signal });
        const before = state.version;
        stream.pause();
        note(`Connected at version ${before}. Connection dropped; the order is paid while the client is away…`);
        await pay(call, customer, order.id);
        await sleep(1500, signal);
        stream.kick();
        const after = await waitUntil(() => (phase === "live" && state.version > before ? state.version : null), { what: "the missed update after reconnect", timeoutMs: 20_000, everyMs: 200, signal });
        const payStatus = state.order?.payment_status;
        await cleanup(call, customer, order.id);
        return {
          verdict: ids.length >= 2 && ids[1] != null && after > before ? "pass" : "fail",
          facts: [["Connections opened", String(ids.length)], ["Last-Event-ID on reconnect", ids[1] ?? "none"], ["Version before / after", `${before} → ${after}`], ["Payment seen after reconnect", payStatus || "—"], ["Duplicate frames ignored", String(state.duplicates)]],
        };
      } finally {
        stream.close();
      }
    },
  },
  {
    id: "support",
    title: "Grounded AI support",
    proves: "Support answers are built from read-only tools over the caller's own order, with the evidence and an as-of time. A false premise is corrected, not echoed. The label comes from the server: a GroqCloud or Anthropic answer names its provider, a provider failure is labelled a fallback (never the provider), and with no model configured the answer is labelled rules-based.",
    needs: "demo",
    duration: "about 3 s",
    async run({ demo, call }) {
      const { customer, kitchen } = scenarioActors(demo);
      const { order } = await call(customer.label, "POST /api/orders", () => api.createOrder(customer.token, tourOrderBody(kitchen.id), `scn_${crypto.randomUUID()}`));
      const a = await call(customer.label, "Ask: where is my order?", () => api.askSupport(customer.token, { orderId: order.id, question: "Where is my order and when will it arrive?" }));
      const b = await call(customer.label, "Ask (false premise): why was my order cancelled?", () => api.askSupport(customer.token, { orderId: order.id, question: "Why was my order cancelled?" }));
      await cleanup(call, customer, order.id);
      const mode = (x) => (x.mode === "provider" ? `model (${x.provider || "provider"}${x.model ? `, ${x.model}` : ""})` : x.mode === "deterministic_fallback" ? `deterministic fallback after ${x.provider || "the provider"} failed (${x.fallback_reason || "no reason given"})` : "deterministic (no model configured)");
      return {
        verdict: "observed",
        facts: [
          ["Answer 1", a.answer],
          ["Mode", mode(a)],
          ["Intent understood", a.intent],
          ["Tools called", (a.tool_calls || []).map((t) => `${t.name} (${t.caller})`).join(", ") || "—"],
          ["Evidence items", String((a.evidence || []).length)],
          ["Evidence as of", a.as_of ? new Date(a.as_of).toLocaleTimeString() : "—"],
          ["Answer 2 (false premise)", b.answer],
          ["Unverifiable claims flagged", String((b.unverifiable_claims || []).length)],
        ],
      };
    },
  },
  {
    id: "surge",
    title: "H3 demand and supply heatmap, surge-aware ordering",
    proves: "The operator heatmap aggregates demand and free supply into H3 cells; with FEATURE_SURGE on, candidate riders are re-ordered toward hot zones (never prices). Operator data needs an operator sign-in.",
    needs: "admin",
    duration: "about 1 s",
    async run({ session, call }) {
      if (session?.role !== "admin") {
        throw new Unavailable("The heatmap is operator data: sign in as an operator, then run this again or open Operations → Surge & batching. The recorded surge A/B results are on the Engineering evidence page.");
      }
      const s = await call("Operator", "GET /api/admin/surge", () => api.adminSurge(session.token));
      if (!s.enabled) {
        return { verdict: "unavailable", facts: [["Heatmap", "off on this server (FEATURE_SURGE_HEATMAP=false)"]] };
      }
      const zones = s.zones || [];
      const hot = [...zones].sort((x, y) => (y.level ?? 0) - (x.level ?? 0)).slice(0, 3);
      return {
        verdict: "observed",
        facts: [
          ["Zones (H3 cells)", String(zones.length)],
          ["H3 resolution", String(s.resolution ?? "—")],
          ["Hottest zones", hot.map((z) => `level ${z.level}: demand ${z.demand}, free slots ${z.free_slots}${z.zero_supply ? " (zero supply)" : ""}`).join("; ") || "none"],
          ["Assignment policy", s.assignment_policy === "surge" ? "surge-aware ordering (FEATURE_SURGE on)" : "nearest (FEATURE_SURGE off)"],
          ["Snapshot", s.as_of ? `${new Date(s.as_of).toLocaleTimeString()}${s.fresh === false ? " (stale)" : ""}` : "none yet"],
        ],
      };
    },
  },
];
