// tokenClaims reads a JWT's payload WITHOUT verifying it. The result is used
// only for display and client-side expiry hints; the backend verifies every
// request and remains the only authority.
export function tokenClaims(token) {
  try {
    const part = token.split(".")[1];
    const b64 = part.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(part.length / 4) * 4, "=");
    return JSON.parse(atob(b64));
  } catch {
    return null;
  }
}

// tokenExpiry returns the exp claim as an ISO string, or null.
export function tokenExpiry(token) {
  const c = tokenClaims(token);
  return c && Number.isFinite(c.exp) ? new Date(c.exp * 1000).toISOString() : null;
}

export function isExpired(expiresAt, nowMs = Date.now()) {
  if (!expiresAt) return false;
  return Date.parse(expiresAt) <= nowMs;
}
