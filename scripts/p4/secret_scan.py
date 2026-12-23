"""Secret scan for batch evidence (same criteria as batch 7): the values of
JWT_SIGNING_KEY, PAYMENT_WEBHOOK_SECRET and POSTGRES_PASSWORD from
deploy/.env (never printed), JWT-shaped tokens, bearer JWTs, Anthropic key
prefixes, and long whsec_ values other than the public eval secret.
usage: python -I scripts/p4/secret_scan.py <root>...
"""
import pathlib
import re
import sys

env = {}
for line in pathlib.Path("deploy/.env").read_text(encoding="utf-8").splitlines():
    if "=" in line and not line.startswith("#"):
        k, v = line.split("=", 1)
        env[k.strip()] = v.strip()
names = ["JWT_SIGNING_KEY", "PAYMENT_WEBHOOK_SECRET", "POSTGRES_PASSWORD"]
values = [env[n] for n in names if env.get(n) and len(env[n]) >= 8 and env[n] != "whsec_aiopen_r2_test"]
pats = [re.compile(r"eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}"),
        re.compile(r"sk-ant-[A-Za-z0-9_-]{10,}"),
        re.compile(r"(?i)bearer\s+eyJ[A-Za-z0-9_-]{10,}"),
        re.compile(r"whsec_(?!aiopen_r2_test)[A-Za-z0-9_]{12,}")]
roots = sys.argv[1:]
print(f"== secret scan: values of {names} from deploy/.env (not printed), JWT-shaped tokens, bearer JWTs, Anthropic key prefix, long whsec_ values")
print(f"roots: {roots}")
files = hits = 0
for root in roots:
    p = pathlib.Path(root)
    for f in ([p] if p.is_file() else [x for x in p.rglob("*") if x.is_file()]):
        files += 1
        try:
            t = f.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        for i, v in enumerate(values):
            if v in t:
                hits += 1
                print(f"HIT {f}: value of {names[i] if i < len(names) else 'secret'}")
        for pat in pats:
            for m in pat.finditer(t):
                hits += 1
                print(f"HIT {f}: pattern {pat.pattern[:30]}... at offset {m.start()}")
print(f"files scanned: {files}")
print(f"hits: {hits}")
sys.exit(1 if hits else 0)
