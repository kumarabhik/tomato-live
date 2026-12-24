// waitUntil polls `probe` until it returns a truthy value, the deadline passes
// or the signal aborts. Used by the guided demo to wait for SERVER-confirmed
// state (an order version, an offer, a free slot); it never fabricates a
// result: on timeout it throws, and the step is shown as not confirmed.
export class WaitTimeout extends Error {
  constructor(what, ms) {
    super(`Still waiting for ${what} after ${Math.round(ms / 1000)} s.`);
    this.name = "WaitTimeout";
  }
}

export function sleep(ms, signal) {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) return reject(signal.reason || new DOMException("Aborted", "AbortError"));
    const t = setTimeout(resolve, ms);
    signal?.addEventListener("abort", () => {
      clearTimeout(t);
      reject(signal.reason || new DOMException("Aborted", "AbortError"));
    }, { once: true });
  });
}

export async function waitUntil(probe, { what = "the server", timeoutMs = 60_000, everyMs = 1000, signal, now = () => Date.now() } = {}) {
  const start = now();
  for (;;) {
    const v = await probe();
    if (v) return v;
    if (now() - start >= timeoutMs) throw new WaitTimeout(what, timeoutMs);
    await sleep(everyMs, signal);
  }
}
