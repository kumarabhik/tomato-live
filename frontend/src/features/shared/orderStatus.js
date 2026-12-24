// Shared vocabulary for order states across the workspaces. Labels describe
// what the backend state means for the person looking; they never imply a
// state the server has not reported.
export const ORDER_STATUSES = ["PLACED", "ACCEPTED", "READY", "PICKED_UP", "DELIVERED", "CANCELLED"];

export const STATUS_TONE = {
  PLACED: "pill-saffron",
  ACCEPTED: "pill-sky",
  READY: "pill-tomato",
  PICKED_UP: "pill-basil",
  DELIVERED: "pill-neutral",
  CANCELLED: "pill-neutral",
};

// Map colours (also used in legends). Chosen to stay distinguishable on the
// light and dark basemaps; each map legend names them in text too.
export const STATUS_COLOR = {
  PLACED: "#d97706",
  ACCEPTED: "#2563eb",
  READY: "#e5484d",
  PICKED_UP: "#16a34a",
  DELIVERED: "#64748b",
  CANCELLED: "#94a3b8",
};

export const OPS_STATUS_LABEL = {
  PLACED: "Placed",
  ACCEPTED: "Accepted",
  READY: "Ready",
  PICKED_UP: "Picked up",
  DELIVERED: "Delivered",
  CANCELLED: "Cancelled",
};

export const PAYMENT_LABEL = {
  PENDING: { label: "Unpaid", tone: "pill-saffron" },
  PAID: { label: "Paid", tone: "pill-basil" },
  REFUND_PENDING: { label: "Refund pending", tone: "pill-sky" },
  REFUNDED: { label: "Refunded", tone: "pill-neutral" },
};

export const PRESENCE = {
  ONLINE: { label: "Online", tone: "pill-basil", color: "#16a34a" },
  OFFLINE: { label: "Offline", tone: "pill-neutral", color: "#94a3b8" },
  UNKNOWN: { label: "Unknown", tone: "pill-saffron", color: "#d97706" },
  UNAVAILABLE: { label: "Presence unavailable", tone: "pill-tomato", color: "#e5484d" },
};

export const NOT_DISPATCHABLE = {
  OFFLINE: "offline",
  UNKNOWN: "no recent position",
  STALE_POSITION: "no accurate position in the last 55 s",
};

export const PLANNER_LABEL = {
  baseline_fifo: "Baseline order (first in, first out)",
  exact: "Exact route planner",
  vroom: "VROOM route optimizer",
};

export const PLAN_OUTCOME = {
  BASELINE: "No route planning (feature off or single order)",
  APPLIED: "Planned route applied",
  STALE_FIFO: "Plan arrived too late; baseline order kept",
  INVALID_FIFO: "Plan rejected as invalid; baseline order kept",
  PENDING: "Plan not decided yet",
};

export const shortId = (id) => (id ? String(id).slice(0, 8) : "—");
