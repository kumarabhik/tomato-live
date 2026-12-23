import { describe, it, expect } from "vitest";
import { toCents, toWire, sumCents, formatTotal } from "./money.js";
import { checkoutKey, clearCheckoutKey, canonicalBody } from "./idempotency.js";

describe("money", () => {
  it("converts backend totals to integer cents exactly", () => {
    expect(toCents(499)).toBe(49900);
    expect(toCents(0.1 + 0.2)).toBe(30);
    expect(toCents("12.5")).toBe(1250);
    expect(toCents("12.05")).toBe(1205);
    expect(() => toCents("1.234")).toThrow();
  });

  it("renders cents as wire numbers", () => {
    expect(toWire(49900)).toBe(499);
    expect(toWire(1205)).toBe(12.05);
    expect(toWire(5)).toBe(0.05);
    expect(() => toWire(1.5)).toThrow();
  });

  it("sums lines without float drift", () => {
    expect(sumCents([{ priceCents: 1010, qty: 3 }, { priceCents: 2020, qty: 1 }])).toBe(5050);
    expect(formatTotal(50.5)).toMatch(/50\.50/);
  });
});

describe("checkout idempotency keys", () => {
  const body = { restaurant_id: "r1", total: 10, items: [{ name: "A", quantity: 1, price: 10 }] };

  it("reuses the key for the same basket and rotates it when the basket changes", () => {
    const k1 = checkoutKey("c1", body);
    expect(checkoutKey("c1", { ...body })).toBe(k1);
    const k2 = checkoutKey("c1", { ...body, total: 20, items: [{ name: "A", quantity: 2, price: 10 }] });
    expect(k2).not.toBe(k1);
    expect(k1).toMatch(/^chk_[0-9a-f-]{36}$/);
  });

  it("is per customer and cleared after success", () => {
    const a = checkoutKey("c1", body);
    expect(checkoutKey("c2", body)).not.toBe(a);
    clearCheckoutKey("c1");
    expect(checkoutKey("c1", body)).not.toBe(a);
  });

  it("canonical body includes dropoff", () => {
    expect(canonicalBody(body)).not.toBe(canonicalBody({ ...body, dropoff: { lat: 1, lng: 2 } }));
  });
});
