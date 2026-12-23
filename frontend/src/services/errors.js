// errorText maps backend error codes to customer-facing sentences. Unknown
// codes fall back to the server's own message, so nothing is invented.
const TEXT = {
  NETWORK: "The server could not be reached. Check your connection and try again.",
  UNAUTHENTICATED: "Your session has ended. Please sign in again.",
  FORBIDDEN: "Your account is not allowed to do that.",
  NOT_FOUND: "We couldn't find that. It may not exist, or it may belong to another account.",
  PAYMENT_REQUIRED: "This order hasn't been paid yet.",
  CANCEL_AFTER_PICKUP: "The rider already has your food, so this order can no longer be cancelled.",
  ORDER_TERMINAL: "This order is already finished.",
  IDEMPOTENCY_KEY_CONFLICT: "This checkout was already submitted with a different basket. Review your basket and try again.",
  RATE_LIMITED: "Too many requests. Please wait a moment and try again.",
  DEMO_PAYMENTS_DISABLED: "Demo payments are not configured on this server.",
  INVALID_CREDENTIALS: "That username and password don't match.",
  LOGIN_BUSY: "Sign-in is busy right now. Please try again in a moment.",
  ILLEGAL_TRANSITION: "That change isn't allowed for the order's current status.",
  ASSIGNMENT_ENDED: "This order is no longer assigned to that rider.",
  DEPENDENCY_UNAVAILABLE: "A backend dependency is temporarily unavailable. Please try again.",
  OFFER_EXPIRED: "This offer expired before it was accepted. The order goes back to dispatch.",
  OFFER_DECLINED: "This offer was already declined.",
  NO_ACTIVE_ASSIGNMENT: "Only the rider currently assigned to this order can do that.",
  DISPATCH_NOT_READY: "Dispatch isn't running on this server, so the order can't be marked ready.",
  STALE_LOCATION_SAMPLE: "That position was older than one the server already has, so it was ignored.",
  SESSION_SUPERSEDED: "A newer location session started elsewhere. Start a new session here to keep sharing.",
  SESSION_REQUIRED: "Start a location session before sharing your position.",
  SESSION_RECOVERY_REQUIRED: "The server lost the location session. Start a new session to continue.",
  LOCATION_UNAVAILABLE: "The location service is temporarily unavailable. Positions aren't being recorded.",
};

export function errorText(err) {
  if (!err) return "";
  if (err.code === "RATE_LIMITED") {
    const secs = Number(err.details?.retry_after_seconds);
    return Number.isFinite(secs) && secs > 0 ? `Too many requests. Try again in ${secs} s.` : TEXT.RATE_LIMITED;
  }
  if (TEXT[err.code]) return TEXT[err.code];
  if (err.status === 404) return TEXT.NOT_FOUND;
  if (err.status === 403) return TEXT.FORBIDDEN;
  return err.message || "Something went wrong.";
}

// requestRef is shown under error messages so a support conversation can
// quote the server's request id.
export function requestRef(err) {
  return err?.requestId ? `Ref ${err.requestId.slice(0, 8)}` : "";
}
