// F2-12 visual QA of the role workspaces: real pages with real backend data,
// Chromium at 1440 / 1024 / 390, light and dark. Asserts no horizontal
// overflow and that keyboard focus is visible, and writes screenshots to
// ../artifacts/frontend/F2/screens/workspaces/ for review.
import { test, expect } from "@playwright/test";
import { backend, createCohort, ids, openAs, stackEnv, setStatus } from "./helpers.js";

const OUT = "../artifacts/frontend/F2/screens/workspaces";
const WIDTHS = [1440, 1024, 390];
const GRID = { lat: 12.9716, lng: 77.5946 };

async function noOverflow(page) {
  const o = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(o, "horizontal overflow (px)").toBeLessThanOrEqual(0);
}

async function setTheme(page, theme) {
  const dark = await page.evaluate(() => document.documentElement.classList.contains("dark"));
  if (dark !== (theme === "dark")) {
    await page.getByRole("button", { name: /Switch to (light|dark) theme/ }).click();
    await page.waitForTimeout(1500); // maps rebuild with the other basemap
  }
}

// reopen: for shots of a modal (which makes the theme button inert), close
// it, switch the theme on the page itself, then reopen it before capturing.
async function shoot(page, name, { widths = WIDTHS, themes = ["light", "dark"], reopen } = {}) {
  for (const theme of themes) {
    for (const width of widths) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
      if (reopen) {
        await page.keyboard.press("Escape");
        await expect(page.getByRole("dialog")).toHaveCount(0);
      }
      await setTheme(page, theme);
      if (reopen) await reopen();
      await page.evaluate(() => window.scrollTo(0, 0));
      await page.waitForTimeout(500);
      await noOverflow(page);
      await page.screenshot({ path: `${OUT}/${name}-${width}-${theme}.png`, fullPage: true });
    }
  }
  if (reopen) await page.keyboard.press("Escape");
  await setTheme(page, "light");
  await page.setViewportSize({ width: 1440, height: 900 });
  if (reopen) await reopen();
}

async function placeOrder(page, pay) {
  await page.getByRole("link", { name: /Forno Verde/ }).first().click();
  await page.getByRole("button", { name: "Add Margherita to basket" }).click();
  await page.getByRole("button", { name: "Add Margherita to basket" }).click();
  await page.goto("/customer/checkout");
  await page.getByRole("button", { name: "Place order" }).click();
  await page.waitForURL(/\/customer\/orders\/[0-9a-f-]{36}$/);
  if (pay) {
    await page.getByRole("button", { name: "Pay now" }).click();
    await expect(page.getByTestId("payment-status")).toHaveAttribute("data-status", "PAID");
  }
  return page.url().split("/").pop();
}

test("capture the F2 workspaces at 1440/1024/390, light and dark", async ({ browser }) => {
  test.setTimeout(600_000);
  const api = await backend();
  const demo = await createCohort(api, { riders: 1, restaurants: 5, customers: 2, capacity: 2, near: GRID, city: "Synthetic OSRM grid" });
  const [c1, c2] = ids(demo, "customer");
  const kitchen = ids(demo, "restaurant")[0];
  const rider = ids(demo, "rider")[0];

  // Orders in several kitchen stages: one paid, one unpaid.
  const cp = await openAs(browser, demo, c1, "/customer");
  const paidId = await placeOrder(cp, true);
  const cp2 = await openAs(browser, demo, c2, "/customer");
  await placeOrder(cp2, false);

  const kp = await openAs(browser, demo, kitchen, "/kitchen");
  await expect(kp.locator(`[data-testid=kitchen-order][data-order-id="${paidId}"]`)).toBeVisible();
  // Keyboard: the first tab stop is the skip link, and focus is visible.
  await kp.keyboard.press("Tab");
  await expect(kp.getByRole("link", { name: "Skip to content" })).toBeFocused();
  await shoot(kp, "11-kitchen-queue");
  await kp.locator(`[data-testid=kitchen-order][data-order-id="${paidId}"]`).getByRole("button", { name: "Accept order" }).click();
  const openDetail = async () => {
    await kp.locator(`[data-testid=kitchen-order][data-order-id="${paidId}"]`).getByRole("button", { name: "Details" }).click();
    await expect(kp.getByRole("dialog")).toBeVisible();
  };
  await openDetail();
  await shoot(kp, "12-kitchen-detail", { widths: [1440, 390], reopen: openDetail });
  await kp.keyboard.press("Escape");

  // Rider: sharing (simulated), then an offer, then the route.
  const rp = await openAs(browser, demo, rider, "/rider");
  await shoot(rp, "13-rider-idle", { themes: ["light"] });
  const share = rp.getByTestId("location-share");
  await share.getByRole("button", { name: "Start sharing" }).click();
  await expect(share).toHaveAttribute("data-status", "sharing");
  await expect(rp.getByTestId("rider-presence")).toHaveAttribute("data-state", "ONLINE", { timeout: 20_000 });
  await setStatus(api, kitchen.token, paidId, "READY");
  await expect(rp.getByTestId("offer")).toBeVisible({ timeout: 30_000 });
  await shoot(rp, "14-rider-offer", { widths: [390, 1440], themes: ["light", "dark"] });
  if (await rp.getByTestId("offer").getByRole("button", { name: /Accept/ }).count()) {
    await rp.getByTestId("offer").getByRole("button", { name: /Accept/ }).click();
  }
  await expect(rp.getByTestId("route-stop").first()).toBeVisible({ timeout: 30_000 });
  await rp.waitForTimeout(4000); // route geometry + tiles
  await shoot(rp, "15-rider-route");

  // Customer order page with live tracking and a grounded support answer.
  await cp.reload();
  const chat = cp.getByTestId("support-chat");
  await chat.getByRole("button", { name: "Where is my order?" }).click();
  await expect(chat.getByTestId("support-answer")).toBeVisible({ timeout: 30_000 });
  await shoot(cp, "16-order-support");

  // Operations, signed in with the provisioned operator account.
  const env = stackEnv();
  const actx = await browser.newContext();
  const ap = await actx.newPage();
  await ap.goto("/login");
  await ap.getByLabel("Username").fill(env.ADMIN_USERNAME);
  await ap.getByLabel("Password").fill(env.ADMIN_PASSWORD);
  await ap.getByRole("button", { name: "Sign in" }).click();
  await expect(ap.getByTestId("ops-kpis")).toBeVisible();
  await ap.waitForTimeout(3000);
  await shoot(ap, "17-ops-control-tower");
  await ap.goto("/ops/orders");
  await expect(ap.getByTestId("ops-orders")).toBeVisible();
  await shoot(ap, "18-ops-orders");
  await ap.goto(`/ops/riders?rider=${rider.id}`);
  await expect(ap.getByTestId("ops-riders")).toBeVisible();
  await ap.waitForTimeout(2500);
  await shoot(ap, "19-ops-riders");
  await ap.goto("/ops/surge");
  await expect(ap.getByTestId("batching")).toBeVisible();
  await ap.waitForTimeout(2500);
  await shoot(ap, "20-ops-surge");
  await ap.goto("/ops/health");
  await expect(ap.getByTestId("process-metrics")).toBeVisible();
  await shoot(ap, "21-ops-health");
  await ap.setViewportSize({ width: 390, height: 844 });
  await ap.getByRole("button", { name: /Account and menu|Operations/ }).click();
  await ap.waitForTimeout(300);
  await ap.screenshot({ path: `${OUT}/22-ops-menu-390-light.png` });
  await api.dispose();
});
