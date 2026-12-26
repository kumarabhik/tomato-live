"""FINAL-08 publication safety scan of a git ref (every reachable blob and commit message).

Never prints a secret value: exact-value matches are reported by (file, key name) only;
pattern matches by path; emails are masked.

usage: python -I pubscan_final.py <repo> <ref> <secret_env_file>...
"""
import collections, re, subprocess, sys

repo, ref, envs = sys.argv[1], sys.argv[2], sys.argv[3:]
SECRET_KEY = re.compile(r"(PASSWORD|SECRET|_KEY|TOKEN)$")
PUBLIC_VALUES = {"whsec_aiopen_r2_test", "tomato", "true", "false", ""}  # documented / non-secret


def git(*a, inp=None):
    return subprocess.run(["git", "-C", repo, *a], input=inp, capture_output=True, check=True).stdout


values = {}
for f in envs:
    try:
        for line in open(f, encoding="utf-8", errors="ignore"):
            if "=" in line and not line.lstrip().startswith("#"):
                k, v = line.rstrip("\n").split("=", 1)
                v = v.strip().strip('"').strip("'")
                if SECRET_KEY.search(k.strip()) and v not in PUBLIC_VALUES and len(v) >= 8:
                    values[v] = f"{f.replace(chr(92), '/').split('/')[-2]}/{f.replace(chr(92), '/').split('/')[-1]}:{k.strip()}"
    except FileNotFoundError:
        print(f"(missing env file skipped: {f.replace(chr(92), '/').split('/')[-1]})")

PATTERNS = {
    "jwt": re.compile(rb"eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}"),
    "bearer_jwt": re.compile(rb"(?i)bearer\s+eyJ[A-Za-z0-9_-]{10,}"),
    "whsec_non_test": re.compile(rb"whsec_(?!aiopen_r2_test)[A-Za-z0-9]{16,}"),
    "anthropic_key": re.compile(rb"sk-ant-[A-Za-z0-9_-]{20,}"),
    "groq_key": re.compile(rb"gsk_[A-Za-z0-9]{20,}"),
    "credentialed_url": re.compile(rb"[a-z]+://[A-Za-z0-9_.-]+:[^@\s/'\"<>{}$]{6,}@"),
    "private_windows_path": re.compile(rb"(?i)[a-z]:[\\/]+users[\\/]+kuma[r]"),
    "private_posix_path": re.compile(rb"(?i)/c/users/kuma[r]/|/home/kuma[r]/"),
    "lade_raw_header": re.compile(rb"accept_gps_lng," rb"accept_gps_lat,delivery_time"),  # split so this file does not match itself
}
EMAIL = re.compile(rb"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}")
WEIGHT_EXT = (".lgb.txt", ".pkl", ".joblib", ".onnx", ".pt", ".npz", ".parquet")

objs = git("rev-list", "--objects", ref).decode().splitlines()
paths = collections.defaultdict(set)
for line in objs:
    sha, _, p = line.partition(" ")
    if p:
        paths[sha].add(p)
batch = git("cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize)", inp="\n".join(paths).encode()).decode().split("\n")
blobs = [l.split()[0] for l in batch if l and l.split()[1] == "blob"]
data = git("cat-file", "--batch", inp="\n".join(blobs).encode())

hits = collections.defaultdict(set)
exact = collections.defaultdict(set)
emails = collections.Counter()
weights, rawcsv = set(), set()
i = 0
for sha in blobs:
    nl = data.index(b"\n", i)
    size = int(data[i:nl].split()[2])
    body = data[nl + 1: nl + 1 + size]
    i = nl + 1 + size + 1
    ps = sorted(paths[sha])
    for name, rx in PATTERNS.items():
        if rx.search(body):
            hits[name].update(ps)
    for v, label in values.items():
        if v.encode() in body:
            exact[label].update(ps)
    for m in EMAIL.findall(body):
        emails[m.split(b"@")[1].decode(errors="ignore").lower()] += 1
    for p in ps:
        if p.endswith(WEIGHT_EXT):
            weights.add(p)
        if p.endswith(".csv") and PATTERNS["lade_raw_header"].search(body[:400]):
            rawcsv.add(p)

msgs = git("log", "--format=%H%x00%an%x00%ae%x00%B%x01", ref).decode(errors="ignore").split("\x01")
msg_hits = collections.Counter()
authors = collections.Counter()
for m in msgs:
    parts = m.strip("\n").split("\x00")
    if len(parts) < 4:
        continue
    authors[parts[2].split("@")[-1].lower()] += 1
    for v, label in values.items():
        if v in parts[3]:
            msg_hits[label] += 1
    for name, rx in PATTERNS.items():
        if rx.search(parts[3].encode()):
            msg_hits[name] += 1

print(f"scope: {ref} ({git('rev-parse', '--short', ref).decode().strip()}); commits: {len([m for m in msgs if m.strip()])}; blobs: {len(blobs)}")
print(f"exact-value check: {len(values)} values from {len(envs)} local secret files (key names only): {sorted(set(values.values()))}")
print(f"exact-value hits in blobs: {sum(len(v) for v in exact.values())} {dict((k, sorted(v)) for k, v in exact.items())}")
print(f"commit-message hits: {dict(msg_hits)}")
for name in PATTERNS:
    ps = sorted(hits.get(name, ()))
    print(f"pattern {name}: {len(ps)} path(s)" + ("".join(f"\n    {x}" for x in ps) if ps else ""))
print(f"model-weight-like files: {sorted(weights)}")
print(f"LaDe raw-data CSV blobs: {sorted(rawcsv)}")
print(f"email domains in blobs (masked, counts): {dict(emails.most_common(12))}")
print(f"commit author email domains (counts): {dict(authors)}")
