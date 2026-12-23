// Lists the license of every direct dependency (from the installed package
// metadata) and fails if any is not on the allowlist. Run: npm run lint:licenses
import { readFileSync } from "node:fs";

const ALLOW = new Set(["MIT", "ISC", "BSD-3-Clause", "BSD-2-Clause", "Apache-2.0", "OFL-1.1"]);
const pkg = JSON.parse(readFileSync("package.json", "utf8"));
const rows = [];
let bad = 0;
for (const [kind, deps] of [["runtime", pkg.dependencies], ["dev", pkg.devDependencies]]) {
  for (const name of Object.keys(deps || {})) {
    const meta = JSON.parse(readFileSync(`node_modules/${name}/package.json`, "utf8"));
    const lic = typeof meta.license === "string" ? meta.license : meta.license?.type || "UNKNOWN";
    const ok = ALLOW.has(lic);
    if (!ok) bad += 1;
    rows.push(`${ok ? "ok  " : "FAIL"} ${kind.padEnd(7)} ${name}@${meta.version} ${lic}`);
  }
}
console.log(rows.join("\n"));
if (bad) {
  console.error(`${bad} dependency license(s) not on the allowlist`);
  process.exit(1);
}
