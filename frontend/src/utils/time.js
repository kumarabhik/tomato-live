// Duration and age helpers. Ages are computed against an anchor the caller
// chooses: the server's as_of plus the local time elapsed since the response
// arrived, so a skewed browser clock does not distort them.

export function fmtDuration(sec) {
  if (sec == null || !Number.isFinite(sec)) return "—";
  const s = Math.max(0, Math.round(sec));
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return s % 60 && m < 10 ? `${m} min ${s % 60} s` : `${m} min`;
  const h = Math.floor(m / 60);
  return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
}

// serverNow estimates the server clock now: as_of + local time since receipt.
export function serverNow(asOf, receivedAtMs, nowMs = Date.now()) {
  const t = Date.parse(asOf);
  if (!Number.isFinite(t)) return nowMs;
  return t + Math.max(0, nowMs - receivedAtMs);
}

// secondsSince returns whole seconds from iso to the reference time (ms).
export function secondsSince(iso, refMs) {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return null;
  return (refMs - t) / 1000;
}

// withReceipt wraps a query function so the result carries the local receipt
// time, used to anchor server-relative countdowns.
export function withReceipt(fn) {
  return async (...args) => {
    const data = await fn(...args);
    return { data, receivedAt: Date.now() };
  };
}
