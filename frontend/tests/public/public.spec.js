// FINAL-09 public frontend checks: read-only, no accounts, no orders, no
// secrets. Accessibility basics on every public page, the deployment's
// security headers, the SPA fallback for client routes, and the guarantee that
// unknown API routes still return the JSON error envelope (never index.html).
import { expect, test } from "@playwright/test";

const PAGES = ["/", "/showcase", "/showcase/journey", "/showcase/scenarios", "/showcase/engineering", "/showcase/research", "/login", "/demo"];

for (const path of PAGES) {
  test(`accessibility basics: ${path}`, async ({ page }) => {
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    const res = await page.goto(path);
    expect(res.status()).toBe(200);
    await expect(page.locator("html")).toHaveAttribute("lang", /^[a-z]{2}/);
    await expect(page.getByRole("main")).toHaveCount(1);
    await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
    // The first keyboard stop is the skip link, and it targets the main region.
    await page.keyboard.press("Tab");
    await expect(page.getByRole("link", { name: "Skip to content" })).toBeFocused();
    // Every image has a text alternative (alt="" marks a decorative one).
    expect(await page.locator("img:not([alt])").count()).toBe(0);
    // Every button and link has an accessible name.
    const unnamed = await page.evaluate(() =>
      [...document.querySelectorAll("button, a[href]")].filter((el) => {
        const name = (el.getAttribute("aria-label") || el.textContent || el.getAttribute("title") || "").trim();
        const labelled = el.getAttribute("aria-labelledby");
        return !name && !labelled && !el.querySelector("img[alt]:not([alt=''])");
      }).length,
    );
    expect(unnamed).toBe(0);
    // No horizontal overflow on a phone-width viewport.
    await page.setViewportSize({ width: 390, height: 844 });
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(1);
    expect(errors).toEqual([]);
  });
}

test("security headers on the web app", async ({ request }) => {
  const res = await request.get("/");
  const h = res.headers();
  expect(h["strict-transport-security"]).toContain("max-age=");
  expect(h["content-security-policy"]).toContain("default-src 'self'");
  expect(h["content-security-policy"]).not.toContain("unsafe-inline");
  expect(h["x-content-type-options"]).toBe("nosniff");
  expect(h["x-frame-options"]).toBe("DENY");
});

test("client routes use the SPA fallback; unknown API routes return the JSON 404 envelope", async ({ request, page }) => {
  const spa = await request.get("/showcase/does-not-exist");
  expect(spa.status()).toBe(200);
  expect(spa.headers()["content-type"]).toContain("text/html");
  await page.goto("/showcase/does-not-exist");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

  for (const method of ["GET", "POST"]) {
    const api = await request.fetch("/api/definitely/not/here", { method, data: method === "POST" ? {} : undefined });
    expect(api.status()).toBe(404);
    expect(api.headers()["content-type"]).toContain("application/json");
    expect(Object.keys((await api.json()).error).sort()).toEqual(["code", "details", "message", "request_id"]);
  }
});

test("source maps are not served", async ({ request, page }) => {
  await page.goto("/");
  const script = await page.locator("script[type=module][src]").first().getAttribute("src");
  expect(script).toMatch(/^\/assets\//);
  const map = await request.get(`${script}.map`);
  expect(map.status()).toBe(404);
});

test("API docs and OpenAPI are reachable through the same origin", async ({ request }) => {
  expect((await request.get("/docs")).status()).toBe(200);
  const spec = await request.get("/openapi.json");
  expect(spec.status()).toBe(200);
  expect((await spec.json()).openapi).toMatch(/^3\./);
});
