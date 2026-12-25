// AI-09 support chat journeys.
// 1. Real backend (EVAL_MODE stack, SUPPORT_PROVIDER=none): the four suggested
//    questions are answered by the server's rules; the label, intent and
//    evidence come from the real response.
// 2. Answer states the E2E stack cannot produce (a GroqCloud answer, a
//    fallback after a GroqCloud failure, an unavailable server, a slow
//    answer): the support endpoint ONLY is replaced in the browser with
//    server-shaped JSON, to check rendering, responsiveness and
//    accessibility. These are UI checks, not provider evidence.
// Screenshots go to ../artifacts/ai/batch-02/screens/.
import { test, expect } from "@playwright/test";
import { backend, createCohort, ids, openAs } from "./helpers.js";

const OUT = "../artifacts/ai/batch-02/screens";
const GRID = { lat: 12.9716, lng: 77.5946 };
const QUESTIONS = {
  "Where is my order?": "WHERE_IS_ORDER",
  "Why is my order late?": "WHY_LATE",
  "Has my rider collected the order?": "ORDER_STATUS",
  "What is the estimated arrival?": "ETA",
};

async function noOverflow(page) {
  const o = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(o, "horizontal overflow (px)").toBeLessThanOrEqual(0);
}

async function placeOrder(page) {
  await page.getByRole("link", { name: /Forno Verde/ }).first().click();
  await page.getByRole("button", { name: "Add Margherita to basket" }).click();
  await page.goto("/customer/checkout");
  await page.getByRole("button", { name: "Place order" }).click();
  await page.waitForURL(/\/customer\/orders\/[0-9a-f-]{36}$/);
  return page.url().split("/").pop();
}

async function orderPage(browser, viewport) {
  const api = await backend();
  const demo = await createCohort(api, { riders: 1, restaurants: 5, customers: 1, capacity: 2, near: GRID });
  const page = await openAs(browser, demo, ids(demo, "customer")[0], "/customer", { viewport });
  const orderId = await placeOrder(page);
  return { page, orderId, chat: page.getByTestId("support-chat") };
}

test("real backend: suggested questions get labelled rules-based answers with evidence", async ({ browser }) => {
  const { page, orderId, chat } = await orderPage(browser, { width: 1440, height: 900 });
  for (const [q, intent] of Object.entries(QUESTIONS)) {
    const resp = page.waitForResponse((r) => r.url().endsWith("/api/support/ask") && r.request().method() === "POST");
    await chat.getByRole("button", { name: q }).click();
    const r = await resp;
    expect(r.status()).toBe(200);
    const body = await r.json();
    expect(body.order_id).toBe(orderId);
    expect(body.intent, q).toBe(intent);
    expect(body.mode).toBe("deterministic");
    expect(body.provider).toBeNull();
    expect(Array.isArray(body.unverifiable_claims)).toBe(true);
    // Status answers state an unconfirmed payment (D46); the order is unpaid.
    if (intent === "ORDER_STATUS") expect(body.answer).toContain("Payment has not been confirmed yet.");
    const a = chat.getByTestId("support-answer").last();
    await expect(a).toContainText(body.answer);
  }
  const answers = chat.getByTestId("support-answer");
  await expect(answers).toHaveCount(4);
  for (let i = 0; i < 4; i += 1) {
    await expect(answers.nth(i)).toHaveAttribute("data-mode", "deterministic");
    await expect(answers.nth(i).locator(".pill")).toHaveText("Rules-based answer");
    await expect(answers.nth(i)).not.toContainText(/GroqCloud|Anthropic|AI-assisted/);
  }
  // Evidence opens from the keyboard.
  const summary = answers.last().getByText("What this answer is based on");
  await summary.focus();
  await page.keyboard.press("Enter");
  await expect(answers.last().getByRole("list", { name: "Tool calls the server reported" })).toBeVisible();
  await noOverflow(page);
  await chat.screenshot({ path: `${OUT}/support-real-rules-1440.png` });
  await page.setViewportSize({ width: 390, height: 844 });
  await noOverflow(page);
  await chat.screenshot({ path: `${OUT}/support-real-rules-390.png` });
});

const shaped = (over) => ({ resolution: "GIVEN", status: "CREATED", version: 1, intent: "WHERE_IS_ORDER", eta: null, delay: null, delay_reasons: [], unverifiable_claims: [], as_of: new Date().toISOString(), answer: "Your order is CREATED. Payment has not been confirmed yet.", evidence: [{ fact: "status", value: "CREATED", source: "get_order", observed_at: null }], tool_calls: [{ name: "get_order", caller: "model", outcome: "ok", duration_ms: 3 }, { name: "respond", caller: "model", outcome: "ok", duration_ms: 0 }], mode: "provider", provider: "groq", model: "openai/gpt-oss-20b", fallback_reason: null, ...over });

const STATES = [
  ["groq", (id) => ({ status: 200, json: shaped({ order_id: id }) }), "GroqCloud-assisted answer", /GroqCloud \(openai\/gpt-oss-20b\) chose which order lookups/],
  ["groq-fallback", (id) => ({ status: 200, json: shaped({ order_id: id, mode: "deterministic_fallback", model: null, fallback_reason: "PROVIDER_UNAVAILABLE", tool_calls: [{ name: "get_order", caller: "server", outcome: "ok", duration_ms: 2 }] }) }), "Fallback answer", /GroqCloud didn't give a usable reply \(provider unavailable\)/],
];

for (const width of [1440, 390]) {
  test(`UI states at ${width}px (support endpoint replaced in the browser)`, async ({ browser }) => {
    const { page, orderId, chat } = await orderPage(browser, { width, height: width === 390 ? 844 : 900 });
    let next = null;
    let release = null;
    await page.route("**/api/support/ask", async (route) => {
      const r = next(orderId);
      if (release) await release;
      await route.fulfill({ status: r.status, contentType: "application/json", body: JSON.stringify(r.json) });
    });
    for (const [name, make, label, note] of STATES) {
      next = make;
      await chat.getByRole("button", { name: "Where is my order?" }).click();
      const a = chat.getByTestId("support-answer").last();
      await expect(a.locator(".pill")).toHaveText(label);
      await expect(a).toContainText(note);
      if (name === "groq-fallback") await expect(a).toHaveAttribute("data-provider", "");
      await noOverflow(page);
      await chat.screenshot({ path: `${OUT}/support-${name}-${width}.png` });
    }
    // Loading: a held response shows a status, disables the suggestions.
    let open;
    release = new Promise((r) => { open = r; });
    next = make503;
    await chat.getByRole("button", { name: "Why is my order late?" }).click();
    await expect(chat.getByRole("status")).toHaveText("Checking the order…");
    await expect(chat.getByRole("button", { name: "Where is my order?" })).toBeDisabled();
    await chat.screenshot({ path: `${OUT}/support-loading-${width}.png` });
    open();
    // Unavailable: an alert, never an answer card.
    await expect(chat.getByRole("alert").last()).toHaveText("Support isn't available on this server right now.");
    await expect(chat.getByRole("status")).toHaveCount(0);
    await noOverflow(page);
    await chat.screenshot({ path: `${OUT}/support-unavailable-${width}.png` });
  });
}

function make503() {
  return { status: 503, json: { error: { code: "SUPPORT_UNAVAILABLE", message: "support unavailable" } } };
}
