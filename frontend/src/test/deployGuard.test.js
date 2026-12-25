// Regression guard for the deployment packaging (ADR D42): the page has no
// inline script (so the CSP needs no 'unsafe-inline' or hash), and the Caddy
// config routes every backend path before the SPA fallback.
import { describe, it, expect } from "vitest";
import { readFileSync } from "node:fs";
import { createHash } from "node:crypto";

const html = readFileSync("index.html", "utf8");
const caddy = readFileSync("../deploy/Caddyfile", "utf8");

describe("deployment packaging", () => {
  it("index.html has no inline script", () => {
    const scripts = [...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/g)];
    expect(scripts.length).toBeGreaterThan(0);
    for (const [, attrs, body] of scripts) {
      expect(attrs).toMatch(/\bsrc="\//);
      expect(body.trim()).toBe("");
    }
    expect(html).not.toMatch(/\son[a-z]+="/i); // no inline event handlers
  });

  it("the SPA CSP allows no inline or eval script", () => {
    const csp = caddy.match(/Content-Security-Policy "([^"]+)"/)[1];
    const script = csp.split(";").map((d) => d.trim()).find((d) => d.startsWith("script-src"));
    expect(script).toBe("script-src 'self'");
    expect(csp).not.toMatch(/unsafe-inline|unsafe-eval|\*/);
    expect(csp).toMatch(/frame-ancestors 'none'/);
    expect(csp).toMatch(/object-src 'none'/);
  });

  it("allows only the exact inline styles the app injects, by hash", () => {
    const csp = caddy.match(/Content-Security-Policy "([^"]+)"/)[1];
    const style = csp.split(";").map((d) => d.trim()).find((d) => d.startsWith("style-src"));
    const sha = (s) => `'sha256-${createHash("sha256").update(s, "utf8").digest("base64")}'`;
    // sonner appends an empty <style>, then its CSS (node_modules/sonner).
    const src = readFileSync("node_modules/sonner/dist/index.mjs", "utf8");
    const css = JSON.parse(src.match(/__insertCSS\(("(?:[^"\\]|\\.)*")\)/)[1]);
    expect(style).toBe(`style-src 'self' ${sha("")} ${sha(css)}`);
  });

  it("publishes no source maps: the build emits none and Caddy refuses *.map", () => {
    const vite = readFileSync("vite.config.js", "utf8");
    expect(vite).toMatch(/build:\s*\{\s*sourcemap:\s*false\b/);
    expect(vite).not.toMatch(/sourcemap:\s*(true|["']hidden["']|["']inline["'])/);
    const assets = caddy.match(/handle \/assets\/\* \{([\s\S]*?)\n\t\}/)[1];
    expect(assets).toMatch(/@sourcemap path \*\.map/);
    expect(assets).toMatch(/respond @sourcemap 404/);
    expect(assets.indexOf("respond @sourcemap")).toBeLessThan(assets.indexOf("file_server"));
  });

  it("proxies every backend path before the SPA fallback", () => {
    const backend = caddy.match(/@backend path ([^\n]+)/)[1].split(/\s+/);
    for (const p of ["/api", "/api/*", "/health/*", "/docs", "/openapi.json", "/track", "/track/*"]) {
      expect(backend).toContain(p);
    }
    const proxy = caddy.indexOf("handle @backend");
    const fallback = caddy.indexOf("try_files {path} /index.html");
    expect(proxy).toBeGreaterThan(-1);
    expect(fallback).toBeGreaterThan(proxy);
    // The SSE stream must not be buffered by the proxy.
    expect(caddy.slice(proxy, caddy.indexOf("}", caddy.indexOf("flush_interval")))).toMatch(/flush_interval -1/);
    // Missing hashed assets are real 404s, not index.html.
    const assets = caddy.slice(caddy.indexOf("handle /assets/*"), caddy.indexOf("# Web app"));
    expect(assets).not.toMatch(/try_files/);
  });
});
