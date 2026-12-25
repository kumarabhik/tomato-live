"""Leakage-free chronological snapshots of LaDe-D (ML-03; research only).

Not part of the service. Reuses the batch-9 parsing (`lade_residual_eta`).

A *snapshot* is one package at the moment its courier accepts it
(t = accept_time). Every feature is computable from information available
at t:

  dist_m             straight-line metres from the accept GPS fix to the stop
  hour, dow_proxy    accept hour; day index (ds order) for drift checks only
  aoi_type           stop area type (static)
  prior_accepts      packages this courier accepted STRICTLY before t that day
  batch_size         packages this courier accepted at exactly t (incl. this)
  outstanding        packages accepted strictly before t, not delivered
                     strictly before t (a delivery at t is not yet known)
  route_dist_m,      greedy nearest-neighbour tour from the accept fix over
  stops_before       the outstanding + same-batch stops; distance until this
                     stop and stops visited before it. Uses coordinates only,
                     never another package's delivery order or time.

Label: delivery_time - accept_time (minutes). Filters are those of batch 9
so its test rows are reproduced exactly (the duration filter uses the label;
it removes 58 rows and is recorded, not hidden).

Split: by whole days (ds), chronological, disjoint:
  test  = ds >= 0905 (the batch-9 test days, so earlier results are matched)
  valid = the last VALID_DAYS days before test
  train = everything earlier
History-derived statistics (e.g. courier speed) may only use rows whose
delivery_time is strictly before the first minute of the evaluated split.

Usage: python -I scripts/research/lade_prep.py <delivery_jl.csv> <out_dir>
Writes snapshots_{train,valid,test}.csv and manifest.json into out_dir
(keep out_dir outside the repository: the data is not redistributed).
"""
import csv, hashlib, json, math, os, sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lade_residual_eta import hav, minutes  # batch-9 helpers, unchanged

TEST_FROM_DS = "0905"
VALID_DAYS = 25
FEATURES = ["dist_m", "hour", "aoi_type", "prior_accepts", "batch_size", "outstanding", "route_dist_m", "stops_before"]
COLUMNS = ["order_id", "courier", "ds", "day_idx", "accept_min", "delivery_min", "y_min",
           "lat", "lng", "acc_lat", "acc_lng"] + FEATURES


def parse(path):
    """Rows that pass the batch-9 filters, plus drop counts."""
    rows, dropped = [], defaultdict(int)
    with open(path, newline="", encoding="utf-8") as f:
        for r in csv.DictReader(f):
            try:
                a, dl = minutes(r["accept_time"]), minutes(r["delivery_time"])
                alat, alng = float(r["accept_gps_lat"]), float(r["accept_gps_lng"])
                lat, lng = float(r["lat"]), float(r["lng"])
                dist = hav(alat, alng, lat, lng)
            except (ValueError, KeyError):
                dropped["unparseable"] += 1
                continue
            y = dl - a
            if y <= 0 or y > 24 * 60:
                dropped["duration_out_of_range"] += 1
                continue
            if not math.isfinite(dist):
                dropped["gps_missing"] += 1
                continue
            if dist > 50000:
                dropped["gps_far"] += 1
                continue
            rows.append(dict(order_id=r["order_id"], courier=r["courier_id"], ds=r["ds"], accept_min=a,
                             delivery_min=dl, y_min=float(y), lat=lat, lng=lng, acc_lat=alat, acc_lng=alng,
                             dist_m=dist, hour=(a % 1440) // 60, aoi_type=int(r["aoi_type"] or -1)))
    return rows, dict(dropped)


def nn_route(start, stops, target):
    """Greedy nearest-neighbour tour from start; returns (metres until target, stops before it)."""
    pos, left, walked, before = start, list(stops), 0.0, 0
    while left:
        j = min(range(len(left)), key=lambda k: (hav(pos[0], pos[1], left[k][1], left[k][2]), left[k][0]))
        sid, lat, lng = left.pop(j)
        walked += hav(pos[0], pos[1], lat, lng)
        if sid == target:
            return walked, before
        before += 1
        pos = (lat, lng)
    raise ValueError("target not among stops")


def add_features(rows):
    """Prediction-time features; each row only sees its courier-day up to its own accept time."""
    days = sorted({r["ds"] for r in rows})
    di = {d: i for i, d in enumerate(days)}
    by = defaultdict(list)
    for r in rows:
        r["day_idx"] = di[r["ds"]]
        by[(r["courier"], r["ds"])].append(r)
    for grp in by.values():
        for r in grp:
            t = r["accept_min"]
            earlier = [o for o in grp if o["accept_min"] < t]
            batch = [o for o in grp if o["accept_min"] == t]
            outst = [o for o in earlier if not o["delivery_min"] < t]
            r["prior_accepts"] = len(earlier)
            r["batch_size"] = len(batch)
            r["outstanding"] = len(outst)
            stops = [(o["order_id"], o["lat"], o["lng"]) for o in outst + batch]
            r["route_dist_m"], r["stops_before"] = nn_route((r["acc_lat"], r["acc_lng"]), stops, r["order_id"])
    return rows


def split(rows, test_from=TEST_FROM_DS, valid_days=VALID_DAYS):
    days = sorted({r["ds"] for r in rows})
    pre = [d for d in days if d < test_from]
    vset = set(pre[-valid_days:]) if valid_days else set()
    out = {"train": [], "valid": [], "test": []}
    for r in rows:
        k = "test" if r["ds"] >= test_from else ("valid" if r["ds"] in vset else "train")
        out[k].append(r)
    return out


def boundary_min(rows):
    """First minute of the earliest day in rows (history must end strictly before it)."""
    return min(r["accept_min"] - r["accept_min"] % 1440 for r in rows)


def history(rows, before_min):
    """Rows whose outcome (delivery) was known strictly before `before_min`."""
    return [r for r in rows if r["delivery_min"] < before_min]


def write(out_dir, parts, dropped, source):
    os.makedirs(out_dir, exist_ok=True)
    man = dict(source=os.path.basename(source), source_sha256=sha256(source), dropped=dropped,
               test_from_ds=TEST_FROM_DS, valid_days=VALID_DAYS, features=FEATURES,
               label="delivery_time - accept_time (minutes)", splits={})
    for k, rs in parts.items():
        p = os.path.join(out_dir, f"snapshots_{k}.csv")
        rs = sorted(rs, key=lambda r: (r["accept_min"], r["order_id"]))
        with open(p, "w", newline="", encoding="utf-8") as f:
            w = csv.DictWriter(f, fieldnames=COLUMNS, extrasaction="ignore", lineterminator="\n")
            w.writeheader()
            for r in rs:
                w.writerow({c: (round(r[c], 3) if isinstance(r[c], float) else r[c]) for c in COLUMNS})
        man["splits"][k] = dict(rows=len(rs), ds_first=min((r["ds"] for r in rs), default=None),
                                ds_last=max((r["ds"] for r in rs), default=None),
                                days=len({r["ds"] for r in rs}), sha256=sha256(p))
    with open(os.path.join(out_dir, "manifest.json"), "w", encoding="utf-8") as f:
        json.dump(man, f, indent=2)
    return man


def sha256(p):
    h = hashlib.sha256()
    with open(p, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def build(path):
    rows, dropped = parse(path)
    return split(add_features(rows)), dropped


if __name__ == "__main__":
    parts, dropped = build(sys.argv[1])
    print(json.dumps(write(sys.argv[2], parts, dropped, sys.argv[1]), indent=2))
