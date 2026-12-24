import { describe, it, expect, vi, afterEach } from "vitest";
import { request, createOrder, onUnauthorized, ApiError } from "./api.js";
import { tokenExpiry, isExpired, tokenClaims } from "./jwt.js";
import { errorText } from "./errors.js";

const json = (status, body, headers = {}) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } });

afterEach(() => {
  vi.unstubAllGlobals();
  onUnauthorized(null);
});

describe("api client", () => {
  it("maps the error envelope to ApiError", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => json(409, { error: { code: "PAYMENT_REQUIRED", message: "pay first", request_id: "req-123456789" } })));
    const e = await request("POST", "/api/orders/x/status", { token: "t", body: {} }).catch((x) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect(e).toMatchObject({ status: 409, code: "PAYMENT_REQUIRED", requestId: "req-123456789" });
    expect(errorText(e)).toMatch(/hasn't been paid/);
  });

  it("calls the unauthorized handler only for authenticated 401s", async () => {
    const h = vi.fn();
    onUnauthorized(h);
    vi.stubGlobal("fetch", vi.fn(async () => json(401, { error: { code: "UNAUTHENTICATED", message: "no" } })));
    await request("GET", "/api/orders/x", { token: "t" }).catch(() => {});
    await request("POST", "/api/auth/login", { body: {} }).catch(() => {});
    expect(h).toHaveBeenCalledTimes(1);
    expect(h.mock.calls[0][1]).toBe("t"); // the rejected token is passed on
  });

  it("reports network failures as status 0", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("Failed to fetch"); }));
    const e = await request("GET", "/x").catch((x) => x);
    expect(e).toMatchObject({ status: 0, code: "NETWORK" });
  });

  it("sends Idempotency-Key and reads the replay header", async () => {
    const f = vi.fn(async () => json(201, { id: "o1" }, { "Idempotent-Replayed": "true" }));
    vi.stubGlobal("fetch", f);
    const r = await createOrder("tok", { restaurant_id: "r", total: 1 }, "chk_1");
    expect(r).toEqual({ order: { id: "o1" }, replayed: true });
    const init = f.mock.calls[0][1];
    expect(init.headers["Idempotency-Key"]).toBe("chk_1");
    expect(init.headers.Authorization).toBe("Bearer tok");
    expect(f.mock.calls[0][0]).toBe("/api/orders");
  });
});

describe("jwt helpers", () => {
  const b64 = (o) => btoa(JSON.stringify(o)).replace(/=+$/, "").replace(/\+/g, "-").replace(/\//g, "_");
  const tok = `${b64({ alg: "HS256" })}.${b64({ sub: "a", role: "customer", exp: 2000000000 })}.sig`;

  it("reads exp without trusting the token", () => {
    expect(tokenClaims(tok).role).toBe("customer");
    expect(tokenExpiry(tok)).toBe(new Date(2000000000 * 1000).toISOString());
    expect(tokenClaims("garbage")).toBeNull();
    expect(tokenExpiry("garbage")).toBeNull();
  });

  it("isExpired compares against now", () => {
    expect(isExpired("2000-01-01T00:00:00Z")).toBe(true);
    expect(isExpired("2999-01-01T00:00:00Z")).toBe(false);
    expect(isExpired(null)).toBe(false);
  });
});
