// F2 API access checks against the live stack: role scoping and ownership of
// the new read APIs, redaction, cohort isolation, validation and bounded
// pagination, payment-gated acceptance, offer decline/expiry, unauthorized
// access, sanitized metrics, and (flags-on only) rate-limit feedback.
import { test, expect } from "@playwright/test";
import { backend, call, createCohort, ids, ping, setStatus, adminToken, features, openAs } from "./helpers.js";

const NEAR = { lat: 12.9716, lng: 77.5946 };

async function placePaidOrder(api, browser, demo, customer) {
  const p = await openAs(browser, demo, customer, "/customer");
  await p.getByRole("link", { name: /Forno Verde/ }).first().click();
  await p.getByRole("button", { name: "Add Margherita to basket" }).click();
  await p.goto("/customer/checkout");
  await p.getByRole("button", { name: "Place order" }).click();
  await p.waitForURL(/\/customer\/orders\/[0-9a-f-]{36}$/);
  const id = p.url().split("/").pop();
  return { id, page: p };
}

test("read APIs are scoped, redacted, validated and bounded", async ({ browser }) => {
  test.setTimeout(240_000);
  const api = await backend();
  const admin = await adminToken(api);
  const a = await createCohort(api, { riders: 2, restaurants: 5, customers: 2, near: NEAR });
  const b = await createCohort(api, { riders: 1, restaurants: 5, customers: 1, near: NEAR });
  const [cust1, cust2] = ids(a, "customer");
  const [k1, k2] = ids(a, "restaurant");
  const [r1, r2] = ids(a, "rider");

  const { id: orderId, page } = await placePaidOrder(api, browser, a, cust1);

  // Unpaid: the kitchen cannot accept (payment-gated), and may never pick up.
  const early = await call(api, "POST", `/api/orders/${orderId}/status`, k1.token, { status: "ACCEPTED" });
  expect(early.status).toBe(409);
  expect(early.body.error.code).toBe("PAYMENT_REQUIRED");
  const pick = await call(api, "POST", `/api/orders/${orderId}/status`, k1.token, { status: "PICKED_UP" });
  expect(pick.status).toBe(403);
  await page.getByRole("button", { name: "Pay now" }).click();
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID");

  // Ownership and redaction on GET /api/orders.
  const mine = (await call(api, "GET", "/api/orders", cust1.token)).body.orders;
  expect(mine.map((o) => o.id)).toContain(orderId);
  expect(mine.find((o) => o.id === orderId).dropoff).not.toBeNull();
  expect((await call(api, "GET", "/api/orders", cust2.token)).body.orders.map((o) => o.id)).not.toContain(orderId);
  const kOrders = (await call(api, "GET", "/api/orders", k1.token)).body.orders;
  const kRow = kOrders.find((o) => o.id === orderId);
  expect(kRow).toBeTruthy();
  expect(kRow.customer_id).toBeNull();
  expect(kRow.dropoff).toBeNull();
  expect((await call(api, "GET", "/api/orders", k2.token)).body.orders.map((o) => o.id)).not.toContain(orderId);
  expect((await call(api, "GET", "/api/orders", r1.token)).body.orders.map((o) => o.id)).not.toContain(orderId); // not assigned
  // Another cohort's kitchen and the admin's cohort filter.
  expect((await call(api, "GET", "/api/orders", ids(b, "restaurant")[0].token)).body.orders.map((o) => o.id)).not.toContain(orderId);
  // Page through riders with the server's signed cursor (the shared test
  // database grows past one page of 200 over repeated runs).
  let bCohort;
  for (let path = "/api/admin/riders?limit=200", pages = 0; path && !bCohort && pages < 50; pages += 1) {
    const page = (await call(api, "GET", path, admin)).body;
    bCohort = page.riders.find((r) => r.rider_id === ids(b, "rider")[0].id)?.cohort_id;
    path = page.next_cursor ? `/api/admin/riders?limit=200&cursor=${encodeURIComponent(page.next_cursor)}` : null;
  }
  expect(bCohort, "cohort b's rider must be listed").toBeTruthy();
  const filtered = (await call(api, "GET", `/api/orders?cohort=${bCohort}`, admin)).body.orders;
  expect(filtered.map((o) => o.id)).not.toContain(orderId);

  // Validation and bounds.
  for (const [q, code] of [["limit=101", 400], ["limit=0", 400], ["cursor=%%%", 400], ["unknown=1", 400], ["status=NOPE", 400], [`cohort=${bCohort}`, 403]]) {
    const r = await call(api, "GET", `/api/orders?${q}`, cust1.token);
    expect(r.status, q).toBe(code);
    expect(r.body.error.code, q).toBeTruthy();
  }
  const p1 = (await call(api, "GET", "/api/orders?limit=1", admin)).body;
  expect(p1.orders).toHaveLength(1);
  expect(p1.next_cursor).toBeTruthy();
  const p2 = (await call(api, "GET", `/api/orders?limit=1&cursor=${encodeURIComponent(p1.next_cursor)}`, admin)).body;
  expect(p2.orders[0].id).not.toBe(p1.orders[0].id);

  // Unauthorized and wrong-role access to every new route.
  const unauth = await api.fetch("/api/orders");
  expect(unauth.status()).toBe(401);
  for (const [path, token, code] of [
    ["/api/admin/overview", cust1.token, 403],
    ["/api/admin/riders", k1.token, 403],
    ["/api/admin/metrics", r1.token, 403],
    ["/api/admin/surge", cust1.token, 403],
    [`/api/riders/${r1.id}/overview`, k1.token, 403],
    [`/api/riders/${r2.id}/overview`, r1.token, 403],
    [`/api/riders/${r2.id}/route`, r1.token, 403],
    [`/api/riders/${r1.id}/route`, cust1.token, 403],
    [`/api/orders/${orderId}/track`, r1.token, 403],
  ]) {
    const r = await call(api, "GET", path, token);
    expect([code, 404], path).toContain(r.status);
  }

  // Sanitized metrics: no credentials or connection strings ever.
  const m = await api.fetch("/api/admin/metrics", { headers: { Authorization: `Bearer ${admin}` } });
  const text = await m.text();
  expect(m.status()).toBe(200);
  expect(text).not.toMatch(/whsec_|postgres:\/\/|redis:\/\/|password|signing|eyJ[a-zA-Z0-9_-]{10,}/i);
  await api.dispose();
});

test("offer decline and expiry are decided by the server and shown honestly", async ({ browser }) => {
  test.setTimeout(240_000);
  const api = await backend();
  const demo = await createCohort(api, { riders: 1, restaurants: 5, customers: 1, near: NEAR });
  const [cust] = ids(demo, "customer");
  const [k] = ids(demo, "restaurant");
  const [r] = ids(demo, "rider");
  const { id: orderId, page } = await placePaidOrder(api, browser, demo, cust);
  await page.getByRole("button", { name: "Pay now" }).click();
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID");
  await setStatus(api, k.token, orderId, "ACCEPTED");
  await ping(api, r, NEAR);
  await setStatus(api, k.token, orderId, "READY");

  const rp = await openAs(browser, demo, r, "/rider");
  const offer = rp.locator(`[data-testid=offer][data-order-id="${orderId}"]`);
  await expect(offer).toBeVisible({ timeout: 30_000 });
  const offerId = await offer.getAttribute("data-offer-id");
  await offer.getByRole("button", { name: /Decline/ }).click();
  await expect(rp.getByText("Offer declined.")).toBeVisible();
  const again = await call(api, "POST", `/api/riders/${r.id}/offers/${offerId}/accept`, r.token);
  expect(again.status).toBe(409);
  expect(again.body.error.code).toBe("OFFER_DECLINED");

  // The order is re-offered (same only rider; no auto re-offer is required
  // to happen to a decliner, so keep pinging and wait up to 60 s); then let
  // that offer run out: the UI shows Expired and the server refuses accept.
  await ping(api, r, NEAR);
  // Any offer other than the declined one (that card can linger until the
  // next 2 s refresh).
  const next = rp.locator(`[data-testid=offer]:not([data-offer-id="${offerId}"])`).first();
  const reoffered = await next.waitFor({ timeout: 60_000 }).then(() => true).catch(() => false);
  if (reoffered) {
    const id2 = await next.getAttribute("data-offer-id");
    // Pin to this offer: when it expires the server may re-offer at once,
    // and .first() would jump to the new offer. At zero the card shows
    // "Expired" with no Accept button until the next 2 s refresh drops it.
    const pinned = rp.locator(`[data-testid=offer][data-offer-id="${id2}"]`);
    await expect
      .poll(async () => {
        if ((await pinned.count()) === 0) return "removed";
        // Short timeout: the card can vanish between count() and this read.
        const t = (await pinned.getByRole("timer").textContent({ timeout: 500 }).catch(() => "")) || "";
        if (!/Expired/.test(t)) return "counting";
        return (await pinned.getByRole("button", { name: /Accept/ }).count()) === 0 ? "expired" : "expired-but-acceptable";
      }, { timeout: 45_000, intervals: [250] })
      .toMatch(/^(expired|removed)$/);
    const late = await call(api, "POST", `/api/riders/${r.id}/offers/${id2}/accept`, r.token);
    expect(late.status).toBe(409);
    expect(late.body.error.code).toBe("OFFER_EXPIRED");
  } else {
    test.info().annotations.push({ type: "note", description: "dispatch did not re-offer to the declining rider within 60 s; expiry checked by Go integration tests" });
  }
  await api.dispose();
});

test("rate limiting answers 429 with a retry delay only when the flag is on", async ({ browser }) => {
  const api = await backend();
  const flags = await features(api);
  const demo = await createCohort(api, { riders: 0, restaurants: 5, customers: 1, near: NEAR });
  const [cust] = ids(demo, "customer");
  // Bounded burst: 8 support questions (budget 1/s, burst 5).
  const results = [];
  for (let i = 0; i < 8; i += 1) results.push(await call(api, "POST", "/api/support/ask", cust.token, { question: "Where is my order?" }));
  const limited = results.filter((r) => r.status === 429);
  if (flags.feature_rate_limit) {
    expect(limited.length).toBeGreaterThan(0);
    expect(limited[0].body.error.code).toBe("RATE_LIMITED");
    expect(limited[0].body.error.details.retry_after_seconds).toBeGreaterThan(0);
  } else {
    expect(limited).toHaveLength(0);
  }
  await api.dispose();
});
