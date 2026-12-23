// Tracker state: applies tracking-stream frames to a plain object. No DOM,
// no network, no clock of its own (callers pass `now`), so it is unit-tested
// under Node. Rules mirror the API contract (README "Live tracking"):
//  - order_status carries the public version; an older or equal version never
//    overwrites a newer one (monotone);
//  - rider_location / eta_update / tracking_stale have no id and describe the
//    current live view; tracking_stale clears the ETA (unknown, never guessed);
//  - DELIVERED / CANCELLED are terminal; stream_end says why the server closed.

export const STEPS = ["PLACED", "ACCEPTED", "READY", "PICKED_UP", "DELIVERED"];
export const TERMINAL = new Set(["DELIVERED", "CANCELLED"]);

// stream_end reasons after which reconnecting with the same token is futile.
const FINAL_END = new Set(["AUTHORIZATION_REVOKED", "LIFETIME_OR_TOKEN_EXPIRY"]);

export function initialState() {
  return {
    order: null,        // last order_status payload
    version: -1,        // its public version (also the Last-Event-ID)
    location: null,     // last rider_location payload
    eta: null,          // last eta_update payload, null when unknown
    stale: null,        // last tracking_stale payload while no ETA
    ended: null,        // stream_end payload
    lastEventAt: null,  // client time of the last frame (Date)
    log: [],            // most recent frames, newest first (bounded)
  };
}

const LOG_MAX = 20;

function logged(s, event, summary, now) {
  const log = [{ at: now, event, summary }, ...s.log].slice(0, LOG_MAX);
  return { ...s, log, lastEventAt: now };
}

// apply returns the next state for one parsed frame {id, event, data}.
// Invalid JSON or unknown events are logged and otherwise ignored.
export function apply(s, frame, now) {
  let d;
  try {
    d = JSON.parse(frame.data);
  } catch {
    return logged(s, frame.event, "unreadable frame ignored", now);
  }
  switch (frame.event) {
    case "order_status": {
      const v = Number(frame.id ?? d.version);
      if (!Number.isFinite(v) || v <= s.version) {
        return logged(s, frame.event, `version ${v} ignored (have ${s.version})`, now);
      }
      let next = { ...s, order: d, version: v };
      // A new assignment invalidates the previous rider's position.
      const newAssign = d.assignment && d.assignment.assignment_id;
      if (s.location && s.location.assignment_id !== newAssign) next.location = null;
      if (TERMINAL.has(d.status)) { next.eta = null; next.stale = null; }
      return logged(next, frame.event, `${d.status} (v${v})`, now);
    }
    case "order_event":
      // Replayed history after a reconnect; the canonical order_status follows.
      return logged(s, frame.event, `${d.type || "event"} ${d.status || ""} (v${d.version})`.trim(), now);
    case "rider_location": {
      const cur = s.order && s.order.assignment && s.order.assignment.assignment_id;
      if (cur && d.assignment_id !== cur) {
        return logged(s, frame.event, "position for a previous assignment ignored", now);
      }
      return logged({ ...s, location: d }, frame.event, d.stale ? "position (stale)" : "position", now);
    }
    case "eta_update":
      return logged({ ...s, eta: d, stale: null }, frame.event, `ETA ${d.eta_seconds}s`, now);
    case "tracking_stale":
      return logged({ ...s, eta: null, stale: d }, frame.event, d.reason || "stale", now);
    case "stream_end":
      return logged({ ...s, ended: d }, frame.event, d.reason || "ended", now);
    default:
      return logged(s, frame.event, "unknown event ignored", now);
  }
}

export function isTerminal(s) {
  return !!(s.order && TERMINAL.has(s.order.status));
}

// shouldReconnect: after the stream closes, retry unless the order is
// finished or the server said the token can no longer be used.
export function shouldReconnect(s) {
  if (isTerminal(s)) return false;
  if (s.ended && FINAL_END.has(s.ended.reason)) return false;
  return true;
}

// stepIndex: position of the status in the happy-path progress list, or -1
// (CANCELLED is shown separately, never as a step).
export function stepIndex(status) {
  return STEPS.indexOf(status);
}

// etaText renders an ETA payload as words, or null when unknown.
export function etaText(eta, nowMs) {
  if (!eta || eta.eta_seconds == null) return null;
  const mins = Math.max(1, Math.round(eta.eta_seconds / 60));
  let t = `About ${mins} min`;
  if (Array.isArray(eta.eta_range_seconds)) {
    const [lo, hi] = eta.eta_range_seconds.map((x) => Math.max(1, Math.round(x / 60)));
    if (lo !== hi) t += ` (${lo}–${hi} min)`;
  }
  return t;
}

// staleText explains why there is no ETA, using the server's reason code.
const STALE_REASONS = {
  RIDER_LOCATION_UNKNOWN: "The rider's location is unknown right now.",
  RIDER_LOCATION_STALE: "The rider's last position is too old to estimate arrival.",
  RIDER_OFFLINE: "The rider appears offline.",
  AWAITING_RIDER: "Waiting for a rider to accept the order.",
  ROUTE_PLAN_UNAVAILABLE: "The rider's route is not available yet.",
  DELIVERED: "Delivered.",
  CANCELLED: "Cancelled.",
  DATA_UNAVAILABLE: "Tracking data is temporarily unavailable; reconnecting.",
};

// basisText explains a qualified estimate (eta_update "basis").
export function basisText(eta) {
  if (!eta || !eta.basis) return null;
  if (eta.basis === "ROUGH_PRE_DISPATCH") return "Rough estimate: no rider is assigned yet.";
  return null;
}
export function staleText(stale) {
  if (!stale) return null;
  return STALE_REASONS[stale.reason] || `No reliable estimate (${stale.reason || "unknown reason"}).`;
}

// ageText: "12 s ago" for an ISO timestamp, from the caller's clock.
export function ageText(iso, nowMs) {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return "";
  const s = Math.max(0, Math.round((nowMs - t) / 1000));
  if (s < 90) return `${s} s ago`;
  return `${Math.round(s / 60)} min ago`;
}
