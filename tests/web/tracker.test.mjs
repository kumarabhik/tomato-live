// Unit tests for the tracker's SSE parser and state rules (node --test).
// usage: node --test tests/web/tracker.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { createSSEParser } from "../../internal/transport/http/web/sse.mjs";
import {
  initialState, apply, isTerminal, shouldReconnect, stepIndex, etaText, staleText, ageText,
} from "../../internal/transport/http/web/state.mjs";

function parseAll(chunks) {
  const events = [], comments = [];
  const p = createSSEParser((e) => events.push(e), (c) => comments.push(c));
  chunks.forEach((c) => p.push(c));
  return { events, comments };
}

test("parses the server's frame format with ids, events and comments", () => {
  const raw = 'id: 5\nevent: order_status\ndata: {"status":"READY","version":5}\n\n' +
    'event: rider_location\ndata: {"lat":1}\n\n: keepalive\n\n';
  const { events, comments } = parseAll([raw]);
  assert.deepEqual(events, [
    { id: "5", event: "order_status", data: '{"status":"READY","version":5}' },
    { id: null, event: "rider_location", data: '{"lat":1}' },
  ]);
  assert.deepEqual(comments, ["keepalive"]);
});

test("is independent of chunk boundaries, including CRLF split across chunks", () => {
  const raw = 'id: 7\r\nevent: eta_update\r\ndata: {"eta_seconds":60}\r\n\r\nevent: x\ndata: a\ndata: b\n\n';
  const whole = parseAll([raw]).events;
  for (let size = 1; size <= 7; size++) {
    const chunks = [];
    for (let i = 0; i < raw.length; i += size) chunks.push(raw.slice(i, i + size));
    assert.deepEqual(parseAll(chunks).events, whole, `chunk size ${size}`);
  }
  assert.equal(whole.length, 2);
  // CRLF line endings keep the id and event name of their event.
  assert.deepEqual(whole[0], { id: "7", event: "eta_update", data: '{"eta_seconds":60}' });
  assert.equal(whole[1].data, "a\nb");
});

test("an incomplete trailing event is not dispatched", () => {
  assert.equal(parseAll(['event: order_status\ndata: {"v":1}\n']).events.length, 0);
});

const now = new Date(0);
const status = (v, st, extra = {}) => ({ id: String(v), event: "order_status",
  data: JSON.stringify({ order_id: "o", status: st, version: v, ...extra }) });

test("order_status versions are monotone: older or equal versions never overwrite", () => {
  let s = apply(initialState(), status(5, "READY"), now);
  s = apply(s, status(4, "PLACED"), now);
  s = apply(s, status(5, "ACCEPTED"), now);
  assert.equal(s.version, 5);
  assert.equal(s.order.status, "READY");
  s = apply(s, status(6, "PICKED_UP"), now);
  assert.equal(s.order.status, "PICKED_UP");
});

test("tracking_stale clears the ETA (unknown, never guessed) and eta_update clears stale", () => {
  let s = apply(initialState(), status(1, "READY", { assignment: { assignment_id: "a1", active: true } }), now);
  s = apply(s, { id: null, event: "eta_update", data: '{"eta_seconds":300,"eta_range_seconds":[240,420]}' }, now);
  assert.equal(etaText(s.eta), "About 5 min (4–7 min)");
  s = apply(s, { id: null, event: "tracking_stale", data: '{"reason":"RIDER_LOCATION_STALE","eta_seconds":null}' }, now);
  assert.equal(s.eta, null);
  assert.equal(etaText(s.eta), null);
  assert.match(staleText(s.stale), /too old/);
  s = apply(s, { id: null, event: "eta_update", data: '{"eta_seconds":60}' }, now);
  assert.equal(s.stale, null);
});

test("a position for another assignment is ignored, and reassignment drops the old position", () => {
  let s = apply(initialState(), status(1, "READY", { assignment: { assignment_id: "a1", active: true } }), now);
  s = apply(s, { id: null, event: "rider_location", data: '{"assignment_id":"zz","lat":1,"lng":2}' }, now);
  assert.equal(s.location, null);
  s = apply(s, { id: null, event: "rider_location", data: '{"assignment_id":"a1","lat":1,"lng":2,"stale":false}' }, now);
  assert.equal(s.location.lat, 1);
  s = apply(s, status(2, "READY", { assignment: { assignment_id: "a2", active: true } }), now);
  assert.equal(s.location, null, "previous rider's position must not be shown after reassignment");
});

test("terminal statuses stop reconnecting and clear the ETA", () => {
  let s = apply(initialState(), status(1, "READY"), now);
  s = apply(s, { id: null, event: "eta_update", data: '{"eta_seconds":60}' }, now);
  assert.equal(shouldReconnect(s), true);
  s = apply(s, status(2, "DELIVERED"), now);
  assert.equal(isTerminal(s), true);
  assert.equal(s.eta, null);
  assert.equal(shouldReconnect(s), false);
  assert.equal(shouldReconnect(apply(apply(initialState(), status(1, "READY"), now), status(2, "CANCELLED"), now)), false);
});

test("stream_end: reconnect after server shutdown, not after token expiry or revocation", () => {
  const end = (r) => apply(apply(initialState(), status(1, "READY"), now),
    { id: null, event: "stream_end", data: JSON.stringify({ reason: r }) }, now);
  assert.equal(shouldReconnect(end("SERVER_SHUTDOWN")), true);
  assert.equal(shouldReconnect(end("LIFETIME_OR_TOKEN_EXPIRY")), false);
  assert.equal(shouldReconnect(end("AUTHORIZATION_REVOKED")), false);
});

test("unreadable or unknown frames are logged and ignored; the log is bounded", () => {
  let s = initialState();
  s = apply(s, { id: null, event: "order_status", data: "{not json" }, now);
  s = apply(s, { id: null, event: "mystery", data: "{}" }, now);
  assert.equal(s.order, null);
  for (let i = 0; i < 50; i++) s = apply(s, { id: null, event: "mystery", data: "{}" }, now);
  assert.equal(s.log.length, 20);
});

test("progress steps and age text", () => {
  assert.equal(stepIndex("PLACED"), 0);
  assert.equal(stepIndex("DELIVERED"), 4);
  assert.equal(stepIndex("CANCELLED"), -1);
  assert.equal(ageText("1970-01-01T00:00:00Z", 12_000), "12 s ago");
  assert.equal(ageText("1970-01-01T00:00:00Z", 600_000), "10 min ago");
  assert.equal(ageText("garbage", 0), "");
});
