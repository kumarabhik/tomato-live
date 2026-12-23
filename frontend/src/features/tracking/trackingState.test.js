import { describe, it, expect } from "vitest";
import { apply, initialState, seed, shouldReconnect, isTerminal, etaView, staleText } from "./trackingState.js";

const now = new Date("2026-12-23T10:00:00Z");
const f = (event, data, id = null) => ({ id, event, data: JSON.stringify(data) });
const status = (v, s, assignment = null) => f("order_status", { order_id: "o1", status: s, version: v, payment_status: "PAID", assignment }, String(v));
const A1 = { assignment_id: "a1", assigned_rider_id: "r1", active: true };
const A2 = { assignment_id: "a2", assigned_rider_id: "r2", active: true };

describe("tracking reducer", () => {
  it("applies versions monotonically and counts duplicates", () => {
    let s = apply(initialState(), status(2, "ACCEPTED"), now);
    s = apply(s, status(2, "ACCEPTED"), now); // replay duplicate
    s = apply(s, status(1, "PLACED"), now);   // older
    expect(s.order.status).toBe("ACCEPTED");
    expect(s.version).toBe(2);
    expect(s.duplicates).toBe(2);
    s = apply(s, status(3, "READY", A1), now);
    expect(s.order.status).toBe("READY");
  });

  it("fences rider_location to the current assignment and drops it on reassignment", () => {
    let s = apply(initialState(), status(3, "READY", A1), now);
    s = apply(s, f("rider_location", { assignment_id: "a0", lat: 1, lng: 2, stale: false }), now);
    expect(s.location).toBeNull();
    s = apply(s, f("rider_location", { assignment_id: "a1", lat: 1, lng: 2, stale: false }), now);
    expect(s.location.lat).toBe(1);
    s = apply(s, status(4, "READY", A2), now);
    expect(s.location).toBeNull();
  });

  it("ignores positions when no assignment is known", () => {
    const s = apply(initialState(), f("rider_location", { assignment_id: "a1", lat: 1, lng: 2 }), now);
    expect(s.location).toBeNull();
  });

  it("eta_update clears stale; tracking_stale clears eta", () => {
    let s = apply(initialState(), status(3, "READY", A1), now);
    s = apply(s, f("tracking_stale", { reason: "RIDER_LOCATION_STALE" }), now);
    expect(etaView(s).kind).toBe("stale");
    expect(staleText(s.stale)).toMatch(/too old/);
    s = apply(s, f("eta_update", { eta_seconds: 600, eta_range_seconds: [480, 780] }), now);
    expect(s.stale).toBeNull();
    expect(etaView(s)).toEqual({ kind: "estimated", minutes: 10, range: [8, 13] });
    s = apply(s, f("tracking_stale", { reason: "RIDER_OFFLINE" }), now);
    expect(s.eta).toBeNull();
  });

  it("labels a pre-dispatch estimate as rough", () => {
    const s = apply(initialState(), f("eta_update", { eta_seconds: 1500, basis: "ROUGH_PRE_DISPATCH" }), now);
    expect(etaView(s).kind).toBe("rough");
  });

  it("terminal status clears ETA/location and stops reconnects", () => {
    let s = apply(initialState(), status(5, "PICKED_UP", A1), now);
    s = apply(s, f("rider_location", { assignment_id: "a1", lat: 1, lng: 2 }), now);
    s = apply(s, f("eta_update", { eta_seconds: 60 }), now);
    s = apply(s, status(6, "DELIVERED", { ...A1, active: false }), now);
    expect(isTerminal(s)).toBe(true);
    expect(s.eta).toBeNull();
    expect(s.location).toBeNull();
    expect(etaView(s).kind).toBe("final");
    expect(shouldReconnect(s)).toBe(false);
    s = apply(s, f("eta_update", { eta_seconds: 60 }), now);
    expect(s.eta).toBeNull();
  });

  it("final stream_end reasons stop reconnects", () => {
    const s = apply(initialState(), f("stream_end", { reason: "AUTHORIZATION_REVOKED" }), now);
    expect(shouldReconnect(s)).toBe(false);
    expect(shouldReconnect(initialState())).toBe(true);
  });

  it("tolerates unreadable and unknown frames", () => {
    let s = apply(initialState(), { id: null, event: "order_status", data: "{not json" }, now);
    s = apply(s, f("mystery", {}), now);
    expect(s.version).toBe(-1);
    expect(s.log).toHaveLength(2);
  });

  it("seeds from the REST order without lowering a newer version", () => {
    const order = { id: "o1", status: "READY", version: 4, payment_status: "PAID", promised_at: "x", assignment: { assignment_id: "a1", rider_id: "r1", active: true } };
    const s = seed(initialState(), order);
    expect(s.version).toBe(4);
    expect(s.order.assignment).toEqual({ assignment_id: "a1", assigned_rider_id: "r1", active: true });
    const later = apply(s, status(6, "PICKED_UP", A1), now);
    expect(seed(later, order).version).toBe(6);
  });
});
