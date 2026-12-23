"""Summarize the P4-04 A/B suite into one markdown table and a JSON file.

usage: python -I scripts/p4/summarize_ab.py <ab-dir>

Reads, per run directory: ab-metrics.json (database-side, scripts/p4/
ab_metrics.sql), simulator.json (client-side), invariants.txt and flags.txt.
Prints the numbers only; it does not judge "better" or "worse". Differences
are reported as on minus off.
"""
import json
import os
import re
import sys

root = sys.argv[1]
PAIRS = [("a-s1-off", "a-s1-on"), ("a-s2-off", "a-s2-on"), ("c-s1-off", "c-s1-on"), ("b-s1-off", "b-s1-both")]


def load(run):
    d = os.path.join(root, run)
    r = {"run": run}
    try:
        r["db"] = json.load(open(os.path.join(d, "ab-metrics.json"), encoding="utf-8"))
    except Exception as e:  # noqa: BLE001 - reported, never guessed
        r["db_error"] = str(e)
    try:
        r["sim"] = json.load(open(os.path.join(d, "simulator.json"), encoding="utf-8"))
    except Exception as e:  # noqa: BLE001
        r["sim_error"] = str(e)
    try:
        inv = open(os.path.join(d, "invariants.txt"), encoding="utf-8", errors="replace").read()
        bad = []
        for line in inv.splitlines():
            cols = [c.strip() for c in line.split("|")]
            if len(cols) == 2 and re.fullmatch(r"\d+", cols[1]) and cols[1] != "0":
                bad.append(line.strip())
            elif re.search(r"\bFAIL\b|violations=[1-9]|^exit=[1-9]", line):
                bad.append(line.strip())
        r["invariant_violation_lines"] = bad
    except FileNotFoundError:
        r["invariant_violation_lines"] = None
    try:
        r["flags"] = open(os.path.join(d, "flags.txt"), encoding="utf-8").read().strip()
    except FileNotFoundError:
        r["flags"] = None
    return r


def g(r, *path):
    v = r
    for p in path:
        if not isinstance(v, dict) or p not in v:
            return None
        v = v[p]
    return v


ROWS = [
    ("orders created", ("db", "orders_created")),
    ("orders assigned", ("db", "orders_assigned")),
    ("orders delivered", ("db", "orders_delivered")),
    ("completion rate", ("db", "completion_rate")),
    ("throughput (delivered/min, DB span)", ("db", "throughput_delivered_per_min")),
    ("ready→first offer p50 s", ("db", "ready_to_first_offer_s", "p50")),
    ("ready→first offer p95 s", ("db", "ready_to_first_offer_s", "p95")),
    ("ready→first offer p99 s", ("db", "ready_to_first_offer_s", "p99")),
    ("ready→assignment p50 s", ("db", "ready_to_assignment_s", "p50")),
    ("ready→assignment p95 s", ("db", "ready_to_assignment_s", "p95")),
    ("ready→assignment p99 s", ("db", "ready_to_assignment_s", "p99")),
    ("ready→assignment max s", ("db", "ready_to_assignment_s", "max")),
    ("assigned pickup distance mean m", ("db", "assigned_pickup_distance_m", "mean")),
    ("assigned pickup distance p95 m", ("db", "assigned_pickup_distance_m", "p95")),
    ("offers per assigned order", ("db", "offers_per_assigned_order")),
    ("assignments to a rider already carrying", ("db", "assignments_to_rider_already_carrying")),
    ("accepted offers reordered by surge", ("db", "accepted_offers_surge_reordered")),
    ("riders used", ("db", "rider_utilization", "riders_used")),
    ("assignments per rider sd", ("db", "rider_utilization", "assignments_sd")),
    ("assignments per rider max", ("db", "rider_utilization", "assignments_max")),
    ("Gini (assignments/rider)", ("db", "rider_utilization", "gini")),
    ("Jain index", ("db", "rider_utilization", "jain_index")),
    ("sim waiting orders at end", ("sim", "waiting_orders")),
    ("sim failed operations", ("sim", "failed_operations")),
    ("sim time until all eligible delivered s", ("sim", "time_until_all_eligible_delivered_seconds")),
    ("sim offer poll p95 ms", ("sim", "endpoints", "GET /api/riders/{id}/offers", "latency_ms", "p95")),
    ("sim offer poll p99 ms", ("sim", "endpoints", "GET /api/riders/{id}/offers", "latency_ms", "p99")),
    ("sim location p95 ms", ("sim", "endpoints", "POST /api/riders/{id}/location", "latency_ms", "p95")),
    ("sim location p99 ms", ("sim", "endpoints", "POST /api/riders/{id}/location", "latency_ms", "p99")),
    ("sim HTTP 429 responses", None),
]


def count429(r):
    eps = g(r, "sim", "endpoints") or {}
    return sum(int(v.get("statuses", {}).get("429", 0)) for v in eps.values())


def fmt(v):
    if v is None:
        return "n/a"
    if isinstance(v, float):
        return f"{v:.3f}".rstrip("0").rstrip(".")
    return str(v)


out = {"pairs": []}
md = []
for off, on in PAIRS:
    a, b = load(off), load(on)
    if "db" not in a and "sim" not in a:
        continue
    out["pairs"].append({"off": a, "on": b})
    md.append(f"\n### {off} vs {on}\n")
    md.append(f"- {off}: {a.get('flags')}; invariant violation lines: {a.get('invariant_violation_lines')}")
    md.append(f"- {on}: {b.get('flags')}; invariant violation lines: {b.get('invariant_violation_lines')}\n")
    md.append(f"| metric | {off} | {on} | on − off |")
    md.append("|---|---|---|---|")
    for label, path in ROWS:
        va, vb = (count429(a), count429(b)) if path is None else (g(a, *path), g(b, *path))
        d = None
        if isinstance(va, (int, float)) and isinstance(vb, (int, float)) and not isinstance(va, bool):
            d = round(vb - va, 3)
        md.append(f"| {label} | {fmt(va)} | {fmt(vb)} | {fmt(d)} |")

open(os.path.join(root, "summary.json"), "w", encoding="utf-8", newline="\n").write(json.dumps(out, indent=1, default=str))
open(os.path.join(root, "SUMMARY.md"), "w", encoding="utf-8", newline="\n").write(
    "# P4-04 A/B summary (generated by scripts/p4/summarize_ab.py; numbers only)\n" + "\n".join(md) + "\n")
sys.stdout.reconfigure(encoding="utf-8")
print("\n".join(md))
