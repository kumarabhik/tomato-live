"""Matched deterministic baselines and tail-error analysis on LaDe-D snapshots
(ML-01 and ML-04; research only, not part of the service).

Input: the snapshot directory written by lade_prep.py. Every model is fitted on
train+valid (all days before 0905, exactly the batch-9 training rows) and
scored on the SAME test rows, so the numbers are matched with batch 9.

Baselines
  B0_global_median    median training duration
  SPEED_hist          courier's historical pace (minutes per km plus per-courier
                      intercept fallback to global); history = deliveries known
                      strictly before the first test minute
  B1_distance_linear  batch-9 B1: c0 + c1 * straight-line distance
  ROUTE_aware         a + b * nearest-neighbour route metres to this stop
                      + c * stops visited before it (outstanding + same batch)
  R1, R2              batch-9 residual models reproduced (R2 is sklearn HGB with
                      absolute_error, the previous experiment; not LightGBM)
Diagnostic (ML-01 tail investigation only, not a candidate):
  R2_l2_diag          same as R2 but squared_error loss

Usage: python -I scripts/research/lade_baselines.py <snapshot_dir> <out_json>
"""
import csv, json, os, sys
from collections import defaultdict
import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import lade_prep as lp

SEED = 20261223  # batch-9 seed
NUM = ["accept_min", "delivery_min", "y_min", "dist_m", "hour", "aoi_type", "prior_accepts",
       "batch_size", "outstanding", "route_dist_m", "stops_before", "day_idx"]


def read(d, split):
    with open(os.path.join(d, f"snapshots_{split}.csv"), newline="", encoding="utf-8") as f:
        rows = list(csv.DictReader(f))
    for r in rows:
        for k in NUM:
            r[k] = float(r[k])
    return rows


def metrics(y, p):
    e = p - y
    a = np.abs(e)
    return dict(n=int(len(y)), mae=round(float(a.mean()), 2), median_ae=round(float(np.median(a)), 2),
                p90_ae=round(float(np.percentile(a, 90)), 2), p95_ae=round(float(np.percentile(a, 95)), 2),
                p99_ae=round(float(np.percentile(a, 99)), 2), rmse=round(float(np.sqrt((e ** 2).mean())), 2),
                bias=round(float(e.mean()), 2),
                under_60_share=round(float((e < -60).mean()), 4), over_60_share=round(float((e > 60).mean()), 4))


def col(rs, k):
    return np.array([r[k] for r in rs], dtype=float)


def lstsq(X, y):
    return np.linalg.lstsq(X, y, rcond=None)[0]


def speed_hist(hist, test, global_fit):
    """Per-courier pace from history only: y ~ c0_c + c1_c * km (fallback to global when < 30 rows)."""
    by = defaultdict(list)
    for r in hist:
        by[r["courier"]].append(r)
    fits = {}
    for c, rs in by.items():
        if len(rs) >= 30:
            fits[c] = lstsq(np.vstack([np.ones(len(rs)), col(rs, "dist_m") / 1000]).T, col(rs, "y_min"))
    p = np.array([(fits.get(r["courier"], global_fit) @ [1.0, r["dist_m"] / 1000]) for r in test])
    cover = float(np.mean([r["courier"] in fits for r in test]))
    return p, cover, len(fits)


def run(snap):
    tr = read(snap, "train") + read(snap, "valid")
    te = read(snap, "test")
    ytr, yte = col(tr, "y_min"), col(te, "y_min")
    dtr, dte = col(tr, "dist_m"), col(te, "dist_m")
    res, extra = {}, {}

    res["B0_global_median"] = metrics(yte, np.full_like(yte, np.median(ytr)))

    c = lstsq(np.vstack([np.ones_like(dtr), dtr]).T, ytr)
    b1 = lambda d: c[0] + c[1] * d
    res["B1_distance_linear"] = metrics(yte, b1(dte))
    extra["B1_fit"] = dict(intercept_min=round(float(c[0]), 2), min_per_km=round(float(c[1]) * 1000, 3))

    boundary = lp.boundary_min(te)
    hist = lp.history(tr, boundary)
    g = np.array([c[0], c[1] * 1000])
    p_speed, cover, ncour = speed_hist(hist, te, g)
    res["SPEED_hist"] = metrics(yte, p_speed)
    extra["SPEED_hist"] = dict(history_rows=len(hist), excluded_unknown_at_boundary=len(tr) - len(hist),
                               couriers_with_own_fit=ncour, test_coverage=round(cover, 3))

    Xr = lambda rs: np.vstack([np.ones(len(rs)), col(rs, "route_dist_m") / 1000, col(rs, "stops_before")]).T
    cr = lstsq(Xr(tr), ytr)
    res["ROUTE_aware"] = metrics(yte, Xr(te) @ cr)
    extra["ROUTE_fit"] = dict(intercept_min=round(float(cr[0]), 2), min_per_route_km=round(float(cr[1]), 3),
                              min_per_stop_before=round(float(cr[2]), 3))

    # batch-9 R1/R2 reproduced on the same rows (queue = the batch-9 tie-broken rank, rebuilt here
    # in file order is not available from snapshots; prior_accepts is the strict, tie-free version)
    def key(r):
        return (int(r["hour"]), min(int(r["dist_m"] // 1000), 10), min(int(r["prior_accepts"]) // 10, 6))
    resid = defaultdict(list)
    for r, y in zip(tr, ytr):
        resid[key(r)].append(y - b1(r["dist_m"]))
    table = {k: float(np.median(v)) for k, v in resid.items() if len(v) >= 30}
    res["R1_binned_residual_strict_queue"] = metrics(yte, np.array([b1(r["dist_m"]) + table.get(key(r), 0.0) for r in te]))

    from sklearn.ensemble import HistGradientBoostingRegressor
    X = lambda rs: np.array([[r["dist_m"], r["hour"], r["aoi_type"], r["prior_accepts"]] for r in rs], dtype=float)
    preds = {}
    for name, loss in (("R2_gbdt_residual_strict_queue", "absolute_error"), ("R2_l2_diag", "squared_error")):
        m = HistGradientBoostingRegressor(loss=loss, max_iter=200, random_state=SEED,
                                          categorical_features=[False, False, True, False])
        m.fit(X(tr), ytr - b1(dtr))
        preds[name] = b1(dte) + m.predict(X(te))
        res[name] = metrics(yte, preds[name])

    # ---- ML-01 tail investigation -------------------------------------------------
    q = np.quantile(yte, [0.2, 0.4, 0.6, 0.8])
    bucket = np.digitize(yte, q)
    lab = ["Q1 shortest", "Q2", "Q3", "Q4", "Q5 longest"]
    cands = {"B1_distance_linear": b1(dte), "ROUTE_aware": Xr(te) @ cr,
             "R2_gbdt_residual_strict_queue": preds["R2_gbdt_residual_strict_queue"], "R2_l2_diag": preds["R2_l2_diag"]}
    by_bucket = {}
    for n, p in cands.items():
        by_bucket[n] = {lab[b]: dict(n=int((bucket == b).sum()), y_median=round(float(np.median(yte[bucket == b])), 1),
                                     signed_mean=round(float((p - yte)[bucket == b].mean()), 1),
                                     mae=round(float(np.abs(p - yte)[bucket == b].mean()), 1)) for b in range(5)}
    rtr = ytr - b1(dtr)
    drift = dict(train_quantiles={k: round(float(np.quantile(ytr, v)), 1) for k, v in
                                  (("p10", .1), ("p50", .5), ("p90", .9), ("p95", .95))},
                 test_quantiles={k: round(float(np.quantile(yte, v)), 1) for k, v in
                                 (("p10", .1), ("p50", .5), ("p90", .9), ("p95", .95))},
                 b1_train_residual=dict(mean=round(float(rtr.mean()), 2), median=round(float(np.median(rtr)), 2),
                                        skew=round(float(((rtr - rtr.mean()) ** 3).mean() / rtr.std() ** 3), 3)),
                 monthly_median_y={})
    for r in tr + te:
        drift["monthly_median_y"].setdefault(r["ds"][:2], []).append(r["y_min"])
    drift["monthly_median_y"] = {k: round(float(np.median(v)), 1) for k, v in sorted(drift["monthly_median_y"].items())}

    return dict(fit_rows=len(tr), test_rows=len(te), seed=SEED, results=res, fits=extra,
                tail=dict(error_by_true_duration_quintile=by_bucket, drift=drift))


if __name__ == "__main__":
    out = run(sys.argv[1])
    with open(sys.argv[2], "w", encoding="utf-8") as f:
        json.dump(out, f, indent=2)
    print(json.dumps(out["results"], indent=1))
