// Playwright E2E against a REAL backend (tests/e2e/stack.sh up). The UI is
// served by `vite preview` (production build) with the same-origin proxy and
// the operator-side demo payment signer, started by tests/e2e/serve.mjs.
import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "tests/e2e",
  timeout: 180_000,
  expect: { timeout: 20_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [["list"], ["json", { outputFile: "test-results/e2e-results.json" }]],
  use: {
    baseURL: "http://127.0.0.1:4173",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } }],
  webServer: {
    // tests/e2e/serve.mjs reads the stack secrets itself: nothing secret is
    // placed in this config, which the JSON reporter serializes.
    command: "node tests/e2e/serve.mjs",
    url: "http://127.0.0.1:4173",
    reuseExistingServer: false,
    timeout: 180_000,
  },
});
