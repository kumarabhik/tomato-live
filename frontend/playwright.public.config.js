// Public frontend checks (FINAL-09) against a DEPLOYED web build, read-only:
// no stack secrets, no accounts, no orders. The target comes from PUBLIC_URL,
// for example PUBLIC_URL=https://demo.example.com npx playwright test -c playwright.public.config.js
import { defineConfig, devices } from "@playwright/test";

if (!process.env.PUBLIC_URL) throw new Error("set PUBLIC_URL to the deployed web app origin");

export default defineConfig({
  testDir: "tests/public",
  timeout: 60_000,
  expect: { timeout: 15_000 },
  workers: 1,
  retries: 0,
  reporter: [["list"], ["json", { outputFile: "test-results/public-results.json" }]],
  // PUBLIC_INSECURE_TLS=1 only for the local rehearsal behind Caddy's self-signed CA; never for the public host.
  use: { baseURL: process.env.PUBLIC_URL, ignoreHTTPSErrors: process.env.PUBLIC_INSECURE_TLS === "1", trace: "retain-on-failure", screenshot: "only-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } }],
});
