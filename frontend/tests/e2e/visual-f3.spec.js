// F3 visual QA (capture). Checks every primary page for horizontal overflow
// at 1440 / 1024 / 390 px and saves a SMALL set of representative, compressed
// screenshots (JPEG) instead of hundreds of full-page PNGs.
//   SHOTS=<dir> sets the output folder (default artifacts/frontend/F3/screens).
import { test, expect } from "@playwright/test";
import { mkdirSync } from "node:fs";
import { createDemoCity, demoFromPage, ids, openAs, stackEnv } from "./helpers.js";

const OUT = process.env.SHOTS || "../artifacts/frontend/F3/screens";
const WIDTHS = [1440, 1024, 390];
mkdirSync(OUT, { recursive: true });

async function noOverflow(page, label) {
  const m = await page.evaluate(() => {
    const cw = document.documentElement.clientWidth;
    // Name the widest offenders whose overflow is not clipped by a scrolling ancestor.
    const clipped = (el) => {
      for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
        const o = getComputedStyle(p).overflowX;
        if (o === "auto" || o === "scroll" || o === "hidden" || o === "clip") return true;
      }
      return false;
    };
    const off = [...document.querySelectorAll("body *")]
      .filter((el) => el.getBoundingClientRect().right > cw + 0.5 && !clipped(el))
      .slice(0, 5)
      .map((el) => `${el.tagName.toLowerCase()}[${String(el.className?.baseVal ?? el.className ?? "").slice(0, 60)}] "${(el.textContent || "").trim().slice(0, 30)}"`);
    return { sw: document.documentElement.scrollWidth, cw, off };
  });
  expect(m.sw, `${label}: page wider than the viewport (${m.sw} > ${m.cw}); ${m.off.join(" | ")}`).toBeLessThanOrEqual(m.cw);
}

async function shoot(page, name, { theme = "light", full = true } = {}) {
  if (theme === "dark") {
    await page.evaluate(() => document.documentElement.classList.add("dark"));
  }
  await page.screenshot({ path: `${OUT}/${name}-${theme}.jpg`, type: "jpeg", quality: 50, fullPage: full });
  if (theme === "dark") await page.evaluate(() => document.documentElement.classList.remove("dark"));
}

async function settle(page) {
  await expect(page.locator("h1").first()).toBeVisible();
  await page.waitForLoadState("networkidle").catch(() => {});
}

test("capture: showcase pages at three widths", async ({ page }) => {
  test.setTimeout(300_000);
  for (const path of ["/showcase", "/showcase/engineering", "/showcase/research", "/showcase/journey", "/showcase/scenarios"]) {
    for (const w of WIDTHS) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.goto(path);
      await settle(page);
      await noOverflow(page, `${path} @${w}`);
      const slug = path.replace(/\//g, "-").replace(/^-/, "");
      if (w !== 1024) await shoot(page, `${slug}-${w}`);
    }
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/showcase/engineering");
  await settle(page);
  await shoot(page, "showcase-engineering-1440", { theme: "dark", full: false });
});

test("capture: guided journey finished, desktop and phone", async ({ page }) => {
  test.setTimeout(480_000);
  await page.goto("/showcase/journey");
  await page.getByTestId("demo-city-gate").getByRole("button", { name: "Create demo city" }).click();
  await page.getByRole("combobox").selectOption("x10");
  await page.getByTestId("tour-all").click();
  await expect(page.getByTestId("tour-finished")).toBeVisible({ timeout: 420_000 });
  for (const w of WIDTHS) {
    await page.setViewportSize({ width: w, height: 900 });
    await noOverflow(page, `journey finished @${w}`);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await shoot(page, "journey-finished-1440");
  await page.setViewportSize({ width: 390, height: 844 });
  await shoot(page, "journey-finished-390");
  await page.setViewportSize({ width: 1440, height: 900 });
  await shoot(page, "journey-finished-1440", { theme: "dark", full: false });
});

test("primary workspaces have no horizontal overflow at three widths", async ({ page, browser }) => {
  test.setTimeout(300_000);
  await createDemoCity(page);
  const demo = await demoFromPage(page);
  const pages = [
    [ids(demo, "customer")[0], ["/customer", "/customer/orders", "/customer/checkout"]],
    [ids(demo, "restaurant")[0], ["/kitchen"]],
    [ids(demo, "rider")[0], ["/rider"]],
  ];
  for (const [identity, paths] of pages) {
    for (const path of paths) {
      for (const w of WIDTHS) {
        const p = await openAs(browser, demo, identity, path, { viewport: { width: w, height: 900 } });
        await settle(p);
        await noOverflow(p, `${path} @${w}`);
        await p.context().close();
      }
    }
  }
  const env = stackEnv();
  await page.goto("/login");
  await page.getByLabel("Username").fill(env.ADMIN_USERNAME);
  await page.getByLabel("Password").fill(env.ADMIN_PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Control tower" })).toBeVisible();
  for (const path of ["/ops", "/ops/orders", "/ops/riders", "/ops/surge", "/ops/health", "/showcase"]) {
    for (const w of WIDTHS) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.goto(path);
      await settle(page);
      await noOverflow(page, `${path} @${w}`);
    }
  }
});

test("keyboard: showcase navigation and journey controls are reachable and operable", async ({ page }) => {
  await page.goto("/showcase");
  await settle(page);
  const nav = page.getByRole("navigation", { name: "Showcase" });
  await nav.getByRole("link", { name: "Engineering evidence" }).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/showcase\/engineering$/);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("What was measured");
  // In-page section links move focus target into view.
  await page.getByRole("navigation", { name: "On this page" }).getByRole("link", { name: "Load tests" }).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/#load$/);
  // Tab order reaches the Run buttons on the scenarios page without a mouse.
  await page.goto("/showcase/scenarios");
  await settle(page);
  let reached = false;
  for (let i = 0; i < 40 && !reached; i += 1) {
    await page.keyboard.press("Tab");
    reached = await page.evaluate(() => document.activeElement?.textContent?.includes("Create demo city") || false);
  }
  expect(reached, "the demo city button is reachable by keyboard").toBe(true);
});
