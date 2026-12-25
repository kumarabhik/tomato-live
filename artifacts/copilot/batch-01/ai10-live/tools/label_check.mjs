// AI-10 step 7: the real frontend (served by the stack's Caddy) asks one
// suggested question about the synthetic order and reports the provider label
// it shows. One support request (≤4 provider requests). Run from frontend/.
// usage: node label_check.mjs <session.json> <base_url> <out_dir>
import { readFileSync } from "node:fs";
import { chromium } from "@playwright/test";

const [sessionFile, base, outDir, pfx = ""] = process.argv.slice(2);
const s = JSON.parse(readFileSync(sessionFile, "utf8"));
const claims = JSON.parse(Buffer.from(s.customer_token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/"), "base64").toString());
const session = { token: s.customer_token, actorId: s.customer_id, role: "customer", expiresAt: new Date(claims.exp * 1000).toISOString(), source: "demo", label: "Synthetic customer" };
const browser = await chromium.launch();
// The stack uses Caddy's local CA, which the browser does not trust; only
// certificate trust is relaxed, for this local disposable stack.
const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1440, height: 900 } });
const page = await ctx.newPage();
await page.addInitScript((v) => sessionStorage.setItem("tl-session", v), JSON.stringify({ state: { session }, version: 0 }));
await page.goto(`${base}/customer/orders/${s.order_id}`);
const chat = page.getByTestId("support-chat");
await chat.getByRole("button", { name: "Where is my order?" }).click();
const a = chat.getByTestId("support-answer").last();
await a.waitFor({ timeout: 30000 });
const out = {
  mode: await a.getAttribute("data-mode"),
  data_provider: await a.getAttribute("data-provider"),
  label: (await a.locator(".pill").first().textContent()).trim(),
  note: (await a.locator("p.text-xs").last().textContent()).trim(),
};
await chat.screenshot({ path: `${outDir}/${pfx}05-frontend-label.png` });
console.log(JSON.stringify(out));
await browser.close();
