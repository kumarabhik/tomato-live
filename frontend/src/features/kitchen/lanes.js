// Kitchen lanes and allowed actions, derived only from server state.
// The restaurant role may move an order to ACCEPTED, READY or CANCELLED
// (internal/domain/order: mayTarget). PICKED_UP and DELIVERED belong to the
// assigned rider; the kitchen UI has no control for them at all.

export const LANES = [
  { id: "unpaid", label: "Awaiting payment", hint: "Placed, not paid yet. It can't be accepted until the payment arrives." },
  { id: "new", label: "New — accept", hint: "Paid and waiting for you to accept." },
  { id: "preparing", label: "Preparing", hint: "Accepted. Mark ready when the food is packed." },
  { id: "waiting", label: "Ready — finding a rider", hint: "Ready, no rider has accepted yet." },
  { id: "assigned", label: "Rider assigned", hint: "A rider accepted. Hand over only after the rider confirms pickup in their app." },
  { id: "out", label: "Picked up", hint: "The rider confirmed pickup." },
  { id: "done", label: "Completed or cancelled", hint: "Delivered or cancelled orders." },
];

export function laneOf(o) {
  switch (o.status) {
    case "PLACED":
      return o.payment_status === "PAID" ? "new" : "unpaid";
    case "ACCEPTED":
      return "preparing";
    case "READY":
      return o.assignment?.active ? "assigned" : "waiting";
    case "PICKED_UP":
      return "out";
    default:
      return "done";
  }
}

// actionsFor lists what the kitchen may request for this order now. The
// server re-checks every request; this only avoids offering doomed buttons.
export function actionsFor(o) {
  const a = [];
  if (o.status === "PLACED" && o.payment_status === "PAID") a.push("ACCEPTED");
  if (o.status === "ACCEPTED") a.push("READY");
  if (o.status === "PLACED" || o.status === "ACCEPTED" || o.status === "READY") a.push("CANCELLED");
  return a;
}

export const ACTION_LABEL = {
  ACCEPTED: "Accept order",
  READY: "Mark ready",
  CANCELLED: "Cancel order",
};

// matches implements the search box: order id prefix, item name or
// restaurant name, case-insensitive.
export function matches(o, q) {
  const s = q.trim().toLowerCase();
  if (!s) return true;
  if (o.id.toLowerCase().startsWith(s.replace(/^#/, ""))) return true;
  return (o.items || []).some((it) => it.name?.toLowerCase().includes(s));
}

// prepState compares now with the server's prep_due_at.
export function prepState(o, nowMs) {
  if (o.status !== "ACCEPTED" || !o.prep_due_at) return null;
  const due = Date.parse(o.prep_due_at);
  if (!Number.isFinite(due)) return null;
  const left = (due - nowMs) / 1000;
  return { left, overdue: left < 0 };
}
