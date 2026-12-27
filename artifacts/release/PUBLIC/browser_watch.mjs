// Watches the single_order_e2e.py order in real browsers on the deployed web app (desktop and phone).
// usage (from frontend/): STATE=<private state file> node ../artifacts/release/PUBLIC/browser_watch.mjs <base> <evidence dir>
import { createRequire } from "node:module"; import { existsSync, readFileSync, writeFileSync } from "node:fs";
const { chromium, devices } = createRequire(process.cwd() + "/")("@playwright/test");
const [base, out] = process.argv.slice(2), T0 = Date.now(), el = () => +((Date.now() - T0) / 1000).toFixed(1), sleep = (ms) => new Promise((r) => setTimeout(r, ms));
while (!existsSync(process.env.STATE) && el() < 60) await sleep(200);
await sleep(300); const st = JSON.parse(readFileSync(process.env.STATE, "utf8"));
const exp = (t) => new Date(JSON.parse(Buffer.from(t.split(".")[1], "base64url")).exp * 1000).toISOString();
const sess = (a, role) => JSON.stringify({ state: { session: { token: a.token, actorId: a.id, role, expiresAt: exp(a.token), source: "demo", label: "Smoke " + role }, demo: null }, version: 0 });
const b = await chromium.launch(), checks = [], timeline = [], errors = [], trackRequests = [];
const check = (n, ok, got) => { checks.push({ t: el(), check: n, pass: !!ok, got }); console.log(ok ? "PASS" : "FAIL", el(), n, ok ? "" : JSON.stringify(got)); };
async function open(actor, role, path, opts = {}, note) {
  const c = await b.newContext(opts); await c.addInitScript((v) => { if (!sessionStorage.getItem("tl-session")) sessionStorage.setItem("tl-session", v); }, sess(actor, role));
  const p = await c.newPage(); p.on("pageerror", (e) => errors.push(`${note}: ${e}`)); p.on("console", (m) => { if (m.type() === "error") errors.push(`${note} console: ${m.text().slice(0, 200)}`); });
  p.on("request", (r) => { if (r.url().endsWith("/track")) trackRequests.push({ page: note, t: el(), last_event_id: r.headers()["last-event-id"] ?? null }); });
  await p.goto(base + path); return p;
}
const cust = st.actors.customers[0], path = `/customer/orders/${st.order_id}`;
const desk = await open(cust, "customer", path, { viewport: { width: 1440, height: 900 } }, "desktop");
const phone = await open(cust, "customer", path, devices["Pixel 7"], "phone");
const read = (p) => p.evaluate(() => { const q = (id, a) => document.querySelector(`[data-testid="${id}"]`)?.getAttribute(a) ?? null; return { conn: q("conn", "data-phase"), status: q("order-status", "data-status"), pay: q("payment-status", "data-status"), eta: q("eta", "data-kind"), rider: /updated/.test(document.querySelector('[data-testid="rider-pos"]')?.textContent || "") }; });
const overflow = (p) => p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
let last = {}, shot = false, refreshed = false;
while (el() < 230) {
  for (const [n, p] of [["desktop", desk], ["phone", phone]]) { const v = await read(p), k = JSON.stringify(v); if (last[n] !== k) { last[n] = k; timeline.push({ t: el(), page: n, ...v }); } }
  const d = JSON.parse(last.desktop), m = JSON.parse(last.phone);
  if (!shot && d.status === "PICKED_UP" && d.rider && d.eta === "estimated" | d.eta === "rough") { shot = true; await sleep(2500); await desk.screenshot({ path: `${out}/desktop-live.png` }); await phone.screenshot({ path: `${out}/phone-live.png` }); check("phone: no horizontal overflow while live", (await overflow(phone)) <= 1, await overflow(phone)); }
  if (shot && !refreshed) { refreshed = true; const r = await phone.reload(); check("direct refresh of the order URL is 200 and stays signed in", r.status() === 200 && (await phone.getByTestId("order-status").getAttribute("data-status", { timeout: 15000 })) === "PICKED_UP", r.status()); }
  if (d.status === "DELIVERED" && m.status === "DELIVERED") break;
  await sleep(500);
}
check("desktop page followed the order to DELIVERED without a refresh", JSON.parse(last.desktop).status === "DELIVERED", last.desktop);
check("phone page shows DELIVERED", JSON.parse(last.phone).status === "DELIVERED", last.phone);
check("page showed live rider position and ETA", timeline.some((x) => x.rider && ["estimated", "rough"].includes(x.eta)), null);
const other = await open(st.actors.customers[1], "customer", path, {}, "other-customer"); check("another customer is refused the order in the UI", await other.getByTestId("order-missing").isVisible().catch(() => 0) || await other.getByTestId("order-missing").waitFor({ timeout: 15000 }).then(() => true, () => false), null);
const k = await open(st.actors.restaurants[0], "restaurant", "/kitchen", devices["Pixel 7"], "kitchen"); await k.getByRole("heading", { level: 1 }).waitFor(); check("restaurant opens /kitchen; phone layout fits", (await overflow(k)) <= 1 && k.url().endsWith("/kitchen"), k.url());
const r = await open(st.actors.riders[0], "rider", "/rider", devices["Pixel 7"], "rider"); await r.getByRole("heading", { level: 1 }).waitFor(); check("rider opens /rider; phone layout fits", (await overflow(r)) <= 1 && r.url().endsWith("/rider"), r.url());
const x = await open(cust, "customer", "/ops", {}, "customer-at-ops"); await sleep(2000); check("customer cannot reach the operations screen", !(await x.getByRole("heading", { name: "Control tower" }).count()), x.url());
const a = await (await b.newContext()).newPage(); await a.goto(base + path); await a.waitForURL(/\/login/, { timeout: 10000 }).catch(() => {}); check("signed-out visitor is sent to /login", /\/login/.test(a.url()), a.url());
await b.close(); writeFileSync(`${out}/04-browser.json`, JSON.stringify({ base, order_id: st.order_id, checks, timeline, track_requests: trackRequests, page_errors: errors }, null, 1) + "\n");
console.log("track requests:", JSON.stringify(trackRequests)); console.log("errors:", errors.slice(0, 8)); process.exit(checks.every((c) => c.pass) ? 0 : 1);
