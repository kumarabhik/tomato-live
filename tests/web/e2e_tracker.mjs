// End-to-end check of the tracker's client logic against a REAL running
// stack: it drives one order through its whole lifecycle with the real API
// while a tracking client built from the page's own modules (sse.mjs +
// state.mjs, the same files the browser loads from /track/) reads the live
// SSE stream with fetch and an Authorization header, exactly as app.mjs does.
// It also checks the served page/CSP, Last-Event-ID replay and auth refusals.
// It does NOT exercise a browser's DOM rendering (no browser in this harness).
//
// usage: WEBHOOK_SECRET=... node tests/web/e2e_tracker.mjs http://127.0.0.1:8080
// Tokens are never printed.
import { createHmac, randomUUID } from "node:crypto";
import assert from "node:assert/strict";
import { createSSEParser } from "../../internal/transport/http/web/sse.mjs";
import { initialState, apply, isTerminal, shouldReconnect } from "../../internal/transport/http/web/state.mjs";

const base = process.argv[2] || "http://127.0.0.1:8080";
const secret = process.env.WEBHOOK_SECRET;
if (!secret) { console.error("WEBHOOK_SECRET is required"); process.exit(2); }
const results = [];
function check(name, cond, detail = "") {
  results.push({ name, ok: !!cond });
  console.log(`${cond ? "PASS" : "FAIL"} ${name}${detail ? " -> " + detail : ""}`);
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function req(method, path, token, body, headers = {}) {
  const h = { ...headers };
  if (token) h.Authorization = `Bearer ${token}`;
  if (body !== undefined) h["Content-Type"] = "application/json";
  const res = await fetch(base + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) });
  let json = null;
  try { json = await res.json(); } catch { /* empty */ }
  return { status: res.status, json, headers: res.headers };
}
async function pay(orderId, amount) {
  const raw = JSON.stringify({ id: `evt_web_${randomUUID()}`, type: "payment.succeeded", data: { order_id: orderId, amount } });
  const t = Math.floor(Date.now() / 1000);
  const v1 = createHmac("sha256", secret).update(`${t}.${raw}`).digest("hex");
  const res = await fetch(base + "/api/payments/webhook", { method: "POST", body: raw,
    headers: { "Content-Type": "application/json", "X-Signature": `t=${t},v1=${v1}` } });
  return res.status;
}

// Same streaming client as app.mjs: fetch + Authorization + parser + state.
function track(orderId, token, lastEventId) {
  const ctl = new AbortController();
  const out = { frames: [], state: initialState(), status: null, done: null };
  const headers = { Authorization: `Bearer ${token}`, Accept: "text/event-stream" };
  if (lastEventId != null) headers["Last-Event-ID"] = String(lastEventId);
  out.done = (async () => {
    const res = await fetch(`${base}/api/orders/${orderId}/track`, { headers, signal: ctl.signal });
    out.status = res.status;
    out.contentType = res.headers.get("content-type");
    if (!res.ok) return;
    const p = createSSEParser((f) => { out.frames.push(f); out.state = apply(out.state, f, new Date()); });
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
    try {
      for (;;) { const { value, done } = await reader.read(); if (done) break; p.push(value); }
    } catch { /* aborted */ }
  })();
  out.abort = () => ctl.abort();
  return out;
}
async function waitFor(fn, ms, step = 200) {
  const end = Date.now() + ms;
  while (Date.now() < end) { if (fn()) return true; await sleep(step); }
  return fn();
}

// --- served page -------------------------------------------------------------
const page = await fetch(base + "/track");
const html = await page.text();
check("GET /track serves the page", page.status === 200 && html.includes("/track/app.mjs"));
check("page CSP is same-origin only", /default-src 'none'.*script-src 'self'/.test(page.headers.get("content-security-policy") || ""));
for (const f of ["app.mjs", "sse.mjs", "state.mjs", "style.css"]) {
  const r = await fetch(`${base}/track/${f}`);
  check(`GET /track/${f}`, r.status === 200);
}

// --- actors and order ----------------------------------------------------------
const near = { lat: 12.9600, lng: 77.6100 };
const hook = await req("POST", "/api/eval/actors", null,
  { riders: 1, restaurants: 1, customers: 1, near, rider_capacity: 1 });
check("eval actors created", hook.status === 201, String(hook.status));
const rider = hook.json.riders[0], rest = hook.json.restaurants[0], cust = hook.json.customers[0];
const ping = (lat, lng) => req("POST", `/api/riders/${rider.id}/location`, rider.token, { lat, lng });
await ping(near.lat, near.lng + 0.002);
const created = await req("POST", "/api/orders", cust.token, { restaurant_id: rest.id, total: 180.0 }, { "Idempotency-Key": randomUUID() });
check("order created", created.status === 201, String(created.status));
const oid = created.json.id;
check("order paid", (await pay(oid, 180.0)) === 200);
check("restaurant accepts", (await req("POST", `/api/orders/${oid}/status`, rest.token, { status: "ACCEPTED" })).status === 200);

// --- auth refusals on the stream ---------------------------------------------------
const anon = await fetch(`${base}/api/orders/${oid}/track`);
check("stream without a token is refused", anon.status === 401, String(anon.status));
const riderTry = track(oid, rider.token);
await riderTry.done;
check("stream with the rider's token is refused", riderTry.status === 403 || riderTry.status === 404, String(riderTry.status));

// --- live tracking through the lifecycle ----------------------------------------
const t1 = track(oid, cust.token);
await waitFor(() => t1.state.order, 5000);
check("stream opens as text/event-stream", t1.status === 200 && (t1.contentType || "").startsWith("text/event-stream"));
check("first frame is the canonical order_status", t1.frames[0] && t1.frames[0].event === "order_status" && t1.frames[0].id != null);
const vAccepted = t1.state.version;

await ping(near.lat, near.lng + 0.002);
check("restaurant marks READY", (await req("POST", `/api/orders/${oid}/status`, rest.token, { status: "READY" })).status === 200);
let offer = null;
for (let i = 0; i < 60 && !offer; i++) {
  await ping(near.lat, near.lng + 0.002);
  const r = await req("GET", `/api/riders/${rider.id}/offers`, rider.token);
  offer = r.json && r.json.offers && r.json.offers[0];
  if (!offer) await sleep(250);
}
check("rider receives the offer", !!offer);
const acc = await req("POST", `/api/riders/${rider.id}/offers/${offer.offer_id}/accept`, rider.token);
check("rider accepts", acc.status === 200, String(acc.status));
const assignmentId = acc.json.assignment.assignment_id;

// The rider moves toward the restaurant; the stream should show positions.
for (let i = 0; i < 4; i++) { await ping(near.lat, near.lng + 0.0015 - i * 0.0004); await sleep(1200); }
await waitFor(() => t1.state.location, 8000);
check("tracker shows the assigned rider's position", t1.state.location && t1.state.location.assignment_id === assignmentId);
check("tracker received an ETA (or an explicit stale reason)", t1.frames.some((f) => f.event === "eta_update" || f.event === "tracking_stale"));

check("rider picks up", (await req("POST", `/api/orders/${oid}/status`, rider.token, { status: "PICKED_UP" })).status === 200);
await waitFor(() => t1.state.order && t1.state.order.status === "PICKED_UP", 8000);
check("tracker shows PICKED_UP", t1.state.order.status === "PICKED_UP");

// Reconnect with Last-Event-ID: missed versions are replayed before the snapshot.
const t2 = track(oid, cust.token, vAccepted);
await waitFor(() => t2.frames.some((f) => f.event === "order_status"), 5000);
const replayed = t2.frames.filter((f) => f.event === "order_event");
check("Last-Event-ID reconnect replays missed versions", replayed.length > 0 &&
  replayed.every((f) => Number(f.id) > vAccepted), `${replayed.length} replayed after v${vAccepted}`);
t2.abort();

for (let i = 0; i < 3; i++) { await ping(near.lat + 0.001 * (i + 1), near.lng); await sleep(1200); }
check("rider delivers", (await req("POST", `/api/orders/${oid}/status`, rider.token, { status: "DELIVERED" })).status === 200);
await waitFor(() => isTerminal(t1.state), 10000);
await Promise.race([t1.done, sleep(5000)]);
check("tracker shows DELIVERED", t1.state.order.status === "DELIVERED");
check("server closed the stream after delivery", t1.frames.length > 0 && (await Promise.race([t1.done.then(() => true), sleep(100).then(() => false)])));
check("tracker will not reconnect after delivery", shouldReconnect(t1.state) === false);
const versions = t1.frames.filter((f) => f.event === "order_status").map((f) => Number(f.id));
check("order_status versions strictly increase", versions.every((v, i) => i === 0 || v > versions[i - 1]), versions.join(","));
const statuses = t1.frames.filter((f) => f.event === "order_status").map((f) => JSON.parse(f.data).status);
check("statuses seen in order", ["READY", "PICKED_UP", "DELIVERED"].every((s) => statuses.includes(s)), statuses.join(">"));
const counts = {};
t1.frames.forEach((f) => { counts[f.event] = (counts[f.event] || 0) + 1; });
console.log("frames by event:", JSON.stringify(counts));

const failed = results.filter((r) => !r.ok).length;
console.log(`# tracker e2e done: passed=${results.length - failed} failed=${failed}`);
process.exit(failed ? 1 : 0);
