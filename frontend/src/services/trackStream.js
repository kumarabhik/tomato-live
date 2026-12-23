// Authenticated tracking stream client for GET /api/orders/{id}/track.
// fetch + ReadableStream (not EventSource) so the token travels in the
// Authorization header, never in the URL. Reconnects with bounded exponential
// backoff and jitter, resumes with Last-Event-ID, and stops for good on a
// terminal order, a final stream_end, an expired token, or 401/403/404.
// Timers, fetch and randomness are injectable for tests.
import { createSSEParser } from "./sse.js";
import { initialState, apply, seed, isTerminal, shouldReconnect } from "../features/tracking/trackingState.js";

export const BACKOFF_BASE_MS = 1000;
export const BACKOFF_MAX_MS = 15000;
export const IDLE_TIMEOUT_MS = 45000; // server sends ": keepalive" every 15 s

// backoffDelay: attempt 1 → ~1 s, doubling to the 15 s cap; jitter keeps
// 50–100 % of the step so many clients don't reconnect in lockstep.
export function backoffDelay(attempt, random = Math.random) {
  const step = Math.min(BACKOFF_MAX_MS, BACKOFF_BASE_MS * 2 ** Math.max(0, attempt - 1));
  return Math.round(step * (0.5 + random() * 0.5));
}

// conn shapes passed to onConn:
//  {phase:"connecting", attempt}
//  {phase:"live"}
//  {phase:"reconnecting", attempt, delayMs}
//  {phase:"offline"}                         browser offline; resumes on online
//  {phase:"finished"}                        terminal order
//  {phase:"stopped", reason, status?}        UNAUTHORIZED | FORBIDDEN | NOT_FOUND | TOKEN_EXPIRED | <stream_end reason> | HTTP
export function createTrackStream({
  orderId,
  getToken,              // () => {token, expiresAt} | null
  initialOrder = null,
  onState,
  onConn,
  onUnauthorized,
  fetchImpl = (...a) => fetch(...a),
  random = Math.random,
  timers = { setTimeout: (...a) => setTimeout(...a), clearTimeout: (...a) => clearTimeout(...a) },
  now = () => new Date(),
  idleTimeoutMs = IDLE_TIMEOUT_MS,
}) {
  let state = initialOrder ? seed(initialState(), initialOrder) : initialState();
  let attempt = 0;
  let closed = false;
  let paused = false;
  let abort = null;
  let retryTimer = null;
  let idleTimer = null;
  let generation = 0; // fences callbacks of superseded connections

  const emitState = () => onState?.(state);
  const emitConn = (c) => { if (!closed) onConn?.(c); };

  function stop(reason, extra = {}) {
    if (closed) return;
    emitConn({ phase: "stopped", reason, ...extra });
    close();
  }

  function finish() {
    emitConn({ phase: "finished" });
    close();
  }

  function schedule(delayOverrideMs) {
    if (closed) return;
    attempt += 1;
    const delayMs = delayOverrideMs ?? backoffDelay(attempt, random);
    emitConn({ phase: "reconnecting", attempt, delayMs });
    retryTimer = timers.setTimeout(() => { retryTimer = null; connect(); }, delayMs);
  }

  function armIdle(gen) {
    if (idleTimer) timers.clearTimeout(idleTimer);
    idleTimer = timers.setTimeout(() => {
      // Half-open connection: no bytes (not even keepalive) for too long.
      if (gen === generation && abort) abort.abort();
    }, idleTimeoutMs);
  }

  async function connect() {
    if (closed || paused) return;
    const t = getToken();
    if (!t) return stop("UNAUTHORIZED");
    if (t.expiresAt && Date.parse(t.expiresAt) <= now().getTime()) return stop("TOKEN_EXPIRED");

    const gen = ++generation;
    abort = new AbortController();
    emitConn({ phase: "connecting", attempt });
    const headers = { Authorization: `Bearer ${t.token}`, Accept: "text/event-stream" };
    if (state.version >= 0) headers["Last-Event-ID"] = String(state.version);

    let res;
    try {
      res = await fetchImpl(`/api/orders/${encodeURIComponent(orderId)}/track`, { headers, signal: abort.signal, cache: "no-store" });
    } catch {
      if (gen !== generation || closed) return;
      return schedule();
    }
    if (gen !== generation || closed) return;

    if (!res.ok) {
      if (res.status === 401) { onUnauthorized?.(); return stop("UNAUTHORIZED", { status: 401 }); }
      if (res.status === 403) return stop("FORBIDDEN", { status: 403 });
      if (res.status === 404) return stop("NOT_FOUND", { status: 404 });
      if (res.status === 429 || res.status === 503 || res.status >= 500) {
        const ra = Number(res.headers?.get?.("Retry-After"));
        return schedule(Number.isFinite(ra) && ra > 0 ? Math.min(ra * 1000, BACKOFF_MAX_MS * 4) : undefined);
      }
      return stop("HTTP", { status: res.status });
    }

    attempt = 0;
    emitConn({ phase: "live" });
    armIdle(gen);
    const parser = createSSEParser(
      (frame) => {
        if (gen !== generation) return;
        state = apply(state, frame, now());
        emitState();
      },
      () => {},
    );
    try {
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        armIdle(gen);
        parser.push(value);
      }
    } catch {
      // network drop, idle abort or close(); decided below
    }
    if (idleTimer) { timers.clearTimeout(idleTimer); idleTimer = null; }
    if (gen !== generation || closed) return;
    if (isTerminal(state)) return finish();
    if (state.ended?.reason === "LIFETIME_OR_TOKEN_EXPIRY") {
      // The server caps a stream at min(max lifetime, token expiry). If our
      // token is still valid this was the lifetime cap: resume promptly;
      // connect() stops with TOKEN_EXPIRED when the token is what ran out.
      state = { ...state, ended: null };
      return schedule(250);
    }
    if (!shouldReconnect(state)) return stop(state.ended.reason);
    schedule();
  }

  function close() {
    closed = true;
    generation += 1;
    if (retryTimer) timers.clearTimeout(retryTimer);
    if (idleTimer) timers.clearTimeout(idleTimer);
    retryTimer = idleTimer = null;
    abort?.abort();
  }

  // pause drops the connection while the browser reports it is offline
  // (an open stream may not notice for a long time); kick resumes.
  function pause() {
    if (closed || paused) return;
    paused = true;
    generation += 1;
    if (retryTimer) timers.clearTimeout(retryTimer);
    if (idleTimer) timers.clearTimeout(idleTimer);
    retryTimer = idleTimer = null;
    abort?.abort();
    emitConn({ phase: "offline" });
  }

  // kick reconnects now: after pause(), or when a retry is pending
  // (e.g. the browser came back online).
  function kick() {
    if (closed) return;
    if (paused) {
      paused = false;
      attempt = 0;
      connect();
      return;
    }
    if (!retryTimer) return;
    timers.clearTimeout(retryTimer);
    retryTimer = null;
    connect();
  }

  emitState();
  connect();
  return { close, kick, pause, getState: () => state };
}
