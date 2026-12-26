// F3 showcase against the REAL backend (EVAL_MODE, DEMO_PAYMENTS on in the
// E2E stack). The UI runs each step as a real demo token; these tests then
// re-read the server independently, so a green card is never the only proof.
//   1. guided journey: twelve server-confirmed steps, then the customer's
//      order is DELIVERED and PAID and the rider's slots are all free;
//   2. feature scenarios, with verdicts checked per flag profile;
//   3. recorded evidence and research pages render every section.
import { test, expect } from "@playwright/test";
import { backend, call, demoFromPage, ids, features, stackEnv } from "./helpers.js";

async function openCity(page, path) {
  await page.goto(path);
  const gate = page.getByTestId("demo-city-gate");
  await gate.getByRole("button", { name: "Create demo city" }).click();
  await expect(gate).toHaveCount(0);
}

test("guided journey: all twelve steps confirmed by the server", async ({ page }) => {
  test.setTimeout(480_000);
  const api = await backend();
  await openCity(page, "/showcase/journey");
  await page.getByRole("combobox").selectOption("x10");
  await page.getByTestId("tour-all").click();
  await expect(page.getByTestId("tour-finished")).toBeVisible({ timeout: 420_000 });
  const steps = page.getByTestId("tour-step");
  await expect(steps).toHaveCount(12);
  for (let i = 0; i < 12; i += 1) await expect(steps.nth(i)).toHaveAttribute("data-state", "done");
  await expect(page.getByTestId("conn")).toHaveAttribute("data-phase", "finished");

  // Independent re-read with the actors' own tokens.
  const demo = await demoFromPage(page);
  const customer = ids(demo, "customer")[0];
  const list = await call(api, "GET", "/api/orders?limit=5", customer.token);
  expect(list.status).toBe(200);
  const o = list.body.orders[0];
  expect(o.status).toBe("DELIVERED");
  expect(o.payment_status).toBe("PAID");
  const offered = page.getByTestId("tour-step").nth(4);
  const riderLabel = (await offered.textContent()).match(/Demo rider \d/)[0];
  const rider = ids(demo, "rider").find((r) => r.label === riderLabel);
  const ov = await call(api, "GET", `/api/riders/${rider.id}/overview`, rider.token);
  expect(ov.body.slots.some((s) => s.order_id === o.id)).toBe(false);
  expect((ov.body.route.stops || []).some((s) => s.order_id === o.id)).toBe(false);
  // Movement was real pings with that rider's session, not a browser effect.
  expect(Number((await page.getByTestId("tour-pings").textContent()).split("/")[0])).toBeGreaterThan(0);
  await api.dispose();
});

async function runScenario(page, id, timeout = 60_000) {
  const card = page.locator(`[data-testid=scenario][data-scenario=${id}]`);
  await card.getByRole("button", { name: /^Run:/ }).click();
  await expect(card).not.toHaveAttribute("data-state", /idle|running/, { timeout });
  return card;
}

test("feature scenarios report the server's real behaviour", async ({ page }) => {
  test.setTimeout(600_000);
  const api = await backend();
  const flags = await features(api);
  await openCity(page, "/showcase/scenarios");

  for (const id of ["idempotency", "replay", "sse"]) {
    const card = await runScenario(page, id);
    await expect(card, id).toHaveAttribute("data-state", "pass");
  }
  const sup = await runScenario(page, "support");
  await expect(sup).toHaveAttribute("data-state", "observed");
  await expect(sup).toContainText(/deterministic/); // no model key in the E2E stack: labelled, not hidden

  const rl = await runScenario(page, "ratelimit");
  await expect(rl).toHaveAttribute("data-state", flags.feature_rate_limit ? "pass" : "unavailable");
  if (flags.feature_rate_limit) await expect(rl).toContainText(/429 RATE_LIMITED/);
  else await expect(rl).toContainText(/No request was limited/);

  const exp = await runScenario(page, "expiry", 150_000);
  await expect(exp).toHaveAttribute("data-state", "pass");
  await expect(exp).toContainText(/409 OFFER_EXPIRED/);

  const cap = await runScenario(page, "capacity", 300_000);
  await expect(cap).toHaveAttribute("data-state", "pass");
  await expect(cap).toContainText(/2 of 2 taken/);
  await expect(cap).toContainText(flags.feature_batching ? /Route-optimised|Ordinary assignment|Appended in order/ : /Ordinary assignment/);

  // Operator-only scenario: refused without an operator, real data with one.
  const surge = await runScenario(page, "surge");
  await expect(surge).toHaveAttribute("data-state", "unavailable");
  await expect(surge).toContainText(/operator/);
  const env = stackEnv();
  await page.goto("/login");
  await page.getByLabel("Username").fill(env.ADMIN_USERNAME);
  await page.getByLabel("Password").fill(env.ADMIN_PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Control tower" })).toBeVisible();
  await page.goto("/showcase/scenarios");
  const s2 = await runScenario(page, "surge");
  if (flags.feature_surge_heatmap) {
    await expect(s2).toHaveAttribute("data-state", "observed");
    await expect(s2).toContainText(/H3 resolution/);
  } else {
    await expect(s2).toHaveAttribute("data-state", "unavailable");
    await expect(s2).toContainText(/off on this server/);
  }
  await api.dispose();
});

test("engineering evidence and research pages render every recorded section", async ({ page }) => {
  const errors = [];
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
  await page.goto("/showcase/engineering");
  for (const h of ["Architecture and module boundaries", "Transactional assignment safety", "Payment idempotency", "Rider capacity guarantees",
    "Worker crash recovery and Redis outage", "SSE replay and reconnect", "Race detector and mutation tests", "Recorded load tests (k6)",
    "Surge fairness experiment (A/B)", "Exact planner versus VROOM", "Synthetic batching experiments", "ML research: LaDe ETA experiments (offline; no model adopted)",
    "What the numbers do not prove", "Independent test evidence"]) {
    await expect(page.getByRole("heading", { name: h, exact: true })).toBeVisible();
  }
  await expect(page.getByText("Source:", { exact: false }).first()).toBeVisible();
  await page.goto("/showcase/research");
  for (const h of ["Backend software in use", "Web app libraries", "Research references"]) {
    await expect(page.getByRole("heading", { name: h })).toBeVisible();
  }
  await expect(page.getByText(/FoodMatch's published results are its own/)).toBeVisible();
  expect(errors).toEqual([]);
});
