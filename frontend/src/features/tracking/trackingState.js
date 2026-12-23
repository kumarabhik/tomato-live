// Tracking state reducer. Adapted from internal/transport/http/web/state.mjs
// (repo-internal, ADR D37). Changes from the original: the snapshot of the
// REST order is merged in (seed), duplicate/replayed frames are counted, and
// the rider id field accepts both the stream's `assigned_rider_id` and the
// REST `rider_id`. Pure: no DOM, network or clock of its own.
//
// Contract (README "Live tracking", api/openapi.json):
//  - order_status carries the public version; an older or equal version never
//    overwrites a newer one (monotone, also suppresses replay duplicates);
//  - rider_location is fenced to the current assignment_id;
//  - eta_update clears stale; tracking_stale clears the ETA (unknown, never guessed);
//  - DELIVERED / CANCELLED are terminal; stream_end says why the server closed.

export const STEPS = ["PLACED", "ACCEPTED", "READY", "PICKED_UP", "DELIVERED"];
export const TERMINAL = new Set(["DELIVERED", "CANCELLED"]);
export const FINAL_END = new Set(["AUTHORIZATION_REVOKED", "LIFETIME_OR_TOKEN_EXPIRY"]);

const LOG_MAX = 30;

export function initialState() {
  return {
    order: null,      // last order_status payload (stream shape)
    version: -1,      // its public version; also the Last-Event-ID
    location: null,   // last rider_location (fenced)
    eta: null,        // last eta_update, null when unknown
    stale: null,      // last tracking_stale while there is no ETA
    ended: null,      // stream_end payload
    duplicates: 0,    // order_status frames ignored as not newer
    lastEventAt: null,
    log: [],
  };
}

// seed applies a REST order (GET /api/orders/{id}) as the starting view, so
// the page shows something before the first frame. It never lowers a version.
export function seed(s, order) {
  if (!order || order.version <= s.version) return s;
  const a = order.assignment;
  return {
    ...s,
    version: order.version,
    order: {
      order_id: order.id, status: order.status, version: order.version,
      payment_status: order.payment_status, promised_at: order.promised_at,
      assignment: a ? { assignment_id: a.assignment_id, assigned_rider_id: a.rider_id, active: a.active } : null,
    },
  };
}

function logged(s, event, summary, now) {
  return { ...s, lastEventAt: now, log: [{ at: now, event, summary }, ...s.log].slice(0, LOG_MAX) };
}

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
        return logged({ ...s, duplicates: s.duplicates + 1 }, frame.event, `version ${v} ignored (have ${s.version})`, now);
      }
      const next = { ...s, order: d, version: v };
      const newAssign = d.assignment?.assignment_id ?? null;
      if (s.location && s.location.assignment_id !== newAssign) next.location = null;
      if (TERMINAL.has(d.status)) {
        next.eta = null;
        next.stale = null;
        next.location = null;
      }
      return logged(next, frame.event, `${d.status} (v${v})`, now);
    }
    case "order_event":
      return logged(s, frame.event, `${d.type || "event"} ${d.status || ""} (v${d.version})`.trim(), now);
    case "rider_location": {
      const cur = s.order?.assignment?.assignment_id;
      if (!cur || d.assignment_id !== cur) {
        return logged(s, frame.event, "position for another assignment ignored", now);
      }
      return logged({ ...s, location: d }, frame.event, d.stale ? "position (stale)" : "position", now);
    }
    case "eta_update":
      if (isTerminal(s)) return logged(s, frame.event, "ETA after terminal ignored", now);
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

export function shouldReconnect(s) {
  if (isTerminal(s)) return false;
  if (s.ended && FINAL_END.has(s.ended.reason)) return false;
  return true;
}

export function stepIndex(status) {
  return STEPS.indexOf(status);
}

export const STATUS_LABEL = {
  PLACED: "Order placed",
  ACCEPTED: "Restaurant preparing",
  READY: "Ready for pickup",
  PICKED_UP: "On the way",
  DELIVERED: "Delivered",
  CANCELLED: "Cancelled",
};

const STALE_REASONS = {
  RIDER_LOCATION_UNKNOWN: "The rider's location is unknown right now.",
  RIDER_LOCATION_STALE: "The rider's last position is too old to estimate arrival.",
  RIDER_OFFLINE: "The rider appears offline.",
  AWAITING_RIDER: "Waiting for a rider to accept the order.",
  ROUTE_PLAN_UNAVAILABLE: "The rider's route is not available yet.",
  DELIVERED: "Delivered.",
  CANCELLED: "Cancelled.",
  DATA_UNAVAILABLE: "Tracking data is temporarily unavailable.",
};

export function staleText(stale) {
  if (!stale) return null;
  return STALE_REASONS[stale.reason] || `No reliable estimate (${stale.reason || "unknown reason"}).`;
}

export function basisText(eta) {
  if (eta?.basis === "ROUGH_PRE_DISPATCH") return "Rough estimate — no rider is assigned yet.";
  return null;
}

// etaView classifies the ETA for display: "estimated" (server estimate),
// "rough" (pre-dispatch basis), "stale" (server says no reliable estimate),
// "unavailable" (nothing known yet), or "final" (terminal order).
export function etaView(s) {
  if (isTerminal(s)) return { kind: "final", minutes: null };
  if (s.eta && s.eta.eta_seconds != null) {
    const minutes = Math.max(1, Math.round(s.eta.eta_seconds / 60));
    let range = null;
    if (Array.isArray(s.eta.eta_range_seconds)) {
      const [lo, hi] = s.eta.eta_range_seconds.map((x) => Math.max(1, Math.round(x / 60)));
      if (lo !== hi) range = [lo, hi];
    }
    return { kind: s.eta.basis === "ROUGH_PRE_DISPATCH" ? "rough" : "estimated", minutes, range };
  }
  if (s.stale) return { kind: "stale", minutes: null, reason: s.stale.reason };
  return { kind: "unavailable", minutes: null };
}

export function ageText(iso, nowMs) {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return "";
  const sec = Math.max(0, Math.round((nowMs - t) / 1000));
  if (sec < 90) return `${sec} s ago`;
  return `${Math.round(sec / 60)} min ago`;
}
