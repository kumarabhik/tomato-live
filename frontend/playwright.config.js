// Playwright E2E against a REAL backend (tests/e2e/stack.sh up). The UI is
// served by `vite preview` (production build) with the same-origin proxy and
// the operator-side demo payment signer. Secrets are read from
// .e2e/stack.env and passed to the preview server's environment only.
import { defineConfig, devices } from "@playwright/test";
import { readFileSync, existsSync } from "node:fs";

function stackEnv() {
  const p = ".e2e/stack.env";
  if (!existsSync(p)) return {};
  return Object.fromEntries(
    readFileSync(p, "utf8")
      .split(/\r?\n/)
      .filter((l) => l && !l.startsWith("#") && l.includes("="))
      .map((l) => [l.slice(0, l.indexOf("=")), l.slice(l.indexOf("=") + 1)]),
  );
}

const env = stackEnv();
export const BACKEND = `http://127.0.0.1:${env.API_PORT || 18190}`;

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
    command: "npx vite build && npx vite preview",
    url: "http://127.0.0.1:4173",
    reuseExistingServer: false,
    timeout: 180_000,
    env: {
      TOMATO_BACKEND: BACKEND,
      TOMATO_DEMO_WEBHOOK_SECRET: env.PAYMENT_WEBHOOK_SECRET || "",
    },
  },
});
