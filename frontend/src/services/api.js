// Central API client. Every backend call in the frontend goes through here.
// The backend is authoritative: this module only transports requests and
// normalises the one error envelope ({"error":{code,message,request_id,details}}).

export class ApiError extends Error {
  constructor(status, code, message, { requestId = null, details = {} } = {}) {
    super(message || code);
    this.name = "ApiError";
    this.status = status;   // HTTP status, 0 for a network failure
    this.code = code;       // backend error code, e.g. PAYMENT_REQUIRED
    this.requestId = requestId;
    this.details = details;
  }
}

let unauthorizedHandler = null;
// onUnauthorized registers the session's reaction to a 401 on an
// authenticated call (token expired, revoked or replaced).
export function onUnauthorized(fn) {
  unauthorizedHandler = fn;
}

async function parse(res) {
  const text = await res.text();
  if (!text) return null;
  try {
    return JSON.parse(text);
  } catch {
    return { raw: text };
  }
}

export async function request(method, path, { token, body, headers = {}, signal } = {}) {
  const h = { Accept: "application/json", ...headers };
  if (body !== undefined) h["Content-Type"] = "application/json";
  if (token) h.Authorization = `Bearer ${token}`;
  let res;
  try {
    res = await fetch(path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body), signal });
  } catch (e) {
    if (e?.name === "AbortError") throw e;
    throw new ApiError(0, "NETWORK", "The server could not be reached. Check your connection and try again.");
  }
  const data = await parse(res);
  if (!res.ok) {
    const e = data?.error;
    const err = new ApiError(res.status, e?.code || `HTTP_${res.status}`, e?.message || res.statusText, {
      requestId: e?.request_id || null,
      details: e?.details || {},
    });
    if (res.status === 401 && token && unauthorizedHandler) unauthorizedHandler(err);
    throw err;
  }
  return { data, headers: res.headers, status: res.status };
}

// ---- Endpoints (all documented in api/openapi.json) -------------------------

export async function login(username, password) {
  return (await request("POST", "/api/auth/login", { body: { username, password } })).data;
}

// EVAL_MODE only: 404 NOT_FOUND when the hook is disabled.
export async function createEvalActors(req) {
  return (await request("POST", "/api/eval/actors", { body: req })).data;
}

export async function createOrder(token, body, idempotencyKey) {
  const r = await request("POST", "/api/orders", { token, body, headers: { "Idempotency-Key": idempotencyKey } });
  return { order: r.data, replayed: r.headers.get("Idempotent-Replayed") === "true" };
}

export async function getOrder(token, id, signal) {
  return (await request("GET", `/api/orders/${encodeURIComponent(id)}`, { token, signal })).data;
}

export async function setOrderStatus(token, id, status) {
  return (await request("POST", `/api/orders/${encodeURIComponent(id)}/status`, { token, body: { status } })).data;
}

// Operator-side demo payment signer (frontend/server/demoPayment.js), not a
// backend route. Returns the backend webhook acknowledgement.
export async function payWithDemoService(token, orderId) {
  return (await request("POST", "/demo/payments", { token, body: { order_id: orderId } })).data;
}

export async function health() {
  return (await request("GET", "/health/ready")).data;
}
