# Instructions

- Following Playwright test failed.
- Explain why, be concise, respect Playwright best practices.
- Provide a snippet of code with the fix, if possible.

# Test info

- Name: f2-journey.spec.js >> two orders batched onto one capacity-2 rider with the server's route plan
- Location: tests\e2e\f2-journey.spec.js:106:1

# Error details

```
Error: apiRequestContext.fetch: read ECONNRESET
Call log:
  - → POST http://127.0.0.1:18190/api/auth/login
    - user-agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/161.0.8219.4 Safari/537.36
    - accept: */*
    - accept-encoding: gzip,deflate,br
    - Content-Type: application/json
    - content-length: 60

```

# Test source

```ts
  39  |   const r = await call(api, "POST", `/api/orders/${orderId}/status`, token, { status });
  40  |   expect(r.status, `${status}: ${JSON.stringify(r.body)}`).toBe(200);
  41  |   return r.body;
  42  | }
  43  | 
  44  | export async function ping(api, rider, p) {
  45  |   const r = await call(api, "POST", `/api/riders/${rider.id}/location`, rider.token, { lat: p.lat, lng: p.lng });
  46  |   expect(r.status, JSON.stringify(r.body)).toBe(200);
  47  | }
  48  | 
  49  | // acceptOfferFor polls every rider's offers until one is offered this order,
  50  | // then accepts it. Returns that rider. Bounded: fails after ~60 s.
  51  | export async function acceptOfferFor(api, riders, orderId, near) {
  52  |   const deadline = Date.now() + 60_000;
  53  |   while (Date.now() < deadline) {
  54  |     for (const r of riders) {
  55  |       await ping(api, r, near); // keep presence fresh (pings are cheap, Redis-only)
  56  |       const o = await call(api, "GET", `/api/riders/${r.id}/offers`, r.token);
  57  |       const offer = o.body?.offers?.find((x) => x.order_id === orderId);
  58  |       if (offer) {
  59  |         const a = await call(api, "POST", `/api/riders/${r.id}/offers/${offer.offer_id}/accept`, r.token);
  60  |         if (a.status === 200) return r;
  61  |       }
  62  |     }
  63  |     await new Promise((res) => setTimeout(res, 1000));
  64  |   }
  65  |   throw new Error("no rider was offered the order within 60 s");
  66  | }
  67  | 
  68  | export function towards(a, b, f) {
  69  |   return { lat: a.lat + (b.lat - a.lat) * f, lng: a.lng + (b.lng - a.lng) * f };
  70  | }
  71  | 
  72  | export async function createDemoCity(page) {
  73  |   await page.goto("/demo");
  74  |   await page.getByRole("button", { name: /Create (a new )?demo city/ }).click();
  75  |   await expect(page.getByRole("heading", { name: "Your demo accounts" })).toBeVisible();
  76  | }
  77  | 
  78  | export async function orderFromUI(page, { dishes = ["Margherita"], restaurant = "Forno Verde" } = {}) {
  79  |   await page.getByRole("link", { name: new RegExp(restaurant) }).first().click();
  80  |   for (const d of dishes) await page.getByRole("button", { name: `Add ${d} to basket` }).click();
  81  |   await page.goto("/customer/checkout");
  82  |   await page.getByRole("button", { name: "Place order" }).click();
  83  |   await page.waitForURL(/\/customer\/orders\/[0-9a-f-]{36}$/);
  84  |   return page.url().split("/").pop();
  85  | }
  86  | 
  87  | // ---- F2: open a role workspace in its own browser context -------------------
  88  | 
  89  | function expiryOf(token) {
  90  |   const part = token.split(".")[1];
  91  |   const claims = JSON.parse(Buffer.from(part.replace(/-/g, "+").replace(/_/g, "/"), "base64").toString("utf8"));
  92  |   return new Date(claims.exp * 1000).toISOString();
  93  | }
  94  | 
  95  | // openAs opens `path` in a fresh context signed in as `identity` (a real
  96  | // backend-issued demo token), exactly as the app's own identity switch does:
  97  | // the session lives in that tab's sessionStorage, never in a URL.
  98  | export async function openAs(browser, demo, identity, path, { viewport } = {}) {
  99  |   const ctx = await browser.newContext(viewport ? { viewport } : {});
  100 |   const page = await ctx.newPage();
  101 |   const session = { token: identity.token, actorId: identity.id, role: identity.role, expiresAt: expiryOf(identity.token), source: "demo", label: identity.label };
  102 |   const value = JSON.stringify({ state: { session, demo }, version: 0 });
  103 |   await page.addInitScript((v) => {
  104 |     if (!sessionStorage.getItem("tl-session")) sessionStorage.setItem("tl-session", v);
  105 |   }, value);
  106 |   await page.goto(path);
  107 |   return page;
  108 | }
  109 | 
  110 | // createCohort calls the evaluator hook directly (EVAL_MODE stack) and
  111 | // returns a demo object shaped like the app's own (buildDemo).
  112 | export async function createCohort(api, { riders = 4, restaurants = 5, customers = 2, capacity = 2, near, city = "E2E grid" }) {
  113 |   const res = await api.fetch("/api/eval/actors", { method: "POST", headers: { "Content-Type": "application/json" }, data: JSON.stringify({ riders, restaurants, customers, rider_capacity: capacity, near }) });
  114 |   expect(res.status(), await res.text()).toBe(201);
  115 |   const b = await res.json();
  116 |   const identities = [];
  117 |   b.customers.forEach((c, i) => identities.push({ role: "customer", id: c.id, token: c.token, label: `Demo customer ${i + 1}` }));
  118 |   b.restaurants.forEach((r, i) => identities.push({ role: "restaurant", id: r.id, token: r.token, label: `Demo kitchen ${i + 1}` }));
  119 |   b.riders.forEach((r, i) => identities.push({ role: "rider", id: r.id, token: r.token, label: `Demo rider ${i + 1}`, capacity: r.capacity }));
  120 |   return { createdAt: new Date().toISOString(), near, city, identities };
  121 | }
  122 | 
  123 | // riderWithOffer polls (read-only) until some rider holds a pending offer
  124 | // for the order. Bounded: ~60 s.
  125 | export async function riderWithOffer(api, riders, orderId) {
  126 |   const deadline = Date.now() + 60_000;
  127 |   while (Date.now() < deadline) {
  128 |     for (const r of riders) {
  129 |       const o = await call(api, "GET", `/api/riders/${r.id}/offers`, r.token);
  130 |       if (o.body?.offers?.some((x) => x.order_id === orderId)) return r;
  131 |     }
  132 |     await new Promise((res) => setTimeout(res, 700));
  133 |   }
  134 |   throw new Error("no rider was offered the order within 60 s");
  135 | }
  136 | 
  137 | export async function adminToken(api) {
  138 |   const env = stackEnv();
> 139 |   const r = await api.fetch("/api/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, data: JSON.stringify({ username: env.ADMIN_USERNAME, password: env.ADMIN_PASSWORD }) });
      |                       ^ Error: apiRequestContext.fetch: read ECONNRESET
  140 |   expect(r.status()).toBe(200);
  141 |   return (await r.json()).token;
  142 | }
  143 | 
  144 | // features reads the server's start-up flags (admin overview), so specs can
  145 | // assert the flags-on and flags-off behaviour separately.
  146 | export async function features(api) {
  147 |   const t = await adminToken(api);
  148 |   return (await call(api, "GET", "/api/admin/overview", t)).body.features;
  149 | }
  150 | 
```