// Local, unpublished check of the production packaging (ADR D42): the real
// deploy/Caddyfile serving frontend/dist in front of the real tomato-fe API.
// Run through tests/deploy/caddy-check.sh, which starts and removes the
// temporary Caddy container. Nothing here is deployed or published.
import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "tests/deploy",
  timeout: 120_000,
  expect: { timeout: 20_000 },
  workers: 1,
  retries: 0,
  reporter: [["list"], ["json", { outputFile: "test-results/deploy-results.json" }]],
  use: {
    baseURL: process.env.CADDY_URL || "http://127.0.0.1:18380",
    trace: "off",
    screenshot: "off",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } }],
});
