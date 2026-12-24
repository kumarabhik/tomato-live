// Regression guard for the F1 leak: the Playwright JSON reporter serializes
// the config (including webServer.env), so the config must never carry a
// secret or read the stack env; tests/e2e/serve.mjs hands secrets only to the
// preview server process. Also checks the scanner flags known secret shapes.
import { describe, it, expect } from "vitest";
import { readFileSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { execFileSync } from "node:child_process";

describe("secret handling in the test tooling", () => {
  it("keeps secrets out of playwright.config.js", () => {
    const cfg = readFileSync("playwright.config.js", "utf8");
    expect(cfg).not.toMatch(/stack\.env|SECRET|PASSWORD|whsec_|JWT_SIGNING_KEY/);
    expect(cfg).not.toMatch(/env\s*:/); // no webServer.env block at all
  });

  it("the secret scanner fails on a leaked webhook secret or bearer JWT and passes clean files", () => {
    const dir = mkdtempSync(join(tmpdir(), "tl-scan-"));
    writeFileSync(join(dir, "clean.json"), JSON.stringify({ ok: true, note: "Authorization: Bearer <redacted>" }));
    expect(() => execFileSync("node", ["scripts/secret-scan.mjs", dir], { stdio: "pipe" })).not.toThrow();
    writeFileSync(join(dir, "report.json"), JSON.stringify({ webServer: { env: { TOMATO_DEMO_WEBHOOK_SECRET: "whsec_fe_0123456789abcdef" } } }));
    expect(() => execFileSync("node", ["scripts/secret-scan.mjs", dir], { stdio: "pipe" })).toThrow();
    writeFileSync(join(dir, "report.json"), "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ4eHh4eHh4In0.c2lnbmF0dXJlc2ln");
    expect(() => execFileSync("node", ["scripts/secret-scan.mjs", dir], { stdio: "pipe" })).toThrow();
  });
});
