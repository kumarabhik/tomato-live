// COPILOT-06/07 targeted ops journey: the real frontend served by the stack's
// Caddy, signed in as a provisioned admin, opens the control tower, asks two
// suggested copilot questions and records what the panel shows. No model
// provider is configured on this stack (SUPPORT_PROVIDER=none). Run from
// frontend/. usage: node ops_journey.mjs <admin_token_file> <base_url> <out_dir>
import { readFileSync } from "node:fs";
import { chromium } from "@playwright/test";

const [tokFile, base, outDir] = process.argv.slice(2);
const token = readFileSync(tokFile, "utf8").trim();
const claims = JSON.parse(Buffer.from(token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/"), "base64").toString());
const session = { token, actorId: claims.sub, role: "admin", expiresAt: new Date(claims.exp * 1000).toISOString(), source: "password", label: "ops-journey" };
const browser = await chromium.launch();
// Caddy's local CA is not trusted by the browser; only certificate trust is
// relaxed, for this local disposable stack.
const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1440, height: 900 } });
const page = await ctx.newPage();
const writes = [];
page.on("request", (r) => { if (r.method() !== "GET" && r.url().includes("/api/") && !r.url().includes("/api/admin/copilot/ask")) writes.push(`${r.method()} ${new URL(r.url()).pathname}`); });
await page.addInitScript((v) => sessionStorage.setItem("tl-session", v), JSON.stringify({ state: { session }, version: 0 }));
await page.goto(`${base}/ops`);
const panel = page.getByTestId("ops-copilot");
await panel.waitFor({ timeout: 30000 });
const results = [];
let fail = false;
for (const q of ["Why are orders waiting?", "Are workers experiencing failures?"]) {
  const resp = page.waitForResponse((r) => r.url().endsWith("/api/admin/copilot/ask"));
  await panel.getByRole("button", { name: q }).click();
  const r = await resp;
  const a = panel.getByTestId("copilot-answer");
  await a.waitFor({ timeout: 30000 });
  await panel.getByText(`Q: ${q}`).waitFor();
  await a.locator("details summary").click();
  const facts = await a.getByTestId("copilot-facts").locator("dt").count();
  const out = {
    question: q,
    http_status: r.status(),
    mode: await a.getAttribute("data-mode"),
    label: (await a.locator(".pill").first().textContent()).trim(),
    facts_shown: facts,
    unknowns_shown: await a.getByTestId("copilot-unknowns").count() > 0,
    recommendations_advisory: (await a.getByTestId("copilot-recs").count()) === 0 || (await a.getByTestId("copilot-recs").textContent()).includes("Advisory:"),
  };
  if (out.http_status !== 200 || out.mode !== "deterministic" || out.label !== "Rules-based answer" || out.facts_shown < 1 || !out.recommendations_advisory) fail = true;
  results.push(out);
  await panel.screenshot({ path: `${outDir}/04-ops-copilot-${results.length}.png` });
}
console.log(JSON.stringify({ results, non_get_api_requests_other_than_copilot: writes }, null, 1));
if (writes.length) fail = true;
await browser.close();
process.exit(fail ? 1 : 0);
