// Production packaging behind the real deploy/Caddyfile (ADR D42):
// backend routes are never answered by the SPA fallback, client routes are,
// SSE streams through unbuffered, demo payments are off, and the web app
// runs under its CSP without a single violation.
import { test, expect, request as pwRequest } from "@playwright/test";
import { readdirSync } from "node:fs";
import { BACKEND, adminToken, call, createCohort } from "../e2e/helpers.js";

const NEAR = { lat: 12.9716, lng: 77.5946 };
const isJSON = (r) => (r.headers()["content-type"] || "").startsWith("application/json");
const isHTML = (r) => (r.headers()["content-type"] || "").startsWith("text/html");

let demo;
let admin;
test.beforeAll(async () => {
  const api = await pwRequest.newContext({ baseURL: BACKEND });
  demo = await createCohort(api, { riders: 1, restaurants: 1, customers: 1, near: NEAR, city: "Deploy check" });
  admin = { role: "admin", id: "operator", token: await adminToken(api), label: "Operator" };
  await api.dispose();
});
const who = (role) => (role === "admin" ? admin : demo.identities.find((i) => i.role === role));

test("backend paths reach the API, never the SPA fallback", async ({ request }) => {
  const checks = [
    ["GET", "/health/ready", 200, isJSON],
    ["GET", "/health/live", 200, null],
    ["GET", "/openapi.json", 200, isJSON],
    ["GET", "/api/orders", 401, isJSON],
    ["GET", "/api", 404, null],
    ["GET", "/api/does-not-exist", 404, isJSON],
    ["GET", `/api/orders/${crypto.randomUUID()}/track`, 401, isJSON],
    ["POST", "/api/payments/webhook", 401, isJSON],
    // F3 demo payment route (registered on tomato-fe: DEMO_PAYMENTS + EVAL_MODE): reaches the API, which demands a token.
    ["POST", `/api/demo/orders/${crypto.randomUUID()}/pay`, 401, isJSON],
    ["POST", "/api/eval/actors", 400, isJSON],
    ["POST", "/api/auth/login", 400, isJSON],
  ];
  for (const [method, path, status, kind] of checks) {
    const r = await request.fetch(path, { method, headers: { "Content-Type": "application/json" }, data: method === "POST" ? "{}" : undefined });
    expect(r.status(), `${method} ${path}`).toBe(status);
    if (kind) expect(kind(r), `${method} ${path} content-type ${r.headers()["content-type"]}`).toBeTruthy();
    const body = await r.text();
    expect(body, `${method} ${path} must not be index.html`).not.toContain("/theme-init.js");
    expect(r.headers()["content-security-policy"] || "", `${method} ${path} must not carry the SPA CSP`).not.toContain("worker-src");
  }
  // The backend keeps its own pages and their own CSP.
  const docs = await request.get("/docs");
  expect(docs.status()).toBe(200);
  expect(await docs.text()).toContain("/openapi.json");
  expect(docs.headers()["content-security-policy"]).not.toContain("worker-src");
  const tracker = await request.get("/track");
  expect(tracker.status()).toBe(200);
  expect(await tracker.text()).not.toContain("/theme-init.js");
});

test("client routes fall back to index.html; assets are cached and real", async ({ request }) => {
  for (const path of ["/", "/login", "/kitchen", "/rider", "/ops/surge", `/customer/orders/${crypto.randomUUID()}`, "/showcase", "/showcase/journey", "/showcase/scenarios", "/showcase/engineering", "/showcase/research", "/no/such/page"]) {
    const r = await request.get(path);
    expect(r.status(), path).toBe(200);
    expect(isHTML(r), path).toBeTruthy();
    expect(await r.text(), path).toContain('<script src="/theme-init.js"></script>');
    const csp = r.headers()["content-security-policy"];
    expect(csp, path).toContain("script-src 'self';");
    expect(csp, path).not.toMatch(/unsafe-inline|unsafe-eval/);
    expect(r.headers()["cache-control"], path).toBe("no-cache");
  }
  const theme = await request.get("/theme-init.js");
  expect(theme.status()).toBe(200);
  expect(theme.headers()["content-type"]).toMatch(/javascript/);
  const asset = readdirSync("dist/assets").find((f) => /^index-.*\.js$/.test(f));
  const a = await request.get(`/assets/${asset}`);
  expect(a.status()).toBe(200);
  expect(a.headers()["cache-control"]).toContain("immutable");
  const missing = await request.get("/assets/does-not-exist-123.js");
  expect(missing.status()).toBe(404);
  expect(await missing.text()).not.toContain("/theme-init.js");
});

test("no source maps are published", async ({ request }) => {
  const files = readdirSync("dist/assets");
  expect(files.filter((f) => f.endsWith(".map"))).toEqual([]);
  for (const f of files.filter((f) => /\.(js|mjs|css)$/.test(f))) {
    const r = await request.get(`/assets/${f}`);
    expect(r.status(), f).toBe(200);
    const body = await r.text();
    const refs = [...body.matchAll(/sourceMappingURL=([^\s"'*]+)/g)].map((m) => m[1]);
    // Our bundles carry no reference. The MapLibre worker (.mjs) is copied
    // from node_modules unchanged and keeps upstream's reference to its own
    // map, which is not shipped; every referenced map must be a 404.
    if (!f.startsWith("maplibre-gl-worker")) expect(refs, f).toEqual([]);
    for (const m of new Set([`${f}.map`, ...refs])) {
      const map = await request.get(`/assets/${m}`);
      expect(map.status(), m).toBe(404);
      expect(isHTML(map), m).toBeFalsy();
    }
  }
});

test("demo payments are disabled behind Caddy", async ({ request }) => {
  const r = await request.post("/demo/payments", { data: { order_id: crypto.randomUUID() } });
  expect(r.status()).toBe(404);
  expect((await r.json()).error.code).toBe("DEMO_PAYMENTS_DISABLED");
});

test("SSE tracking streams through Caddy unbuffered", async ({ baseURL, request }) => {
  const customer = who("customer");
  const restaurant = who("restaurant");
  const created = await request.post("/api/orders", {
    headers: { Authorization: `Bearer ${customer.token}`, "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID() },
    data: `{"restaurant_id":"${restaurant.id}","total":100.00,"dropoff":{"lat":12.9816,"lng":77.5946},"items":[{"name":"Deploy check","quantity":1,"price":100.00}]}`,
  });
  expect(created.status(), await created.text()).toBe(201);
  const { id } = await created.json();
  const ctl = new AbortController();
  const started = Date.now();
  const res = await fetch(`${baseURL}/api/orders/${id}/track`, { headers: { Authorization: `Bearer ${customer.token}`, Accept: "text/event-stream" }, signal: ctl.signal });
  expect(res.status).toBe(200);
  expect(res.headers.get("content-type")).toMatch(/^text\/event-stream/);
  const reader = res.body.getReader();
  const { value } = await reader.read(); // the first event arrives without waiting for the stream to end
  ctl.abort();
  expect(new TextDecoder().decode(value)).toMatch(/data:|event:|id:/);
  expect(Date.now() - started).toBeLessThan(10_000);
  // The API answers the same order through the proxy (no SPA in between).
  const api = await pwRequest.newContext({ baseURL });
  const o = await call(api, "GET", `/api/orders/${id}`, customer.token);
  expect(o.status).toBe(200);
  expect(o.body.id).toBe(id);
  await api.dispose();
});

test("the web app runs under its CSP with no violations", async ({ browser }) => {
  const pages = [
    ["customer", "/customer"],
    ["customer", "/customer/orders"],
    ["restaurant", "/kitchen"],
    ["rider", "/rider"],
    ["admin", "/ops"],
    ["admin", "/ops/surge"],
    ["admin", "/ops/riders"],
    ["admin", "/ops/health"],
    ["customer", "/showcase/engineering"],
    ["customer", "/showcase/research"],
    ["customer", "/showcase/journey"],
  ];
  const violations = [];
  for (const [role, path] of pages) {
    const id = who(role);
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    const claims = JSON.parse(Buffer.from(id.token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/"), "base64").toString("utf8"));
    const session = { token: id.token, actorId: claims.sub, role: id.role, expiresAt: new Date(claims.exp * 1000).toISOString(), source: role === "admin" ? "login" : "demo", label: id.label };
    await page.addInitScript((v) => {
      if (!sessionStorage.getItem("tl-session")) sessionStorage.setItem("tl-session", v);
      document.addEventListener("securitypolicyviolation", (e) => {
        (window.__csp ||= []).push(`${e.violatedDirective} ${e.blockedURI}`);
      });
    }, JSON.stringify({ state: { session, demo }, version: 0 }));
    page.on("console", (m) => {
      if (/Content Security Policy|Refused to/i.test(m.text())) violations.push(`${path}: ${m.text()}`);
    });
    await page.goto(path);
    await page.waitForLoadState("networkidle").catch(() => {});
    await page.waitForTimeout(1500); // maps load style, tiles and the worker
    await expect(page.locator("main, [role=main], #root > *").first()).toBeVisible();
    // The role page itself rendered (no redirect to sign-in).
    expect(new URL(page.url()).pathname).toBe(path);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    if (path === "/ops" || path === "/ops/surge") await expect(page.locator(".maplibregl-canvas, [data-testid=surge-disabled]").first()).toBeVisible();
    const seen = await page.evaluate(() => window.__csp || []);
    violations.push(...seen.map((v) => `${path}: ${v}`));
    await ctx.close();
  }
  // Theme script applied before first paint under the CSP.
  const ctx = await browser.newContext({ colorScheme: "dark" });
  const page = await ctx.newPage();
  await page.goto("/");
  expect(await page.evaluate(() => document.documentElement.classList.contains("dark"))).toBe(true);
  await ctx.close();
  expect(violations, violations.join("\n")).toEqual([]);
});
