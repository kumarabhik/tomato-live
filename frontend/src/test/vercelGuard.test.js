// Regression guard for frontend/vercel.json: the Vercel deployment must route
// and protect exactly like deploy/Caddyfile (ADR D42). Backend paths go to the
// API before the SPA fallback, API and SSE responses are never cached at the
// CDN, and the web app carries the same security headers.
import { describe, it, expect } from "vitest";
import { readFileSync } from "node:fs";

const raw = readFileSync("vercel.json", "utf8");
const cfg = JSON.parse(raw);
const caddy = readFileSync("../deploy/Caddyfile", "utf8");

const fallback = cfg.rewrites.at(-1);
const external = cfg.rewrites.slice(0, -1);
const isBackend = (r) => r.destination.startsWith("https://");
const headersFor = (source) => Object.fromEntries((cfg.headers.find((h) => h.source === source)?.headers ?? []).map((h) => [h.key.toLowerCase(), h.value]));
// The two regex sources use no named parameters, so they are plain regexes.
const matches = (source, path) => new RegExp(`^${source}$`).test(path);

describe("vercel.json", () => {
  it("proxies every Caddy backend path to one HTTPS origin, before the SPA fallback", () => {
    const caddyPaths = caddy.match(/@backend path ([^\n]+)/)[1].trim().split(/\s+/);
    const sources = external.map((r) => r.source);
    for (const p of caddyPaths) expect(sources).toContain(p.replace(/\*$/, ":path*"));
    expect(external.every(isBackend)).toBe(true);
    expect(new Set(external.map((r) => new URL(r.destination).origin)).size).toBe(1);
    for (const r of external) expect(new URL(r.destination).pathname).toBe(r.source.replace(":path+", ":path*"));
    expect(fallback.destination).toBe("/index.html");
  });

  it("falls back to the SPA for client routes, never for missing assets or source maps", () => {
    for (const p of ["/", "/login", "/demo", "/customer/orders/abc", "/showcase/journey"]) expect(matches(fallback.source, p)).toBe(true);
    for (const p of ["/assets/gone.js", "/assets/index.js.map", "/theme-init.js.map"]) expect(matches(fallback.source, p)).toBe(false);
  });

  it("disables CDN caching on every proxied path and leaves the API's own headers alone", () => {
    for (const r of external) {
      const h = headersFor(r.source);
      expect(h["x-vercel-enable-rewrite-caching"]).toBe("0");
      expect(h["cdn-cache-control"]).toBe("no-store");
      expect(h["vercel-cdn-cache-control"]).toBe("no-store");
      // The API sets no-store, and "no-cache, no-transform" on the SSE stream.
      expect(h).not.toHaveProperty("cache-control");
    }
  });

  it("gives the web app Caddy's security headers, and does not put its CSP on backend pages", () => {
    const web = cfg.headers.at(-1);
    const h = headersFor(web.source);
    for (const name of ["Cache-Control", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Permissions-Policy", "Content-Security-Policy"]) {
      const block = caddy.slice(caddy.indexOf("# Web app"));
      expect(h[name.toLowerCase()]).toBe(block.match(new RegExp(`^\\s*${name} "([^"]+)"`, "m"))[1]);
    }
    for (const p of ["/", "/demo", "/customer/orders/abc"]) expect(matches(web.source, p)).toBe(true);
    for (const p of ["/docs", "/api", "/api/orders", "/health/ready", "/openapi.json", "/track", "/track/x", "/assets/a.js"]) expect(matches(web.source, p)).toBe(false);
  });

  it("fails the build on source maps and holds no environment or secret", () => {
    expect(cfg.buildCommand).toBe("npm run build && ! find dist -name '*.map' | grep .");
    expect(cfg).not.toHaveProperty("env");
    expect(cfg).not.toHaveProperty("build");
    expect(raw).not.toMatch(/whsec_|secret|token/i);
  });
});
