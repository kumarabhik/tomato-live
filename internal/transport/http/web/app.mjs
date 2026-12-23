// Tracker page wiring: reads the real tracking stream of this server
// (GET /api/orders/{id}/track, Server-Sent Events) with fetch, because the
// endpoint needs an Authorization header. The token lives only in this
// module's memory: never in the URL, storage, cookies or logs. All rendering
// uses textContent (no HTML injection).
import { createSSEParser } from "./sse.mjs";
import {
  STEPS, initialState, apply, isTerminal, shouldReconnect, stepIndex,
  etaText, staleText, basisText, ageText,
} from "./state.mjs";

const $ = (id) => document.getElementById(id);
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const LABEL = { PLACED: "Placed", ACCEPTED: "Accepted by restaurant", READY: "Ready for pickup",
  PICKED_UP: "On the way", DELIVERED: "Delivered", CANCELLED: "Cancelled" };

let session = null; // {orderId, token, abort, state, order, timer, attempt}

function setConn(text, state) {
  const el = $("conn");
  el.textContent = text;
  el.dataset.state = state;
}

function errorText(status, body) {
  const e = body && body.error;
  if (status === 401) return "The token was rejected (invalid or expired). Get a new token and connect again.";
  if (status === 404) return "Order not found, or this token may not see it.";
  if (status === 429) return "Too many requests or open streams; retrying shortly.";
  if (e && e.message) return `${e.code}: ${e.message}`;
  return `HTTP ${status}`;
}

async function readJSON(res) {
  try { return await res.json(); } catch { return null; }
}

async function loadOrder(s) {
  const res = await fetch(`/api/orders/${s.orderId}`, {
    headers: { Authorization: `Bearer ${s.token}` }, signal: s.abort.signal, cache: "no-store",
  });
  const body = await readJSON(res);
  if (!res.ok) throw Object.assign(new Error(errorText(res.status, body)), { status: res.status });
  return body;
}

function stop(message, state = "idle") {
  if (session) {
    session.abort.abort();
    clearTimeout(session.timer);
    clearInterval(session.tick);
  }
  session = null;
  $("start").disabled = false;
  $("stop").disabled = true;
  if (message) setConn(message, state);
}

function scheduleReconnect(s, retryAfterSec) {
  s.attempt += 1;
  const backoff = retryAfterSec != null ? retryAfterSec * 1000 : Math.min(15000, 1000 * 2 ** Math.min(s.attempt - 1, 4));
  setConn(`Connection lost; reconnecting in ${Math.round(backoff / 1000)} s…`, "error");
  s.timer = setTimeout(() => { if (session === s) connect(s); }, backoff);
}

async function connect(s) {
  setConn("Connecting…", "connecting");
  const headers = { Authorization: `Bearer ${s.token}`, Accept: "text/event-stream" };
  if (s.state.version >= 0) headers["Last-Event-ID"] = String(s.state.version);
  let res;
  try {
    res = await fetch(`/api/orders/${s.orderId}/track`, { headers, signal: s.abort.signal, cache: "no-store" });
  } catch (err) {
    if (session !== s) return;
    scheduleReconnect(s);
    return;
  }
  if (session !== s) return;
  if (!res.ok) {
    const body = await readJSON(res);
    if (res.status === 429 || res.status === 503) {
      const ra = Number(res.headers.get("Retry-After"));
      scheduleReconnect(s, Number.isFinite(ra) && ra > 0 ? ra : null);
      return;
    }
    stop(errorText(res.status, body), "error");
    return;
  }
  s.attempt = 0;
  setConn("Live: connected to the tracking stream.", "live");
  const parser = createSSEParser(
    (frame) => { s.state = apply(s.state, frame, new Date()); render(s); },
    () => { s.lastKeepalive = new Date(); },
  );
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      parser.push(value);
    }
  } catch {
    // network drop or abort; handled below
  }
  if (session !== s) return;
  if (isTerminal(s.state)) {
    stop(`Finished: order ${s.state.order.status.toLowerCase().replace("_", " ")}.`, "idle");
  } else if (!shouldReconnect(s.state)) {
    stop(`The server ended the stream (${s.state.ended.reason}). Get a new token to continue.`, "error");
  } else {
    scheduleReconnect(s);
  }
}

function fmtTime(iso) {
  const t = new Date(iso);
  return Number.isNaN(t.getTime()) ? "—" : t.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function renderSteps(status) {
  const ol = $("steps");
  ol.replaceChildren();
  const cur = stepIndex(status);
  STEPS.forEach((st, i) => {
    const li = document.createElement("li");
    li.textContent = LABEL[st];
    if (cur >= 0 && i < cur) li.className = "done";
    if (i === cur) li.setAttribute("aria-current", "step");
    ol.appendChild(li);
  });
}

const SVGNS = "http://www.w3.org/2000/svg";
function renderMap(s) {
  const svg = $("map");
  [...svg.querySelectorAll("circle,text")].forEach((n) => n.remove());
  const pts = [];
  if (s.order && s.order.pickup) pts.push({ ...s.order.pickup, cls: "var(--accent)", label: "P" });
  if (s.order && s.order.dropoff) pts.push({ ...s.order.dropoff, cls: "var(--ok)", label: "D" });
  const loc = s.state.location;
  if (loc) pts.push({ lat: loc.lat, lng: loc.lng, cls: "var(--rider)", label: "R", stale: loc.stale });
  if (pts.length === 0) return;
  const k = Math.cos((pts[0].lat * Math.PI) / 180);
  const xs = pts.map((p) => p.lng * k), ys = pts.map((p) => p.lat);
  const minX = Math.min(...xs), maxX = Math.max(...xs), minY = Math.min(...ys), maxY = Math.max(...ys);
  const span = Math.max(maxX - minX, maxY - minY, 1e-6);
  const W = 300, H = 200, pad = 24, scale = Math.min((W - 2 * pad) / span, (H - 2 * pad) / span);
  const cx = (minX + maxX) / 2, cy = (minY + maxY) / 2;
  pts.forEach((p) => {
    const x = W / 2 + (p.lng * k - cx) * scale, y = H / 2 - (p.lat - cy) * scale;
    const c = document.createElementNS(SVGNS, "circle");
    c.setAttribute("cx", x.toFixed(1)); c.setAttribute("cy", y.toFixed(1)); c.setAttribute("r", "8");
    c.style.fill = p.cls; // CSSOM, allowed by the page's CSP (no inline style attributes)
    if (p.stale) c.setAttribute("fill-opacity", "0.35");
    const t = document.createElementNS(SVGNS, "text");
    t.setAttribute("x", (x + 11).toFixed(1)); t.setAttribute("y", (y + 4).toFixed(1));
    t.setAttribute("font-size", "11"); t.style.fill = "currentColor";
    t.textContent = p.label;
    svg.append(c, t);
  });
}

function render(s) {
  const st = s.state, o = st.order, now = Date.now();
  const status = o ? o.status : (s.order ? s.order.status : null);
  $("status-text").textContent = status ? (LABEL[status] || status) : "—";
  const cancelled = status === "CANCELLED";
  $("cancel-text").hidden = !cancelled;
  $("cancel-text").textContent = cancelled ? "This order was cancelled." : "";
  renderSteps(status);
  if (s.order) $("total").textContent = String(s.order.total); // decimal string, shown as sent
  $("payment").textContent = (o && o.payment_status) || (s.order && s.order.payment_status) || "—";
  const promised = (o && o.promised_at) || (s.order && s.order.promised_at);
  $("promised").textContent = promised ? fmtTime(promised) : "—";
  const a = o && o.assignment;
  $("rider").textContent = a && a.active ? `Assigned (${a.assigned_rider_id.slice(0, 8)}…)` : (a ? "Assignment finished" : "Not assigned yet");

  const et = etaText(st.eta, now);
  if (et) {
    $("eta-text").textContent = et;
    const parts = [];
    if (st.eta.estimated_delivery_at) parts.push(`around ${fmtTime(st.eta.estimated_delivery_at)}`);
    parts.push(`method: ${st.eta.eta_method}`, `confidence: ${st.eta.confidence}`);
    if (st.eta.stops_before) parts.push(`${st.eta.stops_before} stop(s) before yours`);
    const b = basisText(st.eta);
    $("eta-detail").textContent = (b ? b + " " : "") + parts.join(" · ");
    $("eta-risk").hidden = !st.eta.at_risk;
  } else {
    $("eta-text").textContent = status === "DELIVERED" ? "Delivered" : status === "CANCELLED" ? "—" : "Unknown";
    $("eta-detail").textContent = staleText(st.stale) || (status && !isTerminal(st) ? "Waiting for the server's estimate." : "");
    $("eta-risk").hidden = true;
  }

  const loc = st.location;
  if (loc) {
    $("pos-text").textContent = `${loc.lat.toFixed(5)}, ${loc.lng.toFixed(5)} — observed ${ageText(loc.observed_at, now)}` +
      (loc.stale ? " (stale: may not reflect where the rider is now)" : "");
  } else {
    $("pos-text").textContent = a && a.active ? "No trustworthy rider position yet." : "No rider position (none assigned).";
  }
  renderMap(s);

  const log = $("log");
  log.replaceChildren();
  st.log.forEach((e) => {
    const li = document.createElement("li");
    li.textContent = `${e.at.toLocaleTimeString()} ${e.event}: ${e.summary}`;
    log.appendChild(li);
  });
}

async function start(orderId, token) {
  stop(null);
  const s = { orderId, token, abort: new AbortController(), state: initialState(), order: null, attempt: 0 };
  session = s;
  $("start").disabled = true;
  $("stop").disabled = false;
  setConn("Loading order…", "connecting");
  try {
    s.order = await loadOrder(s);
  } catch (err) {
    if (session === s) stop(err.message, "error");
    return;
  }
  if (session !== s) return;
  render(s);
  s.tick = setInterval(() => { if (session === s) render(s); }, 5000); // refresh "x s ago"
  connect(s);
}

window.addEventListener("DOMContentLoaded", () => {
  const m = /(?:^|&)order=([0-9a-fA-F-]{36})/.exec(location.hash.slice(1));
  if (m) $("order-id").value = m[1];
  renderSteps(null);

  $("track-form").addEventListener("submit", (ev) => {
    ev.preventDefault();
    const id = $("order-id").value.trim();
    const token = $("token").value.trim();
    if (!UUID.test(id)) { setConn("Enter a valid order UUID.", "error"); return; }
    if (!token) { setConn("Enter an access token.", "error"); return; }
    start(id.toLowerCase(), token);
  });
  $("stop").addEventListener("click", () => stop("Stopped.", "idle"));

  $("login-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const msg = $("login-msg");
    msg.textContent = "Signing in…";
    try {
      const res = await fetch("/api/auth/login", {
        method: "POST", headers: { "Content-Type": "application/json" }, cache: "no-store",
        body: JSON.stringify({ username: $("username").value, password: $("password").value }),
      });
      const body = await readJSON(res);
      $("password").value = "";
      if (!res.ok || !body || !body.token) { msg.textContent = errorText(res.status, body); return; }
      $("token").value = body.token;
      msg.textContent = "Signed in; the token was filled in above.";
    } catch {
      msg.textContent = "Sign-in failed: network error.";
    }
  });
});
