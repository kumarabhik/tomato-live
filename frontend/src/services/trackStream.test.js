import { describe, it, expect, vi } from "vitest";
import { createTrackStream, backoffDelay, BACKOFF_MAX_MS } from "./trackStream.js";

// A fake response whose body we control chunk by chunk.
function streamResponse() {
  let ctl;
  const body = new ReadableStream({ start: (c) => (ctl = c) });
  const enc = new TextEncoder();
  return {
    res: { ok: true, status: 200, headers: new Headers(), body },
    send: (text) => ctl.enqueue(enc.encode(text)),
    end: () => ctl.close(),
    fail: () => ctl.error(new TypeError("network")),
  };
}

const frame = (v, s, extra = {}) =>
  `id: ${v}\nevent: order_status\ndata: ${JSON.stringify({ order_id: "o1", status: s, version: v, assignment: null, ...extra })}\n\n`;

// Manual timers: run them explicitly.
function manualTimers() {
  const q = [];
  return {
    q,
    timers: {
      setTimeout: (fn, ms) => { const t = { fn, ms }; q.push(t); return t; },
      clearTimeout: (t) => { const i = q.indexOf(t); if (i >= 0) q.splice(i, 1); },
    },
    // run the first pending timer with the given delay predicate
    runRetry: () => { const i = q.findIndex((t) => t.ms < 45000); const [t] = q.splice(i, 1); t.fn(); return t.ms; },
  };
}

const flush = () => new Promise((r) => setTimeout(r, 0));
const token = (exp = "2999-01-01T00:00:00Z") => () => ({ token: "tok", expiresAt: exp });

describe("backoffDelay", () => {
  it("doubles from ~1 s and caps at 15 s with 50–100 % jitter", () => {
    expect(backoffDelay(1, () => 0)).toBe(500);
    expect(backoffDelay(1, () => 1)).toBe(1000);
    expect(backoffDelay(3, () => 1)).toBe(4000);
    expect(backoffDelay(10, () => 1)).toBe(BACKOFF_MAX_MS);
    expect(backoffDelay(10, () => 0)).toBe(BACKOFF_MAX_MS / 2);
  });
});

describe("createTrackStream", () => {
  it("sends the token in the header, never the URL, and resumes with Last-Event-ID", async () => {
    const calls = [];
    const s1 = streamResponse();
    const s2 = streamResponse();
    const responses = [s1, s2];
    const fetchImpl = vi.fn(async (url, init) => { calls.push({ url, init }); return responses.shift().res; });
    const t = manualTimers();
    const conns = [];
    let state;
    const ts = createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: t.timers, random: () => 1, onState: (s) => (state = s), onConn: (c) => conns.push(c) });
    await flush();
    expect(calls[0].url).toBe("/api/orders/o1/track");
    expect(calls[0].url).not.toMatch(/tok/);
    expect(calls[0].init.headers.Authorization).toBe("Bearer tok");
    expect(calls[0].init.headers["Last-Event-ID"]).toBeUndefined();

    s1.send(frame(2, "ACCEPTED"));
    s1.send(frame(3, "READY"));
    await flush();
    expect(state.version).toBe(3);
    s1.fail(); // network drop
    await flush();
    expect(conns.at(-1)).toMatchObject({ phase: "reconnecting", attempt: 1, delayMs: 1000 });
    t.runRetry();
    await flush();
    expect(calls[1].init.headers["Last-Event-ID"]).toBe("3");
    s2.send(frame(3, "READY")); // replayed duplicate
    s2.send(frame(4, "PICKED_UP"));
    await flush();
    expect(state.version).toBe(4);
    expect(state.duplicates).toBe(1);
    ts.close();
  });

  it("backs off with growing delays while the server is unreachable, and kick() retries now", async () => {
    const fetchImpl = vi.fn(async () => { throw new TypeError("offline"); });
    const t = manualTimers();
    const conns = [];
    const ts = createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: t.timers, random: () => 1, onConn: (c) => conns.push(c) });
    await flush();
    const delays = [];
    for (let i = 0; i < 6; i++) { delays.push(t.runRetry()); await flush(); }
    expect(delays).toEqual([1000, 2000, 4000, 8000, 15000, 15000]);
    ts.kick();
    await flush();
    expect(fetchImpl).toHaveBeenCalledTimes(8);
    ts.close();
  });

  it("stops after a terminal status without reconnecting", async () => {
    const s1 = streamResponse();
    const fetchImpl = vi.fn(async () => s1.res);
    const t = manualTimers();
    const conns = [];
    createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: t.timers, onConn: (c) => conns.push(c) });
    await flush();
    s1.send(frame(7, "DELIVERED"));
    s1.end();
    await flush();
    expect(conns.at(-1)).toEqual({ phase: "finished" });
    expect(fetchImpl).toHaveBeenCalledTimes(1);
  });

  it("stops for good on 401 (and reports it), 403 and 404", async () => {
    for (const [code, reason] of [[401, "UNAUTHORIZED"], [403, "FORBIDDEN"], [404, "NOT_FOUND"]]) {
      const onUnauthorized = vi.fn();
      const conns = [];
      const fetchImpl = vi.fn(async () => ({ ok: false, status: code, headers: new Headers() }));
      createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: manualTimers().timers, onConn: (c) => conns.push(c), onUnauthorized });
      await flush();
      expect(conns.at(-1)).toMatchObject({ phase: "stopped", reason });
      expect(onUnauthorized).toHaveBeenCalledTimes(code === 401 ? 1 : 0);
    }
  });

  it("does not connect with an expired token", async () => {
    const fetchImpl = vi.fn();
    const conns = [];
    createTrackStream({ orderId: "o1", getToken: token("2000-01-01T00:00:00Z"), fetchImpl, timers: manualTimers().timers, onConn: (c) => conns.push(c) });
    await flush();
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(conns.at(-1)).toMatchObject({ phase: "stopped", reason: "TOKEN_EXPIRED" });
  });

  it("treats AUTHORIZATION_REVOKED as final but resumes after a lifetime cap while the token is valid", async () => {
    const a = streamResponse();
    const b = streamResponse();
    const queue = [a, b];
    const fetchImpl = vi.fn(async () => queue.shift().res);
    const t = manualTimers();
    const conns = [];
    createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: t.timers, onConn: (c) => conns.push(c) });
    await flush();
    a.send(frame(2, "ACCEPTED") + 'event: stream_end\ndata: {"reason":"LIFETIME_OR_TOKEN_EXPIRY"}\n\n');
    a.end();
    await flush();
    expect(conns.at(-1)).toMatchObject({ phase: "reconnecting", delayMs: 250 });
    t.runRetry();
    await flush();
    b.send('event: stream_end\ndata: {"reason":"AUTHORIZATION_REVOKED"}\n\n');
    b.end();
    await flush();
    expect(conns.at(-1)).toMatchObject({ phase: "stopped", reason: "AUTHORIZATION_REVOKED" });
  });

  it("honours Retry-After on 429", async () => {
    const fetchImpl = vi.fn(async () => ({ ok: false, status: 429, headers: new Headers({ "Retry-After": "3" }) }));
    const conns = [];
    const ts = createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: manualTimers().timers, onConn: (c) => conns.push(c) });
    await flush();
    expect(conns.at(-1)).toMatchObject({ phase: "reconnecting", delayMs: 3000 });
    ts.close();
  });

  it("aborts a silent (half-open) connection after the idle timeout and reconnects", async () => {
    const s1 = streamResponse();
    let aborted = false;
    const fetchImpl = vi.fn(async (url, init) => {
      init.signal.addEventListener("abort", () => { aborted = true; s1.fail(); });
      return s1.res;
    });
    const t = manualTimers();
    const conns = [];
    const ts = createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: t.timers, onConn: (c) => conns.push(c), idleTimeoutMs: 45000 });
    await flush();
    const idle = t.q.find((x) => x.ms === 45000);
    idle.fn();
    await flush();
    expect(aborted).toBe(true);
    expect(conns.at(-1).phase).toBe("reconnecting");
    ts.close();
  });

  it("pauses while offline and resumes from the last version when back online", async () => {
    const a = streamResponse();
    const b = streamResponse();
    const queue = [a, b];
    const calls = [];
    const fetchImpl = vi.fn(async (url, init) => { calls.push(init); return queue.shift().res; });
    const t = manualTimers();
    const conns = [];
    const ts = createTrackStream({ orderId: "o1", getToken: token(), fetchImpl, timers: t.timers, onConn: (c) => conns.push(c) });
    await flush();
    a.send(frame(5, "READY"));
    await flush();
    ts.pause();
    await flush();
    expect(conns.at(-1)).toEqual({ phase: "offline" });
    expect(calls[0].signal.aborted).toBe(true);
    expect(t.q.filter((x) => x.ms < 45000)).toHaveLength(0); // no retry while offline
    ts.kick();
    await flush();
    expect(calls[1].headers["Last-Event-ID"]).toBe("5");
    expect(conns.at(-1)).toEqual({ phase: "live" });
    ts.close();
  });
});
