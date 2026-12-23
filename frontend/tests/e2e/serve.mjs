// Starts the production build under `vite preview` for the E2E suite.
// The webhook secret is read here from .e2e/stack.env and handed only to the
// preview server process, so it never appears in the Playwright config (whose
// JSON report serializes webServer settings) or in any log.
import { readFileSync } from "node:fs";
import { spawn } from "node:child_process";

const env = Object.fromEntries(
  readFileSync(".e2e/stack.env", "utf8")
    .split(/\r?\n/)
    .filter((l) => l.includes("="))
    .map((l) => [l.slice(0, l.indexOf("=")), l.slice(l.indexOf("=") + 1)]),
);

const child = spawn("npx vite build && npx vite preview", {
  shell: true,
  stdio: "inherit",
  env: {
    ...process.env,
    TOMATO_BACKEND: `http://127.0.0.1:${env.API_PORT}`,
    TOMATO_DEMO_WEBHOOK_SECRET: env.PAYMENT_WEBHOOK_SECRET || "",
  },
});
child.on("exit", (code) => process.exit(code ?? 1));
for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => child.kill(sig));
