// Secret scan (F2-11; regression guard for the F1 finding where the
// Playwright JSON report serialized a webhook secret).
//   node scripts/secret-scan.mjs [dir ...]
// Default targets: dist/ (the shipped bundle), test-results/ and
// playwright-report/ (E2E outputs), and ../artifacts/frontend/ (evidence).
// It fails when any file contains:
//   - a value from .e2e/stack.env that is a secret (DB, JWT, webhook, admin)
//   - a known secret shape: whsec_ webhook secrets, private keys, provider
//     API keys, bearer JWTs, credentialed connection strings
// Compressed archives (trace.zip) cannot be inspected, so they are reported
// and must never be copied into the evidence directories.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, extname } from "node:path";

const SECRET_KEYS = ["POSTGRES_PASSWORD", "JWT_SIGNING_KEY", "PAYMENT_WEBHOOK_SECRET", "ADMIN_PASSWORD"];
const PATTERNS = [
  ["webhook secret", /whsec_[A-Za-z0-9_]{8,}/],
  ["private key", /-----BEGIN [A-Z ]*PRIVATE KEY-----/],
  ["Anthropic key", /sk-ant-[A-Za-z0-9_-]{10,}/],
  ["OpenAI-style key", /\bsk-[A-Za-z0-9]{32,}\b/],
  ["bearer JWT", /Bearer\s+eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}/],
  ["credentialed URL", /\b(postgres(?:ql)?|redis|amqp):\/\/[^\s:@/"']+:[^\s@/"']+@/],
];
const TEXT = new Set([".js", ".mjs", ".cjs", ".json", ".html", ".css", ".map", ".md", ".txt", ".log", ".yaml", ".yml", ".svg", ".xml", ".csv", ".env", ""]);

const env = existsSync(".e2e/stack.env")
  ? Object.fromEntries(readFileSync(".e2e/stack.env", "utf8").split(/\r?\n/).filter((l) => l.includes("=")).map((l) => [l.slice(0, l.indexOf("=")), l.slice(l.indexOf("=") + 1)]))
  : {};
const values = SECRET_KEYS.map((k) => [k, env[k]]).filter(([, v]) => v && v.length >= 8);

const targets = process.argv.slice(2).length ? process.argv.slice(2) : ["dist", "test-results", "playwright-report", "../artifacts/frontend"];
const findings = [];
let files = 0;
const archives = [];

function walk(p) {
  if (!existsSync(p)) return;
  const st = statSync(p);
  if (st.isDirectory()) {
    for (const f of readdirSync(p)) walk(join(p, f));
    return;
  }
  const ext = extname(p).toLowerCase();
  if (ext === ".zip") {
    archives.push(p);
    return;
  }
  if (!TEXT.has(ext) || st.size > 50 * 1024 * 1024) return;
  files += 1;
  const s = readFileSync(p, "utf8");
  for (const [k, v] of values) if (s.includes(v)) findings.push(`${p}: contains the value of ${k}`);
  for (const [name, re] of PATTERNS) if (re.test(s)) findings.push(`${p}: matches ${name}`);
}

for (const t of targets) walk(t);
console.log(`secret-scan: ${files} text files scanned in ${targets.join(", ")}; ${values.length} stack secret values checked`);
for (const a of archives) console.log(`secret-scan: archive not inspectable (keep out of evidence): ${a}`);
const evidenceArchives = archives.filter((a) => a.replace(/\\/g, "/").includes("artifacts/"));
if (findings.length || evidenceArchives.length) {
  for (const f of findings) console.error(`FAIL ${f}`);
  for (const a of evidenceArchives) console.error(`FAIL archive in evidence: ${a}`);
  process.exit(1);
}
console.log("secret-scan: no secrets found");
