"""Summarise psql invariant output: counts checks and violations in the
'check | violations' table only (population tables are context)."""
import re, sys
for path in sys.argv[1:]:
    checks, capture = [], False
    for l in open(path, encoding="utf-8").read().splitlines():
        if re.match(r"^\s*check\s+\|\s+violations", l):
            capture = True
            continue
        if capture:
            if l.startswith("-"):
                continue
            m = re.match(r"^\s*(.+?)\s+\|\s+(\d+)\s*$", l)
            if m:
                checks.append((m.group(1), int(m.group(2))))
            elif not l.strip() or l.startswith("=="):
                capture = False
    bad = [c for c in checks if c[1]]
    print(f"{path}: checks={len(checks)} violations={sum(c[1] for c in checks)} {bad if bad else ''}")
