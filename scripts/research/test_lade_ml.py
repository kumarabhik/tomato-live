"""Tests for lade_ml (ML-05 … ML-08); synthetic data only.

Run: python -I -m pytest -q scripts/research/test_lade_ml.py
"""
import os, sys

import numpy as np
import pytest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import lade_ml as ml
import lade_prep as lp


def synth(n_days=40, per_day=12, seed=0, couriers=("a", "b", "c")):
    rng = np.random.default_rng(seed)
    rows, oid = [], 0
    for d in range(n_days):
        day = 140 + d                                   # day-of-year
        mm, dd = (5, day - 120) if day - 120 <= 31 else (6, day - 151)
        ds = f"{mm:02d}{dd:02d}"
        for c in couriers:
            for k in range(per_day):
                a = day * 1440 + 480 + 10 * k
                dist = float(rng.uniform(100, 5000))
                y = float(30 + dist / 100 + 5 * k + rng.gamma(2, 10))
                rows.append(dict(order_id=f"o{oid}", courier=c, ds=ds, accept_min=a, delivery_min=a + y, y_min=y,
                                 lat=43.8 + dist / 111000, lng=126.5, acc_lat=43.8, acc_lng=126.5, dist_m=dist,
                                 hour=(a % 1440) // 60, aoi_type=k % 3))
                oid += 1
    return ml.add_history(lp.add_features(rows))


def test_exact_feature_schema():
    assert ml.FEATURES == ["dist_m", "hour", "aoi_type", "prior_accepts", "batch_size", "outstanding", "route_dist_m",
                           "stops_before", "courier_hist_n", "courier_hist_mean_y", "courier_hist_min_per_km", "active_tasks"]
    rows = synth(5)
    assert ml.X(rows).shape == (len(rows), 12)
    assert ml.CATEGORICAL == ["aoi_type"] and set(ml.PREV_FEATURES) <= set(ml.FEATURES)


def test_train_valid_sel_cal_are_chronological_and_disjoint():
    rows = synth(60)
    parts = lp.split(rows, test_from="0620", valid_days=20)
    v = sorted({r["ds"] for r in parts["valid"]})
    sel = [r for r in parts["valid"] if r["ds"] in set(v[:ml.SEL_DAYS])]
    cal = [r for r in parts["valid"] if r["ds"] not in set(v[:ml.SEL_DAYS])]
    days = lambda rs: {r["ds"] for r in rs}
    assert max(days(parts["train"])) < min(days(sel)) <= max(days(sel)) < min(days(cal)) <= max(days(cal)) < min(days(parts["test"]))


def test_residual_reconstruction_and_nonnegative():
    base = np.array([10.0, 50.0, 5.0])
    resid_true = np.array([3.0, -20.0, -9.0])
    p = ml.reconstruct(base, resid_true)
    assert p.tolist() == [13.0, 30.0, 0.0]          # base + residual, clipped at 0
    assert (ml.reconstruct(np.array([-5.0]), np.array([-5.0])) >= 0).all()


def test_noncrossing_quantiles_and_crossing_rate():
    base = np.array([100.0, 100.0, 10.0])
    p50, p90, cross = ml.quantiles(base, np.array([10.0, 30.0, -20.0]), np.array([20.0, 5.0, -30.0]))
    assert cross == pytest.approx(2 / 3)            # recorded before correction
    assert (p90 >= p50).all() and (p50 >= 0).all()
    assert p50.tolist() == [110.0, 130.0, 0.0] and p90.tolist() == [120.0, 130.0, 0.0]


def test_calibration_uses_only_calibration_rows():
    y_cal = np.arange(100, dtype=float)
    raw = np.full(100, 50.0)
    c1 = ml.calibration_correction(y_cal, raw)
    assert c1 == pytest.approx(np.quantile(y_cal - raw, 0.9))
    # the correction is a function of (y_cal, raw_cal) only: benchmark labels cannot enter it
    import inspect
    assert list(inspect.signature(ml.calibration_correction).parameters) == ["y_cal", "raw_p90_cal"]
    p50, p90, _ = ml.quantiles(np.zeros(3), np.zeros(3), np.ones(3), correction=c1)
    assert np.allclose(p90, 1 + c1)


def test_reproducible_training():
    rows = synth(30)
    tr, va = rows[: len(rows) * 2 // 3], rows[len(rows) * 2 // 3:]
    preds = []
    for _ in range(2):
        m, _s = ml.fit_lgbm("l2", ml.X(tr), ml.Y(tr), ml.X(va), ml.Y(va))
        preds.append(m.predict(ml.X(va)))
    assert np.array_equal(preds[0], preds[1])


def test_baselines_score_identical_rows():
    rows = synth(20)
    B = ml.Baselines().fit(rows[:400])
    ev = rows[400:]
    lens = {n: len(B.predict(n, ev)) for n in ["B0_global_median", "B1_distance_linear", "ROUTE_aware", "SPEED_hist"]}
    assert set(lens.values()) == {len(ev)}
    m = ml.point_metrics(ml.Y(ev), B.predict("B1_distance_linear", ev))
    assert m["n"] == len(ev)


def test_missing_values_are_handled():
    rows = synth(30)
    tr, va = rows[:600], rows[600:]
    m, _ = ml.fit_lgbm("huber", ml.X(tr), ml.Y(tr), ml.X(va), ml.Y(va))
    Xn = ml.X(va[:5]).copy()
    Xn[:, ml.FEATURES.index("courier_hist_mean_y")] = np.nan
    Xn[:, ml.FEATURES.index("dist_m")] = np.nan
    assert np.isfinite(m.predict(Xn)).all()


def test_cold_start_courier_history_is_causal():
    rows = synth(3, per_day=4, couriers=("a",))
    by_day = {}
    for r in rows:
        by_day.setdefault(r["ds"], []).append(r)
    d0, d1, d2 = sorted(by_day)
    assert all(r["courier_hist_n"] == 0 and np.isnan(r["courier_hist_mean_y"]) for r in by_day[d0])
    assert all(r["courier_hist_n"] == 4 for r in by_day[d1])            # only day-0 deliveries
    mean0 = np.mean([r["y_min"] for r in by_day[d0]])
    assert by_day[d1][0]["courier_hist_mean_y"] == pytest.approx(mean0)
    assert all(r["courier_hist_n"] == 8 for r in by_day[d2])
    # a different courier on day 1 is cold-start even though courier "a" has history
    other = synth(3, per_day=4, couriers=("a", "z"))
    assert all(r["courier_hist_n"] == 0 for r in other if r["courier"] == "z" and r["ds"] == d0)


def test_selection_rules_use_tail_constraint():
    sel = {"B1_distance_linear": dict(mae=100, rmse=150, p90_ae=200, p95_ae=300),
           "SPEED_hist": dict(mae=95, rmse=160, p90_ae=210, p95_ae=330),
           "ROUTE_aware": dict(mae=101, rmse=149, p90_ae=199, p95_ae=290),
           "A": dict(mae=80, rmse=170, p90_ae=190, p95_ae=280),   # lower MAE but worse RMSE
           "B": dict(mae=90, rmse=150, p90_ae=200, p95_ae=290)}
    det = ml.choose_deterministic(sel)
    assert det == "SPEED_hist"
    assert ml.choose_point(sel, ["A", "B"], det)[0] == "B"
