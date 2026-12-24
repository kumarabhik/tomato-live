// E2E helpers. Restaurant and rider steps go straight to the real backend API
// (their UIs are F2), using the real tokens the demo cohort was issued.
import { expect, request as pwRequest } from "@playwright/test";
import { readFileSync, existsSync } from "node:fs";

export function stackEnv() {
  const p = ".e2e/stack.env";
  if (!existsSync(p)) throw new Error("E2E backend not running: run tests/e2e/stack.sh up");
  return Object.fromEntries(
    readFileSync(p, "utf8").split(/\r?\n/).filter((l) => l.includes("=")).map((l) => [l.slice(0, l.indexOf("=")), l.slice(l.indexOf("=") + 1)]),
  );
}

export const BACKEND = `http://127.0.0.1:${stackEnv().API_PORT}`;

export async function backend() {
  return pwRequest.newContext({ baseURL: BACKEND });
}

// demoFromPage reads the demo cohort (real ids + tokens) from the tab's session.
export async function demoFromPage(page) {
  const raw = await page.evaluate(() => sessionStorage.getItem("tl-session"));
  return JSON.parse(raw).state.demo;
}

export const ids = (demo, role) => demo.identities.filter((i) => i.role === role);

export async function call(api, method, path, token, data) {
  const res = await api.fetch(path, {
    method,
    headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
    data: data === undefined ? undefined : JSON.stringify(data),
  });
  const text = await res.text();
  return { status: res.status(), body: text ? JSON.parse(text) : null };
}

export async function setStatus(api, token, orderId, status) {
  const r = await call(api, "POST", `/api/orders/${orderId}/status`, token, { status });
  expect(r.status, `${status}: ${JSON.stringify(r.body)}`).toBe(200);
  return r.body;
}

export async function ping(api, rider, p) {
  const r = await call(api, "POST", `/api/riders/${rider.id}/location`, rider.token, { lat: p.lat, lng: p.lng });
  expect(r.status, JSON.stringify(r.body)).toBe(200);
}

// acceptOfferFor polls every rider's offers until one is offered this order,
// then accepts it. Returns that rider. Bounded: fails after ~60 s.
export async function acceptOfferFor(api, riders, orderId, near) {
  const deadline = Date.now() + 60_000;
  while (Date.now() < deadline) {
    for (const r of riders) {
      await ping(api, r, near); // keep presence fresh (pings are cheap, Redis-only)
      const o = await call(api, "GET", `/api/riders/${r.id}/offers`, r.token);
      const offer = o.body?.offers?.find((x) => x.order_id === orderId);
      if (offer) {
        const a = await call(api, "POST", `/api/riders/${r.id}/offers/${offer.offer_id}/accept`, r.token);
        if (a.status === 200) return r;
      }
    }
    await new Promise((res) => setTimeout(res, 1000));
  }
  throw new Error("no rider was offered the order within 60 s");
}

export function towards(a, b, f) {
  return { lat: a.lat + (b.lat - a.lat) * f, lng: a.lng + (b.lng - a.lng) * f };
}

export async function createDemoCity(page) {
  await page.goto("/demo");
  await page.getByRole("button", { name: /Create (a new )?demo city/ }).click();
  await expect(page.getByRole("heading", { name: "Your demo accounts" })).toBeVisible();
}

export async function orderFromUI(page, { dishes = ["Margherita"], restaurant = "Forno Verde" } = {}) {
  await page.getByRole("link", { name: new RegExp(restaurant) }).first().click();
  for (const d of dishes) await page.getByRole("button", { name: `Add ${d} to basket` }).click();
  await page.goto("/customer/checkout");
  await page.getByRole("button", { name: "Place order" }).click();
  await page.waitForURL(/\/customer\/orders\/[0-9a-f-]{36}$/);
  return page.url().split("/").pop();
}

// ---- F2: open a role workspace in its own browser context -------------------

function expiryOf(token) {
  const part = token.split(".")[1];
  const claims = JSON.parse(Buffer.from(part.replace(/-/g, "+").replace(/_/g, "/"), "base64").toString("utf8"));
  return new Date(claims.exp * 1000).toISOString();
}

// openAs opens `path` in a fresh context signed in as `identity` (a real
// backend-issued demo token), exactly as the app's own identity switch does:
// the session lives in that tab's sessionStorage, never in a URL.
export async function openAs(browser, demo, identity, path, { viewport } = {}) {
  const ctx = await browser.newContext(viewport ? { viewport } : {});
  const page = await ctx.newPage();
  const session = { token: identity.token, actorId: identity.id, role: identity.role, expiresAt: expiryOf(identity.token), source: "demo", label: identity.label };
  const value = JSON.stringify({ state: { session, demo }, version: 0 });
  await page.addInitScript((v) => {
    if (!sessionStorage.getItem("tl-session")) sessionStorage.setItem("tl-session", v);
  }, value);
  await page.goto(path);
  return page;
}

// createCohort calls the evaluator hook directly (EVAL_MODE stack) and
// returns a demo object shaped like the app's own (buildDemo).
export async function createCohort(api, { riders = 4, restaurants = 5, customers = 2, capacity = 2, near, city = "E2E grid" }) {
  const res = await api.fetch("/api/eval/actors", { method: "POST", headers: { "Content-Type": "application/json" }, data: JSON.stringify({ riders, restaurants, customers, rider_capacity: capacity, near }) });
  expect(res.status(), await res.text()).toBe(201);
  const b = await res.json();
  const identities = [];
  b.customers.forEach((c, i) => identities.push({ role: "customer", id: c.id, token: c.token, label: `Demo customer ${i + 1}` }));
  b.restaurants.forEach((r, i) => identities.push({ role: "restaurant", id: r.id, token: r.token, label: `Demo kitchen ${i + 1}` }));
  b.riders.forEach((r, i) => identities.push({ role: "rider", id: r.id, token: r.token, label: `Demo rider ${i + 1}`, capacity: r.capacity }));
  return { createdAt: new Date().toISOString(), near, city, identities };
}

// riderWithOffer polls (read-only) until some rider holds a pending offer
// for the order. Bounded: ~60 s.
export async function riderWithOffer(api, riders, orderId) {
  const deadline = Date.now() + 60_000;
  while (Date.now() < deadline) {
    for (const r of riders) {
      const o = await call(api, "GET", `/api/riders/${r.id}/offers`, r.token);
      if (o.body?.offers?.some((x) => x.order_id === orderId)) return r;
    }
    await new Promise((res) => setTimeout(res, 700));
  }
  throw new Error("no rider was offered the order within 60 s");
}

export async function adminToken(api) {
  const env = stackEnv();
  const r = await api.fetch("/api/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, data: JSON.stringify({ username: env.ADMIN_USERNAME, password: env.ADMIN_PASSWORD }) });
  expect(r.status()).toBe(200);
  return (await r.json()).token;
}

// features reads the server's start-up flags (admin overview), so specs can
// assert the flags-on and flags-off behaviour separately.
export async function features(api) {
  const t = await adminToken(api);
  return (await call(api, "GET", "/api/admin/overview", t)).body.features;
}
