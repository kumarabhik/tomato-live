"""AI batch 2 secret and path scan. Scans (a) every file tracked at HEAD,
(b) every file under artifacts/ai/batch-02 (tracked or not) and (c) the built
frontend bundle frontend/dist, for: the values of JWT_SIGNING_KEY,
PAYMENT_WEBHOOK_SECRET and POSTGRES_PASSWORD from <main>/deploy/.env and of
GROQ_API_KEY/ANTHROPIC_API_KEY from <worktree>/deploy/ai.env if present
(values never printed), Groq key prefixes (gsk_ other than the two named test
canaries and the config-test literal gsk_test), Anthropic key prefixes,
JWT-shaped tokens, bearer JWTs, long whsec_ values other than the public eval
secret, and absolute home-directory paths in batch-2 evidence.
usage: python -I secret_scan.py <main_checkout> <worktree>"""
import pathlib, re, subprocess, sys

main, wt = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])

def env_values(p, names):
    out = {}
    if p.exists():
        for line in p.read_text(encoding="utf-8").splitlines():
            if "=" in line and not line.lstrip().startswith("#"):
                k, v = line.split("=", 1)
                if k.strip() in names and len(v.strip()) >= 8 and v.strip() != "whsec_aiopen_r2_test":
                    out[k.strip()] = v.strip()
    return out

vals = env_values(main / "deploy/.env", {"JWT_SIGNING_KEY", "PAYMENT_WEBHOOK_SECRET", "POSTGRES_PASSWORD"})
vals.update(env_values(wt / "deploy/ai.env", {"GROQ_API_KEY", "ANTHROPIC_API_KEY"}))
CANARIES = ("gsk_canary_not_a_real_key_0123456789abcd", "gsk_test_canary_not_a_real_key_0123456789", "gsk_integration_canary_not_real_000000000")
pats = {
    "groq key": re.compile(r"gsk_[A-Za-z0-9_]{8,}"),
    "anthropic key": re.compile(r"sk-ant-[A-Za-z0-9_-]{10,}"),
    "jwt": re.compile(r"eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}"),
    "bearer jwt": re.compile(r"(?i)bearer\s+eyJ[A-Za-z0-9_-]{10,}"),
    "whsec": re.compile(r"whsec_(?!aiopen_r2_test)[A-Za-z0-9_]{12,}"),
}
_h = pathlib.Path.home()
home = re.compile("(?i)(" + "|".join(re.escape(x) for x in {str(_h), _h.as_posix(), "/" + _h.as_posix().replace(":", "", 1), _h.name}) + ")")
# Known, reviewed fixtures (same as earlier batches): the frontend secret-guard
# test deliberately contains fake secret shapes. The support minimizer test
# uses a synthetic, unsigned token (header {"alg":"HS256"}, payload
# {"sub":"1"}, signature "sig") to prove it is masked.
ALLOW = {("internal/application/support/support_test.go", "bearer jwt"), ("frontend/src/test/secretGuard.test.js", "jwt"), ("frontend/src/test/secretGuard.test.js", "bearer jwt"),
         ("frontend/src/test/secretGuard.test.js", "whsec"), ("artifacts/frontend/F3/security/secret-scan-tracked.txt", "whsec")}

tracked = subprocess.run(["git", "ls-files", "-z"], cwd=wt, capture_output=True).stdout.decode().split("\0")
files = {f for f in tracked if f}
for sub in ("artifacts/ai/batch-02", "frontend/dist"):
    for p in (wt / sub).rglob("*"):
        if p.is_file():
            files.add(p.relative_to(wt).as_posix())
hits, allowed = [], 0
for rel in sorted(files):
    p = wt / rel
    try:
        text = p.read_bytes().decode("utf-8", errors="replace")
    except OSError:
        continue
    for name, v in vals.items():
        if v in text:
            hits.append(f"{rel}: value of {name}")
    for name, pat in pats.items():
        ms = [m.group(0) for m in pat.finditer(text)]
        if name == "groq key":
            ms = [m for m in ms if not m.startswith(CANARIES) and m != "gsk_test"]
        if ms:
            if (rel, name) in ALLOW:
                allowed += 1
            else:
                hits.append(f"{rel}: {name} x{len(ms)}")
    if rel.startswith("artifacts/ai/batch-02/") and home.search(text):
        hits.append(f"{rel}: absolute home path or user name")
print(f"values checked (names only): {sorted(vals)}")
print(f"files scanned: {len(files)} (tracked at HEAD + artifacts/ai/batch-02 + frontend/dist)")
print(f"allowlisted fixture hits: {allowed}")
for h in hits:
    print("HIT", h)
print(f"hits: {len(hits)}")
sys.exit(1 if hits else 0)
