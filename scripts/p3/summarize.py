"""Summarize scenario evidence directories into a Markdown table (P3-03/04).

usage: python scripts/p3/summarize.py <scenario-dir> [<scenario-dir> ...]

Every number comes from files the runner wrote: simulator.json (client view),
db-accounting.txt (database view), invariants.txt, docker-stats.csv,
queue-depth.csv and app-*-count.txt. Nothing is estimated.
"""
import csv, json, pathlib, re, statistics, sys


def db_value(text, key):
    m = re.search(r"^\s*" + re.escape(key) + r"\s*\|\s*(-?\d+)\s*$", text, re.M)
    return int(m.group(1)) if m else None


def db_pct(text, key):
    m = re.search(r"^\s*" + re.escape(key) + r"\s*\|\s*(\d+)\s*\|\s*([\d.]+)\s*\|\s*([\d.]+)\s*\|\s*([\d.]+)\s*\|\s*([\d.]+)", text, re.M)
    return tuple(float(x) for x in m.groups()[1:]) if m else None


def docker_max(path, suffix):
    vals = []
    with open(path, newline="") as f:
        for row in csv.reader(f):
            if len(row) >= 3 and row[1] == suffix:
                try:
                    vals.append(float(row[2].rstrip("%")))
                except ValueError:
                    pass
    if not vals:
        return None
    vals.sort()
    return statistics.median(vals), vals[-1]


def violations(text):
    v = 0
    for m in re.finditer(r"violations=(\d+)", text):
        v += int(m.group(1))
    # psql invariant tables: "<check> | <n>" rows under the P0/P1 headers
    for block in re.split(r"^== ", text, flags=re.M):
        if block.startswith("tests/sql/"):
            for line in block.splitlines():
                m = re.match(r"^\s*[A-Za-z].*\|\s*(\d+)\s*$", line)
                if m:
                    v += int(m.group(1))
    return v


def one(d):
    d = pathlib.Path(d)
    sim = json.loads((d / "simulator.json").read_text())
    db = (d / "db-accounting.txt").read_text()
    inv = (d / "invariants.txt").read_text()
    info = (d / "run-info.txt").read_text()
    flags = re.search(r"simulator flags: (.*)", info).group(1)
    fb = sim.get("failure_breakdown") or {}
    proj = re.search(r"project=(\S+)", info).group(1)
    api = docker_max(d / "docker-stats.csv", proj + "-api-1")
    pg = docker_max(d / "docker-stats.csv", proj + "-postgres-1")
    worker = docker_max(d / "docker-stats.csv", proj + "-worker-1")
    q = list(csv.DictReader(open(d / "queue-depth.csv")))
    qmax = max((int(r["due_unfinished_jobs"] or 0) for r in q), default=None)
    oldest = max((int(r["oldest_due_job_age_s"] or 0) for r in q), default=None)
    return {
        "run": d.name, "flags": flags,
        "requested": sim.get("requested_orders"), "created": sim.get("orders_created"), "paid": sim.get("paid_orders"),
        "ready": sim.get("ready_orders"), "offered": sim.get("offered_orders"), "assigned": sim.get("assignments"),
        "picked": sim.get("picked_up_orders"), "delivered": sim.get("delivered_orders"), "waiting": sim.get("waiting_orders"),
        "cancelled": sim.get("cancelled_orders"), "failed_ops": sim.get("failed_operations"),
        "failures": {k: v.get("total") for k, v in fb.items()},
        "canceled_at_shutdown": (sim.get("requests_canceled_at_shutdown") or {}).get("total"),
        "db_orders": db_value(db, "orders_total"), "db_delivered": db_value(db, "orders_delivered"),
        "db_queued": db_value(db, "orders_ready_unassigned_now (queued)"), "db_live_claims": db_value(db, "live_claims_now"),
        "db_capacity": db_value(db, "rider_capacity_total"), "db_over_capacity": db_value(db, "riders_over_capacity_now"),
        "db_offers_expired": db_value(db, "offers_expired"), "db_offers_declined": db_value(db, "offers_declined"),
        "ready_to_offer_ms": db_pct(db, "ready_to_first_offer_ms"), "ready_to_assign_ms": db_pct(db, "ready_to_assignment_ms"),
        "violations": violations(inv), "invariant_exit_ok": inv.count("exit=0"),
        "app_errors": int((d / "app-error-count.txt").read_text().strip() or 0),
        "api_cpu_med_max": api, "pg_cpu_med_max": pg, "worker_cpu_med_max": worker, "max_due_jobs": qmax, "max_oldest_due_s": oldest,
        "duration_s": round(sim.get("duration_seconds") or 0, 1),
    }


rows = [one(a) for a in sys.argv[1:]]
print(json.dumps(rows, indent=1))
