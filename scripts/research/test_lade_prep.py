"""Preprocessing and leakage-guard tests for lade_prep (synthetic rows only).

Run: python -I -m pytest -q scripts/research/test_lade_prep.py
"""
import csv, os, sys

import pytest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import lade_prep as lp

HDR = ["order_id", "region_id", "city", "courier_id", "lng", "lat", "aoi_id", "aoi_type", "accept_time",
       "accept_gps_time", "accept_gps_lng", "accept_gps_lat", "delivery_time", "delivery_gps_time",
       "delivery_gps_lng", "delivery_gps_lat", "ds"]


def row(oid, courier, acc, dlv, lat=43.80, lng=126.50, alat=43.80, alng=126.49, aoi="1"):
    ds = acc[:2] + acc[3:5]
    return [oid, "1", "Jilin", courier, str(lng), str(lat), "1", aoi, acc, acc, str(alng), str(alat), dlv, dlv, "", "", ds]


def write_csv(tmp_path, rows):
    p = tmp_path / "d.csv"
    with open(p, "w", newline="", encoding="utf-8") as f:
        w = csv.writer(f)
        w.writerow(HDR)
        w.writerows(rows)
    return str(p)


def by_id(rows):
    return {r["order_id"]: r for r in rows}


def test_filters_match_batch9_rules(tmp_path):
    p = write_csv(tmp_path, [
        row("ok", "c", "06-01 08:00:00", "06-01 09:00:00"),
        row("neg", "c", "06-01 08:00:00", "06-01 08:00:00"),            # zero duration
        row("long", "c", "06-01 08:00:00", "06-02 09:00:00"),           # > 24 h
        row("nogps", "c", "06-01 08:00:00", "06-01 09:00:00", alat=""),  # missing fix
        row("far", "c", "06-01 08:00:00", "06-01 09:00:00", alat=44.5),  # > 50 km
    ])
    rows, dropped = lp.parse(p)
    assert [r["order_id"] for r in rows] == ["ok"]
    assert rows[0]["y_min"] == 60.0
    assert dropped == {"duration_out_of_range": 2, "unparseable": 1, "gps_far": 1}


def test_prior_accepts_and_batch_are_strict_about_ties(tmp_path):
    p = write_csv(tmp_path, [
        row("a", "c", "06-01 08:00:00", "06-01 09:00:00"),
        row("b", "c", "06-01 08:00:00", "06-01 08:30:00"),  # same minute as a
        row("c", "c", "06-01 08:10:00", "06-01 10:00:00"),
        row("x", "other", "06-01 07:00:00", "06-01 11:00:00"),  # other courier: invisible
    ])
    rows = by_id(lp.add_features(lp.parse(p)[0]))
    assert rows["a"]["prior_accepts"] == 0 and rows["b"]["prior_accepts"] == 0  # a tie is not "earlier"
    assert rows["a"]["batch_size"] == 2 and rows["c"]["batch_size"] == 1
    assert rows["c"]["prior_accepts"] == 2


def test_outstanding_uses_only_deliveries_known_strictly_before_accept(tmp_path):
    p = write_csv(tmp_path, [
        row("a", "c", "06-01 08:00:00", "06-01 08:20:00"),  # delivered before c's accept
        row("b", "c", "06-01 08:00:00", "06-01 08:30:00"),  # delivered exactly at c's accept: not yet known
        row("d", "c", "06-01 08:00:00", "06-01 12:00:00"),  # delivered after: outstanding
        row("c", "c", "06-01 08:30:00", "06-01 09:00:00"),
    ])
    rows = by_id(lp.add_features(lp.parse(p)[0]))
    assert rows["c"]["outstanding"] == 2


def test_features_do_not_change_when_future_rows_change(tmp_path):
    base = [row("a", "c", "06-01 08:00:00", "06-01 09:00:00", lat=43.81),
            row("t", "c", "06-01 08:30:00", "06-01 10:00:00", lat=43.82)]
    fut1 = [row("f", "c", "06-01 09:30:00", "06-01 09:40:00", lat=43.70)]
    fut2 = [row("f", "c", "06-01 09:30:00", "06-01 13:00:00", lat=43.95), row("g", "c", "06-01 11:00:00", "06-01 11:30:00")]
    feats = []
    for extra in (fut1, fut2):
        rows = by_id(lp.add_features(lp.parse(write_csv(tmp_path, base + extra))[0]))
        feats.append({k: rows["t"][k] for k in lp.FEATURES})
    assert feats[0] == feats[1]


def test_target_own_outcome_does_not_affect_its_features(tmp_path):
    out = []
    for dlv in ("06-01 08:40:00", "06-01 15:00:00"):
        p = write_csv(tmp_path, [row("a", "c", "06-01 08:00:00", "06-01 12:00:00", lat=43.81),
                                 row("t", "c", "06-01 08:30:00", dlv, lat=43.82)])
        r = by_id(lp.add_features(lp.parse(p)[0]))["t"]
        out.append({k: r[k] for k in lp.FEATURES})
    assert out[0] == out[1]


def test_route_is_nearest_neighbour_over_known_stops():
    start = (43.80, 126.49)
    stops = [("far", 43.90, 126.49), ("near", 43.81, 126.49), ("mid", 43.85, 126.49)]
    d, before = lp.nn_route(start, stops, "far")
    assert before == 2
    assert d == pytest.approx(lp.hav(43.80, 126.49, 43.90, 126.49), rel=1e-6)
    assert lp.nn_route(start, stops, "near")[1] == 0
    with pytest.raises(ValueError):
        lp.nn_route(start, stops, "missing")


def test_split_is_chronological_disjoint_and_keeps_batch9_test_days(tmp_path):
    rs = []
    for m, d in [("08", "01"), ("08", "20"), ("09", "01"), ("09", "04"), ("09", "05"), ("10", "01")]:
        rs.append(row(f"{m}{d}", "c", f"{m}-{d} 08:00:00", f"{m}-{d} 09:00:00"))
    parts = lp.split(lp.add_features(lp.parse(write_csv(tmp_path, rs))[0]), valid_days=2)
    ds = {k: sorted({r["ds"] for r in v}) for k, v in parts.items()}
    assert ds == {"train": ["0801", "0820"], "valid": ["0901", "0904"], "test": ["0905", "1001"]}
    assert max(ds["train"]) < min(ds["valid"]) and max(ds["valid"]) < min(ds["test"])


def test_history_excludes_outcomes_not_known_before_boundary(tmp_path):
    p = write_csv(tmp_path, [
        row("early", "c", "09-03 08:00:00", "09-03 09:00:00"),
        row("overnight", "c", "09-04 23:00:00", "09-05 00:30:00"),  # accepted before test, delivered inside it
        row("test", "c", "09-05 08:00:00", "09-05 09:00:00"),
    ])
    parts = lp.split(lp.add_features(lp.parse(p)[0]), valid_days=0)
    b = lp.boundary_min(parts["test"])
    hist = [r["order_id"] for r in lp.history(parts["train"] + parts["valid"], b)]
    assert hist == ["early"]


def test_snapshot_writer_is_deterministic(tmp_path):
    rs = [row(f"o{i}", "c", "09-0%d 08:00:00" % (1 + i % 8), "09-0%d 09:00:00" % (1 + i % 8)) for i in range(16)]
    src = write_csv(tmp_path, rs)
    m1 = lp.write(str(tmp_path / "a"), lp.build(src)[0], {}, src)
    m2 = lp.write(str(tmp_path / "b"), lp.build(src)[0], {}, src)
    assert m1["splits"] == m2["splits"]


def test_baseline_metrics_sign_and_speed_uses_history_only():
    import numpy as np
    import lade_baselines as lb
    m = lb.metrics(np.array([100.0, 100.0]), np.array([30.0, 100.0]))
    assert m["bias"] == -35.0 and m["under_60_share"] == 0.5 and m["over_60_share"] == 0.0
    hist = [dict(courier="c", dist_m=1000.0 * k, y_min=10.0 + 5.0 * k) for k in range(40)]
    test = [dict(courier="c", dist_m=2000.0, y_min=999.0), dict(courier="new", dist_m=2000.0, y_min=999.0)]
    p, cover, n = lb.speed_hist(hist, test, np.array([1.0, 1.0]))
    assert n == 1 and cover == 0.5
    assert p[0] == pytest.approx(20.0) and p[1] == pytest.approx(3.0)  # test labels (999) never used
