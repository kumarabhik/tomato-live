"""Offline residual-ETA experiment on LaDe-D (batch 9, research only).

Not part of the service. Uses only features known at prediction time
(the courier accepts the package): straight-line distance from the accept
GPS fix to the stop, accept hour, AOI type, and how many packages the same
courier had already accepted earlier that day. The target is
delivery_time - accept_time in minutes. Split is temporal by `ds`.

Models compared on the held-out latest days:
  B0  global median duration (no features)
  B1  deterministic: fitted constant + distance / fitted speed (train only)
  R1  B1 + binned-median residual table (hour x distance bin x queue bin)
  R2  B1 + HistGradientBoosting residual (sklearn, offline only)

Usage: python -I scripts/research/lade_residual_eta.py <delivery_xx.csv> <out_dir>
"""
import csv, json, math, sys
from collections import defaultdict
import numpy as np

SEED = 20261223


def hav(lat1, lng1, lat2, lng2):
    r = 6371000.0
    p1, p2 = math.radians(lat1), math.radians(lat2)
    dp, dl = p2 - p1, math.radians(lng2 - lng1)
    a = math.sin(dp / 2) ** 2 + math.cos(p1) * math.cos(p2) * math.sin(dl / 2) ** 2
    return 2 * r * math.asin(math.sqrt(a))


def minutes(mmdd_hhmm):  # "09-25 08:08:00" -> minutes from Jan 1 (no year; same year assumed)
    md, hms = mmdd_hhmm.split(" ")
    m, d = int(md[:2]), int(md[3:])
    hh, mm, _ = hms.split(":")
    doy = sum([31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][: m - 1]) + d
    return doy * 1440 + int(hh) * 60 + int(mm)


def load(path):
    rows, dropped = [], defaultdict(int)
    with open(path, newline="") as f:
        for r in csv.DictReader(f):
            try:
                a, dl = minutes(r["accept_time"]), minutes(r["delivery_time"])
                dist = hav(float(r["accept_gps_lat"]), float(r["accept_gps_lng"]), float(r["lat"]), float(r["lng"]))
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
            rows.append(dict(ds=r["ds"], courier=r["courier_id"], accept=a, y=float(y), dist=dist,
                             hour=(a % 1440) // 60, aoi=int(r["aoi_type"] or -1)))
    # queue: packages this courier accepted earlier the same day (prediction-time info)
    by = defaultdict(list)
    for i, r in enumerate(rows):
        by[(r["courier"], r["ds"])].append(i)
    for idx in by.values():
        idx.sort(key=lambda i: rows[i]["accept"])
        for k, i in enumerate(idx):
            rows[i]["queue"] = k
    return rows, dict(dropped)


def metrics(y, p):
    e = np.abs(y - p)
    return dict(n=int(len(y)), mae=round(float(e.mean()), 2), median_ae=round(float(np.median(e)), 2),
                p90_ae=round(float(np.percentile(e, 90)), 2), p95_ae=round(float(np.percentile(e, 95)), 2),
                bias=round(float((p - y).mean()), 2))


def main(path, out):
    rows, dropped = load(path)
    days = sorted({r["ds"] for r in rows})
    cut = days[int(len(days) * 0.7)]
    tr = [r for r in rows if r["ds"] < cut]
    te = [r for r in rows if r["ds"] >= cut]
    f = lambda rs, k: np.array([r[k] for r in rs], dtype=float)
    ytr, yte, dtr, dte = f(tr, "y"), f(te, "y"), f(tr, "dist"), f(te, "dist")

    res = {}
    res["B0_global_median"] = metrics(yte, np.full_like(yte, np.median(ytr)))
    A = np.vstack([np.ones_like(dtr), dtr]).T
    coef, *_ = np.linalg.lstsq(A, ytr, rcond=None)  # y ~ c0 + c1 * dist
    b1 = lambda d: coef[0] + coef[1] * d
    res["B1_deterministic"] = metrics(yte, b1(dte))

    def key(r):
        return (r["hour"], min(int(r["dist"] // 1000), 10), min(r["queue"] // 10, 6))
    resid = defaultdict(list)
    for r, y in zip(tr, ytr):
        resid[key(r)].append(y - b1(r["dist"]))
    table = {k: float(np.median(v)) for k, v in resid.items() if len(v) >= 30}
    p_r1 = np.array([b1(r["dist"]) + table.get(key(r), 0.0) for r in te])
    res["R1_binned_residual"] = metrics(yte, p_r1)
    res["R1_coverage"] = round(float(np.mean([key(r) in table for r in te])), 3)

    try:
        from sklearn.ensemble import HistGradientBoostingRegressor
        X = lambda rs: np.array([[r["dist"], r["hour"], r["aoi"], r["queue"]] for r in rs], dtype=float)
        m = HistGradientBoostingRegressor(loss="absolute_error", max_iter=200, random_state=SEED,
                                          categorical_features=[False, False, True, False])
        m.fit(X(tr), ytr - b1(dtr))
        res["R2_gbdt_residual"] = metrics(yte, b1(dte) + m.predict(X(te)))
    except ImportError:
        res["R2_gbdt_residual"] = "sklearn unavailable"

    report = dict(source=path.replace("\\", "/").split("/")[-1], rows_used=len(rows), dropped=dropped,
                  days=[days[0], days[-1], len(days)], split_cut_ds=cut, train=len(tr), test=len(te),
                  deterministic_fit=dict(intercept_min=round(float(coef[0]), 2),
                                         min_per_km=round(float(coef[1]) * 1000, 3)),
                  seed=SEED, target="delivery_time - accept_time (minutes)",
                  features="dist(accept_gps->stop), accept hour, aoi_type, same-day prior accepts",
                  results=res)
    with open(out + "/lade_residual_eta.json", "w") as fh:
        json.dump(report, fh, indent=2)
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
