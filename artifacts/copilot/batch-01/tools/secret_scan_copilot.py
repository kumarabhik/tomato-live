"""Secret scan for copilot batch 01: the p4 criteria (values of
JWT_SIGNING_KEY, PAYMENT_WEBHOOK_SECRET, POSTGRES_PASSWORD; JWT-shaped tokens;
bearer JWTs; Anthropic key prefix; long whsec_ values other than the public
eval secret) plus the value of GROQ_API_KEY and the GroqCloud gsk_ key
prefix. Values are read from <env_file> and never printed. The integration
test's fake key canary is the only allowlisted gsk_ string.
usage: python -I secret_scan_copilot.py <env_file> <root>...
"""
import pathlib
import re
import sys

env = {}
for line in pathlib.Path(sys.argv[1]).read_text(encoding="utf-8").splitlines():
    if "=" in line and not line.startswith("#"):
        k, v = line.split("=", 1)
        env[k.strip()] = v.strip().strip('"').strip("'")
names = ["JWT_SIGNING_KEY", "PAYMENT_WEBHOOK_SECRET", "POSTGRES_PASSWORD", "GROQ_API_KEY"]
values = [(n, env[n]) for n in names if env.get(n) and len(env[n]) >= 8 and env[n] != "whsec_aiopen_r2_test"]
CANARY = "gsk_integration_canary_not_real_000000000"
pats = [re.compile(r"eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}"),
        re.compile(r"sk-ant-[A-Za-z0-9_-]{10,}"),
        re.compile(r"(?i)bearer\s+eyJ[A-Za-z0-9_-]{10,}"),
        re.compile(r"whsec_(?!aiopen_r2_test)[A-Za-z0-9_]{12,}"),
        re.compile(r"gsk_[A-Za-z0-9]{20,}")]
print(f"== secret scan: values of {[n for n, _ in values]} (present in env file; not printed), JWT/bearer/sk-ant-/whsec_/gsk_ patterns")
print(f"roots: {sys.argv[2:]}")
files = hits = 0
for root in sys.argv[2:]:
    p = pathlib.Path(root)
    for f in ([p] if p.is_file() else [x for x in p.rglob("*") if x.is_file() and "node_modules" not in x.parts]):
        files += 1
        try:
            t = f.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        for n, v in values:
            if v in t:
                hits += 1
                print(f"HIT {f}: value of {n}")
        for pat in pats:
            for m in pat.finditer(t):
                if m.group(0).startswith(CANARY[:len(m.group(0))]) and CANARY.startswith(m.group(0)):
                    continue
                hits += 1
                print(f"HIT {f}: pattern {pat.pattern[:24]}... at offset {m.start()}")
print(f"files scanned: {files}")
print(f"hits: {hits}")
sys.exit(1 if hits else 0)
