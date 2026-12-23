// @vitest-environment node
import { describe, it, expect, vi } from "vitest";
import { createHmac } from "node:crypto";
import { EventEmitter } from "node:events";
import { demoPaymentMiddleware, signWebhook, webhookBody } from "./demoPayment.js";

const OID = "11111111-2222-4333-8444-555555555555";

function req({ method = "POST", url = "/demo/payments", auth = "Bearer tok", body = JSON.stringify({ order_id: OID }) } = {}) {
  const r = new EventEmitter();
  Object.assign(r, { method, url, headers: auth ? { authorization: auth } : {}, destroy() {} });
  setTimeout(() => { if (body != null) r.emit("data", Buffer.from(body)); r.emit("end"); }, 0);
  return r;
}

function run(mw, rq) {
  return new Promise((resolve) => {
    const r = {
      statusCode: 200,
      headers: {},
      setHeader(k, v) { this.headers[k] = v; },
      end(b) { resolve({ status: this.statusCode, body: b ? JSON.parse(b) : null }); },
    };
    mw(rq, r, () => resolve({ next: 1 }));
  });
}

describe("demo payment signer", () => {
  it("signs exactly HMAC-SHA256(secret, '<t>.<raw body>')", () => {
    const body = webhookBody(OID, 499.5);
    expect(body).toBe(`{"id":"evt_demo_${OID}","type":"payment.succeeded","data":{"order_id":"${OID}","amount":499.50}}`);
    const want = createHmac("sha256", "s3cret").update(`1700000000.${body}`).digest("hex");
    expect(signWebhook("s3cret", body, 1700000000)).toBe(`t=1700000000,v1=${want}`);
  });

  it("is disabled without a secret", async () => {
    const mw = demoPaymentMiddleware({ backend: "http://b", secret: "" });
    const r = await run(mw, req());
    expect(r.status).toBe(404);
    expect(r.body.error.code).toBe("DEMO_PAYMENTS_DISABLED");
  });

  it("passes unrelated paths through and rejects bad requests", async () => {
    const mw = demoPaymentMiddleware({ backend: "http://b", secret: "s" });
    expect(await run(mw, req({ url: "/api/orders" }))).toEqual({ next: 1 });
    expect((await run(mw, req({ method: "GET" }))).status).toBe(405);
    expect((await run(mw, req({ auth: null }))).status).toBe(401);
    expect((await run(mw, req({ body: "nope" }))).status).toBe(400);
    expect((await run(mw, req({ body: JSON.stringify({ order_id: "x" }) }))).status).toBe(400);
  });

  it("reads the order with the caller's token, signs the backend total and relays the ack", async () => {
    const calls = [];
    const fetchImpl = vi.fn(async (url, init) => {
      calls.push({ url, init });
      if (url.endsWith(`/api/orders/${OID}`)) return new Response(JSON.stringify({ id: OID, total: 120 }), { status: 200 });
      return new Response(JSON.stringify({ received: true, outcome: "APPLIED", duplicate: false }), { status: 200 });
    });
    const mw = demoPaymentMiddleware({ backend: "http://b", secret: "s", fetchImpl, now: () => 1700000000000 });
    const r = await run(mw, req());
    expect(r.status).toBe(200);
    expect(r.body.outcome).toBe("APPLIED");
    expect(calls[0].init.headers.Authorization).toBe("Bearer tok");
    const hook = calls[1];
    expect(hook.url).toBe("http://b/api/payments/webhook");
    expect(hook.init.body).toBe(webhookBody(OID, 120));
    expect(hook.init.headers["X-Signature"]).toBe(signWebhook("s", hook.init.body, 1700000000));
    expect(hook.init.headers.Authorization).toBeUndefined();
  });

  it("returns the backend's refusal when the caller cannot read the order (no payment sent)", async () => {
    const fetchImpl = vi.fn(async () => new Response(JSON.stringify({ error: { code: "NOT_FOUND" } }), { status: 404 }));
    const mw = demoPaymentMiddleware({ backend: "http://b", secret: "s", fetchImpl });
    const r = await run(mw, req());
    expect(r.status).toBe(404);
    expect(fetchImpl).toHaveBeenCalledTimes(1);
  });
});
