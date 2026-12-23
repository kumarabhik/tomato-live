// Rider location session (F2-06). Implements the backend ingestion protocol:
//   POST /api/riders/{id}/session -> {token, session_epoch, expires_at}
//   POST /api/riders/{id}/location {lat, lng, seq, accuracy?} with that token
// seq is strictly increasing within the epoch; a new session (new epoch)
// restarts it. The session token is held in memory only (never in a URL or
// storage): reloading the page ends sharing, and starting again opens a new
// epoch, which the server treats as the current one.
//
// Error handling follows the server's codes:
//   STALE_LOCATION_SAMPLE (409)   the sample was not newer; skip it, keep going
//   SESSION_SUPERSEDED (401)      another tab/device started a newer session:
//                                 stop and let the rider decide (no stealing)
//   SESSION_RECOVERY_REQUIRED /
//   SESSION_REQUIRED (401)        rotate once automatically, then resend
//   LOCATION_UNAVAILABLE (503),
//   network failure               keep the sample count, retry with backoff
//   RATE_LIMITED (429)            wait Retry-After
import { create } from "zustand";
import { sendLocation, startLocationSession } from "../../services/api.js";

const RENEW_BEFORE_MS = 60_000;

export const useLocationSession = create((set, get) => ({
  riderId: null,
  token: null,
  epoch: null,
  expiresAt: null,
  seq: 0,
  source: "off", // "off" | "device" | "simulation"
  status: "idle", // idle | starting | sharing | retrying | stopped
  lastAck: null, // {server_time, position_quality, session_aware, lat, lng, seq}
  lastError: null, // ApiError
  sent: 0,
  rejected: 0,
  backoffUntil: 0,

  reset() {
    set({ riderId: null, token: null, epoch: null, expiresAt: null, seq: 0, source: "off", status: "idle", lastAck: null, lastError: null, sent: 0, rejected: 0, backoffUntil: 0 });
  },

  async start(authToken, riderId, source) {
    set({ status: "starting", lastError: null, source, riderId });
    try {
      const s = await startLocationSession(authToken, riderId);
      set({ token: s.token, epoch: s.session_epoch, expiresAt: s.expires_at, seq: 0, status: "sharing", lastError: null, backoffUntil: 0 });
      return true;
    } catch (e) {
      set({ status: "stopped", lastError: e, source: "off" });
      return false;
    }
  },

  stop() {
    // The server needs no call: presence simply goes stale, then offline.
    set({ source: "off", status: "idle", token: null, epoch: null, expiresAt: null, seq: 0 });
  },

  // send posts one sample. Returns true when the server accepted it.
  async send(authToken, sample, nowMs = Date.now()) {
    const st = get();
    if (!st.token || st.source === "off" || st.status === "stopped" || st.status === "starting") return false;
    if (nowMs < st.backoffUntil) return false;
    // Rotate shortly before the session token expires.
    if (st.expiresAt && Date.parse(st.expiresAt) - nowMs < RENEW_BEFORE_MS) {
      const ok = await get().start(authToken, st.riderId, st.source);
      if (!ok) return false;
    }
    const seq = get().seq + 1;
    set({ seq });
    try {
      const ack = await sendLocation(get().token, get().riderId, { ...sample, seq });
      set((s) => ({ status: "sharing", lastError: null, lastAck: { ...ack, lat: sample.lat, lng: sample.lng, seq }, sent: s.sent + 1 }));
      return true;
    } catch (e) {
      return get().handleError(authToken, e, sample, nowMs);
    }
  },

  async handleError(authToken, e, sample, nowMs) {
    const st = get();
    switch (e.code) {
      case "STALE_LOCATION_SAMPLE":
        set((s) => ({ rejected: s.rejected + 1, lastError: e }));
        return false;
      case "SESSION_SUPERSEDED":
        set({ status: "stopped", lastError: e, token: null, source: "off" });
        return false;
      case "SESSION_RECOVERY_REQUIRED":
      case "SESSION_REQUIRED":
      case "UNAUTHENTICATED": {
        // UNAUTHENTICATED here is the session token (expired or rejected);
        // rotating uses the sign-in token, whose own 401 signs out normally.
        const ok = await get().start(authToken, st.riderId, st.source);
        if (!ok) return false;
        const seq = 1;
        set({ seq });
        try {
          const ack = await sendLocation(get().token, get().riderId, { ...sample, seq });
          set((s) => ({ status: "sharing", lastError: null, lastAck: { ...ack, lat: sample.lat, lng: sample.lng, seq }, sent: s.sent + 1 }));
          return true;
        } catch (e2) {
          set({ status: "stopped", lastError: e2, source: "off", token: null });
          return false;
        }
      }
      case "RATE_LIMITED": {
        const secs = Number(e.details?.retry_after_seconds) || 1;
        set({ status: "retrying", lastError: e, backoffUntil: nowMs + secs * 1000 });
        return false;
      }
      case "FORBIDDEN":
        set({ status: "stopped", lastError: e, source: "off", token: null });
        return false;
      default:
        // Network failure, LOCATION_UNAVAILABLE, 5xx: keep the session, back off.
        set({ status: "retrying", lastError: e, backoffUntil: nowMs + 3000 });
        return false;
    }
  },
}));
