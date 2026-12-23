// Full customer journey against the real backend (flags off, EVAL_MODE):
// demo city → browse → basket → checkout (idempotent retry) → demo payment →
// kitchen accepts/readies → rider accepts and moves → live map/ETA →
// network drop + reconnect → pickup → delivery → terminal; then ownership
// (a second customer cannot see or track the order) and cancel → refund.
import { test, expect } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { backend, demoFromPage, ids, setStatus, ping, acceptOfferFor, towards, createDemoCity, orderFromUI, call } from "./helpers.js";

test("customer journey from basket to delivered, with live tracking", async ({ page, context }) => {
  const api = await backend();
  await createDemoCity(page);
  await page.getByRole("button", { name: "Continue as Demo customer 1" }).click();
  await expect(page.getByRole("heading", { name: /hungry/ })).toBeVisible();
  const demo = await demoFromPage(page);
  const kitchen = ids(demo, "restaurant")[0];
  const riders = ids(demo, "rider");

  // Browse with search + filter.
  await page.getByRole("searchbox", { name: /Search/ }).fill("margherita");
  await expect(page.getByRole("link", { name: /Forno Verde/ })).toBeVisible();
  await expect(page.getByRole("link", { name: /Noodle Lantern/ })).toHaveCount(0);
  await page.getByRole("searchbox", { name: /Search/ }).fill("");

  // Basket.
  await page.getByRole("link", { name: /Forno Verde/ }).click();
  await page.getByRole("button", { name: "Add Margherita to basket" }).click();
  await page.getByRole("button", { name: "Add Margherita to basket" }).click();
  await page.getByRole("button", { name: "Add Garlic knots (6) to basket" }).click();
  await page.goto("/customer/checkout");
  await expect(page.getByTestId("checkout-total")).toContainText("847.00"); // 2×349 + 149

  // Checkout: the first response is lost on the way back to the browser
  // (the backend DID create the order). The retry must reuse the key and
  // get the same order back, not a second one.
  let firstOrderId = null;
  let keys = [];
  await page.route("**/api/orders", async (route) => {
    keys.push(route.request().headers()["idempotency-key"]);
    if (firstOrderId === null) {
      const res = await route.fetch();
      firstOrderId = (await res.json()).id;
      await route.abort("connectionreset");
      return;
    }
    await route.continue();
  });
  await page.getByRole("button", { name: "Place order" }).click();
  await expect(page.getByRole("alert")).toContainText(/could not be reached/);
  await page.getByRole("button", { name: "Try again" }).click();
  await page.waitForURL(/\/customer\/orders\/[0-9a-f-]{36}$/);
  await page.unroute("**/api/orders");
  const orderId = page.url().split("/").pop();
  expect(orderId).toBe(firstOrderId);
  expect(keys).toHaveLength(2);
  expect(keys[0]).toBe(keys[1]);
  await expect(page.getByText(/No duplicate was created/)).toBeVisible();

  // Payment: PENDING until the backend confirms.
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PENDING");
  await expect(page.getByTestId("order-total")).toContainText("847.00");
  await page.getByRole("button", { name: "Pay now" }).click();
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID");

  // The live stream is connected.
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "live");

  // Kitchen accepts, riders report in, kitchen marks ready.
  await setStatus(api, kitchen.token, orderId, "ACCEPTED");
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "ACCEPTED");
  const order = (await call(api, "GET", `/api/orders/${orderId}`, ids(demo, "customer")[0].token)).body;
  for (const r of riders) await ping(api, r, towards(order.pickup, order.dropoff, -0.2));
  await setStatus(api, kitchen.token, orderId, "READY");
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "READY");

  // A rider accepts and heads to the kitchen.
  const rider = await acceptOfferFor(api, riders, orderId, towards(order.pickup, order.dropoff, -0.2));
  await expect(page.getByText("A rider has been assigned.")).toBeVisible();
  await ping(api, rider, towards(order.pickup, order.dropoff, -0.1));
  await expect(page.getByTestId("rider-pos")).toContainText(/Rider position updated/);
  await expect(page.getByTestId("eta")).toHaveAttribute("data-kind", /estimated|rough|stale/);

  // Every tracking request: token only in the header, never in the URL.
  const trackReqs = [];
  page.on("request", (r) => {
    if (r.url().endsWith(`/api/orders/${orderId}/track`)) trackReqs.push(r.headers());
  });

  // Browser goes offline: the client drops the stream and says so; back
  // online it resumes from its last version.
  await context.setOffline(true);
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "offline");
  await context.setOffline(false);
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "live", { timeout: 30_000 });
  expect(trackReqs.at(-1)["last-event-id"]).toMatch(/^\d+$/);
  expect(trackReqs.at(-1).authorization).toMatch(/^Bearer /);

  // Real server drop: restart the isolated API container. The client backs
  // off, reconnects when the server is back, and the order state survives.
  const before = trackReqs.length;
  execFileSync("docker", ["restart", "tomato-fe-api-1"], { stdio: "ignore" });
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "live", { timeout: 90_000 });
  expect(trackReqs.length).toBeGreaterThan(before);
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "READY");

  // Pickup and delivery by the assigned rider.
  await ping(api, rider, order.pickup);
  await setStatus(api, rider.token, orderId, "PICKED_UP");
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "PICKED_UP");
  await ping(api, rider, towards(order.pickup, order.dropoff, 0.5));
  await expect(page.getByTestId("rider-pos")).toContainText(/Rider position updated/);
  await ping(api, rider, order.dropoff);
  await setStatus(api, rider.token, orderId, "DELIVERED");
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "DELIVERED");
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "finished");
  await expect(page.getByTestId("eta")).toHaveAttribute("data-kind", "final");

  // History lists it as past.
  await page.goto("/customer/orders");
  await expect(page.getByRole("link", { name: new RegExp(orderId.slice(0, 8)) })).toContainText("Delivered");

  // Ownership: switch to the second demo customer; the order is not visible
  // and the tracking endpoint refuses them (404, no existence leak).
  await page.getByRole("button", { name: /Customer/ }).click();
  await page.getByRole("button", { name: "Demo customer 2" }).click();
  await page.goto(`/customer/orders/${orderId}`);
  await expect(page.getByTestId("order-missing")).toBeVisible();
  const other = ids(demo, "customer")[1];
  const track = await api.fetch(`/api/orders/${orderId}/track`, { headers: { Authorization: `Bearer ${other.token}` } });
  expect(track.status()).toBe(404);
  // A token in the query string is never accepted.
  const qs = await api.fetch(`/api/orders/${orderId}/track?access_token=${encodeURIComponent(ids(demo, "customer")[0].token)}`);
  expect([400, 401]).toContain(qs.status());
  await api.dispose();
});

test("paid order cancelled by the customer is refunded by the backend", async ({ page }) => {
  await createDemoCity(page);
  await page.getByRole("button", { name: "Continue as Demo customer 1" }).click();
  const orderId = await orderFromUI(page, { restaurant: "Noodle Lantern", dishes: ["Salted edamame"] });
  await page.getByRole("button", { name: "Pay now" }).click();
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID");
  await page.getByRole("button", { name: "Cancel order" }).click();
  await expect(page.getByRole("dialog")).toContainText(/refunded automatically/);
  await page.getByRole("dialog").getByRole("button", { name: "Cancel order" }).click();
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "CANCELLED");
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", /REFUND_PENDING|REFUNDED/);
  // The worker's durable refund job completes it; the stream already closed
  // on the terminal status, so re-read the order.
  await expect(async () => {
    await page.reload();
    await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "REFUNDED", { timeout: 2000 });
  }).toPass({ timeout: 60_000 });
  expect(orderId).toMatch(/^[0-9a-f-]{36}$/);
});

test("a second payment click is a no-op duplicate, never a second charge", async ({ page }) => {
  const api = await backend();
  await createDemoCity(page);
  await page.getByRole("button", { name: "Continue as Demo customer 1" }).click();
  const orderId = await orderFromUI(page, { restaurant: "Green Ledger", dishes: ["Mint lemonade"] });
  const demo = await demoFromPage(page);
  const token = ids(demo, "customer")[0].token;
  const first = await page.request.post("/demo/payments", { headers: { Authorization: `Bearer ${token}` }, data: { order_id: orderId } });
  const second = await page.request.post("/demo/payments", { headers: { Authorization: `Bearer ${token}` }, data: { order_id: orderId } });
  expect((await first.json()).outcome).toBe("APPLIED");
  const dup = await second.json();
  expect(dup.duplicate).toBe(true);
  const o = await call(api, "GET", `/api/orders/${orderId}`, token);
  expect(o.body.payment_status).toBe("PAID");
  // Another customer cannot trigger payment for this order (backend 404 on read).
  const other = ids(demo, "customer")[1].token;
  const denied = await page.request.post("/demo/payments", { headers: { Authorization: `Bearer ${other}` }, data: { order_id: orderId } });
  expect(denied.status()).toBe(404);
  await api.dispose();
});
