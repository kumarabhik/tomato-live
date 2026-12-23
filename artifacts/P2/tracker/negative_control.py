"""Negative controls for the tracker tests: each mutation must make a test fail;
files are restored byte-for-byte afterwards."""
import hashlib, pathlib, subprocess, sys

M = [
    ("T1 inline script in the page", "internal/transport/http/web/track.html",
     '<script type="module" src="/track/app.mjs"></script>', '<script type="module" src="/track/app.mjs"></script>\n<script>var x=1</script>',
     ["go", "test", "-count=1", "-run", "TestTrackerPageReferencesOnlyServedAssets", "./internal/transport/http/"]),
    ("T2 token persisted in localStorage", "internal/transport/http/web/app.mjs",
     "  session = s;\n", "  session = s;\n  localStorage.setItem('t', token);\n",
     ["go", "test", "-count=1", "-run", "TestTrackerScriptsKeepTokenInMemoryAndNeverRenderHTML", "./internal/transport/http/"]),
    ("T3 CSP allows inline scripts", "internal/transport/http/tracker.go",
     "script-src 'self';", "script-src 'self' 'unsafe-inline';",
     ["go", "test", "-count=1", "-run", "TestTrackerPageAndAssetsServedWithStrictCSP", "./internal/transport/http/"]),
    ("T4 asset allowlist bypassed", "internal/transport/http/tracker.go",
     "if !ok || path.Base(name) != name {", "if ct == \"\" { ct = \"text/plain\" }\n\tif path.Base(name) != name {",
     ["go", "test", "-count=1", "-run", "TestTrackerAssetAllowlist", "./internal/transport/http/"]),
    ("T5 older order_status overwrites newer", "internal/transport/http/web/state.mjs",
     "if (!Number.isFinite(v) || v <= s.version) {", "if (!Number.isFinite(v)) {",
     ["node", "--test", "tests/web/tracker.test.mjs"]),
    ("T6 stale frame keeps the old ETA", "internal/transport/http/web/state.mjs",
     'return logged({ ...s, eta: null, stale: d }, frame.event, d.reason || "stale", now);',
     'return logged({ ...s, stale: d }, frame.event, d.reason || "stale", now);',
     ["node", "--test", "tests/web/tracker.test.mjs"]),
    ("T7 reconnect after token expiry", "internal/transport/http/web/state.mjs",
     'const FINAL_END = new Set(["AUTHORIZATION_REVOKED", "LIFETIME_OR_TOKEN_EXPIRY"]);',
     'const FINAL_END = new Set(["AUTHORIZATION_REVOKED"]);',
     ["node", "--test", "tests/web/tracker.test.mjs"]),
    ("T8 parser mishandles CRLF split across chunks", "internal/transport/http/web/sse.mjs",
     'if (sawCR) { sawCR = false; start = k + 1; continue; } // "\\r\\n"',
     'if (false) { sawCR = false; start = k + 1; continue; }',
     ["node", "--test", "tests/web/tracker.test.mjs"]),
]
det = 0
for name, path, old, new, cmd in M:
    p = pathlib.Path(path); orig = p.read_bytes(); txt = orig.decode("utf-8")
    try:
        if txt.count(old) != 1:
            print(f"{name}: MUTATION NOT APPLIED ({txt.count(old)})"); continue
        p.write_bytes(txt.replace(old, new, 1).encode("utf-8"))
        r = subprocess.run(cmd, capture_output=True, text=True)
        ok = r.returncode != 0
        det += ok
        print(f"{name}: {'DETECTED' if ok else 'NOT DETECTED'}")
    finally:
        p.write_bytes(orig)
        assert hashlib.sha256(p.read_bytes()).digest() == hashlib.sha256(orig).digest()
print(f"\nnegative control: {det}/{len(M)} detected")
sys.exit(0 if det == len(M) else 1)
