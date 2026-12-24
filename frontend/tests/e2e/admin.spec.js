// Operator sign-in with a real provisioned admin (stack.sh provisions it),
// role routing, the control tower pages, order lookup and admin tracking,
// and logout.
import { test, expect } from "@playwright/test";
import { stackEnv, createDemoCity, orderFromUI } from "./helpers.js";

test("wrong password is refused with the server's error", async ({ page }) => {
  await page.goto("/login");
  await page.getByLabel("Username").fill(stackEnv().ADMIN_USERNAME);
  await page.getByLabel("Password").fill("definitely-wrong");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("alert")).toContainText(/don't match/);
});

test("admin signs in, looks up a customer's order, follows it live, and signs out", async ({ page, browser }) => {
  // A customer places an order in a separate browser context.
  const cctx = await browser.newContext();
  const cpage = await cctx.newPage();
  await createDemoCity(cpage);
  await cpage.getByRole("button", { name: "Continue as Demo customer 1" }).click();
  const orderId = await orderFromUI(cpage, { restaurant: "Griddle", dishes: ["Skin-on fries"] });
  await cctx.close();

  const env = stackEnv();
  await page.goto("/ops");
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible(); // guarded
  await page.getByLabel("Username").fill(env.ADMIN_USERNAME);
  await page.getByLabel("Password").fill(env.ADMIN_PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Control tower" })).toBeVisible();
  await expect(page.getByTestId("ops-kpis")).toBeVisible();

  // Token is not in any URL.
  expect(page.url()).not.toMatch(/token|eyJ/);

  // Orders table (GET /api/orders as operator) lists the new order.
  await page.goto("/ops/orders");
  await expect(page.getByTestId("ops-orders").getByRole("link", { name: `#${orderId.slice(0, 8)}` })).toBeVisible();
  await page.getByLabel("Open an order by id").fill("not-a-uuid");
  await expect(page.getByRole("button", { name: "Open", exact: true })).toBeDisabled();
  await page.getByLabel("Open an order by id").fill(orderId);
  await page.getByRole("button", { name: "Open", exact: true }).click();
  await expect(page.getByTestId("order-status")).toHaveAttribute("data-status", "PLACED");
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "live");
  await expect(page.getByRole("button", { name: "Pay now" })).toHaveCount(0); // operators don't pay

  // Customer-only areas are refused to the admin.
  await page.goto("/customer");
  await expect(page.getByRole("heading", { name: /for Customer accounts/ })).toBeVisible();

  // The other control tower views render real server data or say why not.
  await page.goto("/ops/riders");
  await expect(page.getByTestId("ops-riders")).toBeVisible();
  await page.goto("/ops/surge");
  await expect(page.getByTestId("surge-enabled").or(page.getByTestId("surge-disabled"))).toBeVisible();
  await expect(page.getByTestId("batching")).toBeVisible();
  await page.goto("/ops/health");
  await expect(page.getByTestId("process-metrics")).toBeVisible();
  await expect(page.getByTestId("prom-on").or(page.getByTestId("prom-off"))).toBeVisible();

  await page.getByRole("button", { name: /Operations|Account and menu/ }).click();
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByText("You've signed out.")).toBeVisible();
  await page.goto("/ops");
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
});
