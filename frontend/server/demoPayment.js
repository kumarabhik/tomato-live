// Demo payment signer: a Vite dev/preview server middleware (Node only, never
// bundled into the browser).
//
// The backend accepts payments only through the signed mock webhook
// (POST /api/payments/webhook, HMAC-SHA256 over "<t>.<raw body>"). A browser
// must never hold that secret, so the "Pay" button calls this operator-side
// helper instead:
//
//   POST /demo/payments  {"order_id": "<uuid>"}   Authorization: Bearer <customer token>
//
// 1. It is disabled (404 DEMO_PAYMENTS_DISABLED) unless the operator starts the
//    server with TOMATO_DEMO_WEBHOOK_SECRET set to the backend's webhook secret.
//    It is meant for an isolated EVAL_MODE deployment.
// 2. It reads the order from the backend with the caller's own token, so only
//    an actor allowed to read the order can trigger its payment, and the
//    amount is the backend's stored total, never a browser-supplied figure.
// 3. The event id is deterministic per order (evt_demo_<order id>): a retry is
//    a "fresh duplicate" with no effects, never a second receipt.
// 4. It returns the backend's webhook answer unchanged. The UI still treats the
//    order as paid only once GET /api/orders/{id} says payment_status=PAID.
import { createHmac } from "node:crypto";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const MAX_BODY = 4096;

function send(res, status, obj) {
  res.statusCode = status;
  res.setHeader("Content-Type", "application/json");
  res.setHeader("Cache-Control", "no-store");
  res.end(JSON.stringify(obj));
}

function err(res, status, code, message) {
  send(res, status, { error: { code, message, details: {} } });
}

function readBody(req) {
  return new Promise((resolve, reject) => {
    let size = 0;
    const chunks = [];
    req.on("data", (c) => {
      size += c.length;
      if (size > MAX_BODY) {
        reject(new Error("too large"));
        req.destroy();
        return;
      }
      chunks.push(c);
    });
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    req.on("error", reject);
  });
}

// signWebhook returns the X-Signature header value for a raw body.
export function signWebhook(secret, rawBody, unixSeconds) {
  const mac = createHmac("sha256", secret).update(`${unixSeconds}.${rawBody}`).digest("hex");
  return `t=${unixSeconds},v1=${mac}`;
}

// webhookBody builds the exact raw body. The amount is written from the
// backend's decimal total with two fractional digits (never re-computed).
export function webhookBody(orderId, total) {
  const amount = Number(total);
  if (!Number.isFinite(amount) || amount <= 0) throw new Error("invalid total");
  return `{"id":"evt_demo_${orderId}","type":"payment.succeeded","data":{"order_id":"${orderId}","amount":${amount.toFixed(2)}}}`;
}

export function demoPaymentMiddleware({ backend, secret, fetchImpl = fetch, now = () => Date.now() }) {
  return async function handler(req, res, next) {
    if (!req.url || req.url.split("?")[0] !== "/demo/payments") return next();
    if (req.method !== "POST") return err(res, 405, "METHOD_NOT_ALLOWED", "POST only.");
    if (!secret) {
      return err(res, 404, "DEMO_PAYMENTS_DISABLED",
        "The demo payment service is not configured on this server (TOMATO_DEMO_WEBHOOK_SECRET is unset).");
    }
    const auth = req.headers.authorization || "";
    if (!/^Bearer \S+$/.test(auth)) return err(res, 401, "UNAUTHENTICATED", "A bearer token is required.");
    let orderId;
    try {
      orderId = JSON.parse(await readBody(req)).order_id;
    } catch {
      return err(res, 400, "INVALID_BODY", "Body must be JSON with order_id.");
    }
    if (typeof orderId !== "string" || !UUID.test(orderId)) return err(res, 400, "INVALID_ORDER_ID", "order_id must be a UUID.");
    try {
      const o = await fetchImpl(`${backend}/api/orders/${orderId}`, { headers: { Authorization: auth } });
      const text = await o.text();
      if (!o.ok) {
        res.statusCode = o.status;
        res.setHeader("Content-Type", "application/json");
        return res.end(text);
      }
      const order = JSON.parse(text);
      const body = webhookBody(order.id, order.total);
      const sig = signWebhook(secret, body, Math.floor(now() / 1000));
      const w = await fetchImpl(`${backend}/api/payments/webhook`, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Signature": sig },
        body,
      });
      res.statusCode = w.status;
      res.setHeader("Content-Type", "application/json");
      res.setHeader("Cache-Control", "no-store");
      return res.end(await w.text());
    } catch {
      return err(res, 502, "DEMO_PAYMENT_FAILED", "The backend could not be reached.");
    }
  };
}

export function demoPaymentPlugin() {
  const backend = process.env.TOMATO_BACKEND || "http://127.0.0.1:8080";
  const secret = process.env.TOMATO_DEMO_WEBHOOK_SECRET || "";
  const mw = demoPaymentMiddleware({ backend, secret });
  return {
    name: "tomato-demo-payments",
    configureServer(server) { server.middlewares.use(mw); },
    configurePreviewServer(server) { server.middlewares.use(mw); },
  };
}
