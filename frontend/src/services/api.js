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
// authenticated call (token expired, revoked or replaced). The handler gets
// the rejected token, so it can ignore calls made with another actor's token.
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

// sessionToken: true marks a rider location-session token. A 401 on it means
// the location session needs rotating, not that the user's sign-in ended, so
// it never triggers the global sign-out.
export async function request(method, path, { token, body, headers = {}, signal, sessionToken = false } = {}) {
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
    if (res.status === 401 && token && !sessionToken && unauthorizedHandler) unauthorizedHandler(err, token);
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

// Mock payment for the demo (never a real payment). Preferred path: the
// backend's own owner-only route POST /api/demo/orders/{id}/pay (ADR D43),
// present only on a demo deployment (DEMO_PAYMENTS + EVAL_MODE); the server
// signs it internally and takes the amount from the stored order. When that
// route is absent (404) it falls back to the local development signer
// (frontend/server/demoPayment.js, Vite dev/preview only; the production
// Caddy answers DEMO_PAYMENTS_DISABLED there). The fallback cannot grant more:
// it reads the order with the caller's own token. Returns the webhook ack.
export async function payWithDemoService(token, orderId) {
  try {
    return (await request("POST", `/api/demo/orders/${encodeURIComponent(orderId)}/pay`, { token })).data;
  } catch (e) {
    if (!(e instanceof ApiError) || e.status !== 404) throw e;
  }
  return (await request("POST", "/demo/payments", { token, body: { order_id: orderId } })).data;
}

export async function health() {
  return (await request("GET", "/health/ready")).data;
}

// ---- F2 workspace reads and rider actions (api/openapi.json, ADR D40) --------

function qs(params = {}) {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === "" || (Array.isArray(v) && v.length === 0)) continue;
    u.set(k, Array.isArray(v) ? v.join(",") : String(v));
  }
  const s = u.toString();
  return s ? `?${s}` : "";
}

const rid = (id) => encodeURIComponent(id);

// GET /api/orders: role-scoped by the server (customer: own; restaurant: own
// kitchen; rider: confirmed assignments; admin: all). Keyset paginated.
export async function listOrders(token, { limit, cursor, status, active, since, cohort } = {}, signal) {
  return (await request("GET", `/api/orders${qs({ limit, cursor, status, active, since, cohort })}`, { token, signal })).data;
}

// Rider fence (A12): naming the assignment makes a stale tab fail with 409
// ASSIGNMENT_ENDED instead of acting on an order that moved on.
export async function setRiderOrderStatus(token, id, status, assignmentId) {
  const body = { status };
  if (assignmentId) body.assignment_id = assignmentId;
  return (await request("POST", `/api/orders/${encodeURIComponent(id)}/status`, { token, body })).data;
}

export async function riderOverview(token, riderId, signal) {
  return (await request("GET", `/api/riders/${rid(riderId)}/overview`, { token, signal })).data;
}

export async function riderRoute(token, riderId, signal) {
  return (await request("GET", `/api/riders/${rid(riderId)}/route`, { token, signal })).data;
}

export async function acceptOffer(token, riderId, offerId) {
  return (await request("POST", `/api/riders/${rid(riderId)}/offers/${rid(offerId)}/accept`, { token })).data;
}

export async function declineOffer(token, riderId, offerId) {
  return (await request("POST", `/api/riders/${rid(riderId)}/offers/${rid(offerId)}/decline`, { token })).data;
}

// POST /session rotates to a session-aware token bound to a new durable epoch;
// pings sent with it must carry a strictly increasing seq.
export async function startLocationSession(token, riderId) {
  return (await request("POST", `/api/riders/${rid(riderId)}/session`, { token })).data;
}

export async function sendLocation(sessionToken, riderId, { lat, lng, seq, accuracy }) {
  const body = { lat, lng };
  if (seq != null) body.seq = seq;
  if (accuracy != null) body.accuracy = accuracy;
  return (await request("POST", `/api/riders/${rid(riderId)}/location`, { token: sessionToken, body, sessionToken: true })).data;
}

export async function adminRiders(token, { limit, cursor, cohort } = {}, signal) {
  return (await request("GET", `/api/admin/riders${qs({ limit, cursor, cohort })}`, { token, signal })).data;
}

export async function adminOverview(token, { window, cohort } = {}, signal) {
  return (await request("GET", `/api/admin/overview${qs({ window, cohort })}`, { token, signal })).data;
}

export async function adminMetrics(token, signal) {
  return (await request("GET", "/api/admin/metrics", { token, signal })).data;
}

export async function adminSurge(token, signal) {
  return (await request("GET", "/api/admin/surge", { token, signal })).data;
}

// Operations copilot (COPILOT-04, admin only, read-only, advisory). 404
// means the server has it switched off (FEATURE_OPS_COPILOT or EVAL_MODE).
export async function askOpsCopilot(token, { question, window, cohort }, signal) {
  const body = { question };
  if (window) body.window = window;
  if (cohort) body.cohort_id = cohort;
  return (await request("POST", "/api/admin/copilot/ask", { token, body, signal })).data;
}

export async function askSupport(token, { orderId, question }, signal) {
  const body = { question };
  if (orderId) body.order_id = orderId;
  return (await request("POST", "/api/support/ask", { token, body, signal })).data;
}
