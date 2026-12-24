// Visual QA captures of the customer screens (F1-12, re-run as F2-12
// regression): real pages, real backend data, three widths,
// light and dark. Output goes to ../artifacts/frontend/F2/screens/customer/.
// Also asserts no horizontal overflow at any width.
import { test, expect } from "@playwright/test";
import { backend, demoFromPage, ids, setStatus, ping, acceptOfferFor, towards, createDemoCity, call } from "./helpers.js";

const OUT = "../artifacts/frontend/F2/screens/customer";
const WIDTHS = [1440, 1024, 390];

async function noOverflow(page) {
  const o = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(o, "horizontal overflow (px)").toBeLessThanOrEqual(0);
}

async function shoot(page, name, width, theme) {
  await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
  // Use the app's own theme toggle so every component (maps included) follows.
  const dark = await page.evaluate(() => document.documentElement.classList.contains("dark"));
  if (dark !== (theme === "dark")) {
    await page.getByRole("button", { name: /Switch to (light|dark) theme/ }).click();
    await page.waitForTimeout(theme === "dark" || dark ? 1500 : 0);
  }
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.waitForTimeout(400);
  await noOverflow(page);
  await page.screenshot({ path: `${OUT}/${name}-${width}-${theme}.png`, fullPage: true });
}

test("capture key screens at 1440/1024/390", async ({ page }) => {
  test.setTimeout(420_000);
  const api = await backend();

  for (const w of WIDTHS) {
    await page.goto("/");
    await shoot(page, "01-welcome", w, "light");
  }
  await page.goto("/login");
  for (const w of WIDTHS) await shoot(page, "02-login", w, "light");

  await createDemoCity(page);
  for (const w of WIDTHS) await shoot(page, "03-demo-access", w, "light");
  await page.getByRole("button", { name: "Continue as Demo customer 1" }).click();
  await expect(page.getByRole("heading", { name: /hungry/ })).toBeVisible();
  for (const w of WIDTHS) {
    await shoot(page, "04-browse", w, "light");
  }
  await shoot(page, "04-browse", 1440, "dark");

  await page.getByRole("link", { name: /Saffron Courtyard/ }).click();
  await page.getByRole("button", { name: "Add Chicken dum biryani to basket" }).click();
  await page.getByRole("button", { name: "Add Phirni to basket" }).click();
  for (const w of WIDTHS) await shoot(page, "05-restaurant", w, "light");
  await shoot(page, "05-restaurant", 390, "dark");

  await page.goto("/customer/checkout");
  for (const w of WIDTHS) await shoot(page, "06-checkout", w, "light");

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: "Place order" }).click();
  await page.waitForURL(/\/customer\/orders\/[0-9a-f-]{36}$/);
  const orderId = page.url().split("/").pop();
  for (const w of WIDTHS) await shoot(page, "07-order-unpaid", w, "light");

  await page.getByRole("button", { name: "Pay now" }).click();
  await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID");

  const demo = await demoFromPage(page);
  const kitchen = ids(demo, "restaurant")[2];
  const riders = ids(demo, "rider");
  const order = (await call(api, "GET", `/api/orders/${orderId}`, ids(demo, "customer")[0].token)).body;
  await setStatus(api, kitchen.token, orderId, "ACCEPTED");
  for (const r of riders) await ping(api, r, towards(order.pickup, order.dropoff, -0.25));
  await setStatus(api, kitchen.token, orderId, "READY");
  const rider = await acceptOfferFor(api, riders, orderId, towards(order.pickup, order.dropoff, -0.25));
  await ping(api, rider, order.pickup);
  await setStatus(api, rider.token, orderId, "PICKED_UP");
  await ping(api, rider, towards(order.pickup, order.dropoff, 0.45));
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "PICKED_UP");
  await expect(page.getByTestId("rider-pos")).toContainText(/Rider position updated/);
  // A real map (WebGL + OpenFreeMap tiles) with kitchen, drop-off and rider markers.
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByRole("img", { name: /^Rider/ })).toBeVisible();
  await expect(page.getByRole("img", { name: "Kitchen" })).toBeVisible();
  await expect(page.getByRole("img", { name: "Drop-off" })).toBeVisible();
  await page.waitForTimeout(2500); // let map tiles settle for the capture
  for (const w of WIDTHS) {
    await shoot(page, "08-order-live", w, "light");
    await shoot(page, "08-order-live", w, "dark");
  }

  await page.goto("/customer/orders");
  for (const w of WIDTHS) await shoot(page, "09-orders", w, "light");

  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: /Account and menu|Customer/ }).click();
  await page.waitForTimeout(300);
  await page.screenshot({ path: `${OUT}/10-account-sheet-390-light.png` });
  await api.dispose();
});
