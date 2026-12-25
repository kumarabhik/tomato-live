"""ML-05 … ML-08: LightGBM direct, residual and quantile ETA models on LaDe-D
(research only; acceptance-time ETA; not part of the service).

Protocol: artifacts/ml/batch-02/PROTOCOL.md (frozen before any result was produced).

Phases
  benchmark  fit on Jilin train, select on Jilin valid_sel, calibrate on Jilin cal,
             score the previously examined Jilin benchmark (ds >= 0905);
             saves models and the frozen selection to <work_dir> (local, gitignored)
  holdout    load the frozen models and score the untouched Yantai holdout
             (ds >= 0905) once; no refitting, no tuning

Conventions
  y        = delivery_time - accept_time (minutes); prediction time = accept_time
  residual = y - baseline
  bias     = mean(prediction - actual)   (negative = predicts too early = under-prediction)
  coverage = mean(actual <= predicted quantile)

Usage
  python -I scripts/research/lade_ml.py benchmark <delivery_jl.csv> <work_dir> <out_dir>
  python -I scripts/research/lade_ml.py holdout   <delivery_yt.csv> <work_dir> <out_dir>
"""
import bisect, json, os, pickle, platform, sys, time
from collections import defaultdict
import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import lade_prep as lp

SEED = 42
SEL_DAYS = 15                     # first 15 validation days: early stopping and model selection
HUBER_ALPHA = 60.0                # minutes; fixed a priori (PROTOCOL.md), not tuned
BOOT_REPS = 1000
HIST_FEATURES = ["courier_hist_n", "courier_hist_mean_y", "courier_hist_min_per_km", "active_tasks"]
FEATURES = lp.FEATURES + HIST_FEATURES          # exact model schema, in this order
CATEGORICAL = ["aoi_type"]
PREV_FEATURES = ["dist_m", "hour", "aoi_type", "prior_accepts"]   # batch-9 R2 feature set

LGB_BASE = dict(n_estimators=300, learning_rate=0.03, num_leaves=31, max_depth=6, min_child_samples=30,
                reg_lambda=1.0, random_state=SEED, n_jobs=1, deterministic=True, force_col_wise=True, verbose=-1)
OBJECTIVES = {"l2": dict(objective="regression"), "l1": dict(objective="regression_l1"),
              "huber": dict(objective="huber", alpha=HUBER_ALPHA)}
METRIC_FOR = {"l2": "l2", "l1": "l1", "huber": "huber"}
QUANT_BASE = dict(objective="quantile", n_estimators=300, learning_rate=0.03, num_leaves=31, random_state=SEED,
                  n_jobs=1, deterministic=True, force_col_wise=True, verbose=-1)


# ---------------------------------------------------------------- data
def add_history(rows):
    """Causal courier history: only deliveries completed before the start of the row's day."""
    by = defaultdict(list)
    for r in rows:
        by[r["courier"]].append(r)
    for rs in by.values():
        done = sorted(rs, key=lambda r: r["delivery_min"])
        t = [r["delivery_min"] for r in done]
        cy = np.concatenate([[0.0], np.cumsum([r["y_min"] for r in done])])
        ck = np.concatenate([[0.0], np.cumsum([r["dist_m"] / 1000 for r in done])])
        for r in rs:
            day0 = r["accept_min"] - r["accept_min"] % 1440
            n = bisect.bisect_left(t, day0)
            r["courier_hist_n"] = n
            r["courier_hist_mean_y"] = cy[n] / n if n else float("nan")
            r["courier_hist_min_per_km"] = cy[n] / ck[n] if n and ck[n] > 0 else float("nan")
    for r in rows:
        r["active_tasks"] = r["outstanding"] + r["batch_size"]
    return rows


def load_city(path, tag):
    rows, dropped = lp.parse(path)
    for r in rows:
        r["courier"] = f"{tag}:{r['courier']}"       # courier ids are not shared across cities
    rows = add_history(lp.add_features(rows))
    return rows, dropped


def jilin_splits(rows):
    parts = lp.split(rows)
    vdays = sorted({r["ds"] for r in parts["valid"]})
    sel = set(vdays[:SEL_DAYS])
    parts["sel"] = [r for r in parts["valid"] if r["ds"] in sel]
    parts["cal"] = [r for r in parts["valid"] if r["ds"] not in sel]
    return parts


def X(rows, feats=FEATURES):
    return np.array([[r[f] for f in feats] for r in rows], dtype=float)


def Y(rows):
    return np.array([r["y_min"] for r in rows], dtype=float)


# ---------------------------------------------------------------- baselines (fit on train only)
class Baselines:
    def fit(self, tr):
        y, d = Y(tr), np.array([r["dist_m"] for r in tr])
        self.median = float(np.median(y))
        self.b1 = np.linalg.lstsq(np.vstack([np.ones_like(d), d]).T, y, rcond=None)[0]
        A = np.vstack([np.ones(len(tr)), [r["route_dist_m"] / 1000 for r in tr], [r["stops_before"] for r in tr]]).T
        self.route = np.linalg.lstsq(A, y, rcond=None)[0]
        g = np.array([self.b1[0], self.b1[1] * 1000])
        by = defaultdict(list)
        for r in tr:
            by[r["courier"]].append(r)
        self.speed = {c: np.linalg.lstsq(np.vstack([np.ones(len(rs)), [r["dist_m"] / 1000 for r in rs]]).T, Y(rs), rcond=None)[0]
                      for c, rs in by.items() if len(rs) >= 30}
        self.speed_global = g
        return self

    def predict(self, name, rows):
        if name == "B0_global_median":
            return np.full(len(rows), self.median)
        if name == "B1_distance_linear":
            return np.array([self.b1[0] + self.b1[1] * r["dist_m"] for r in rows])
        if name == "ROUTE_aware":
            return np.array([self.route @ [1.0, r["route_dist_m"] / 1000, r["stops_before"]] for r in rows])
        if name == "SPEED_hist":
            return np.array([self.speed.get(r["courier"], self.speed_global) @ [1.0, r["dist_m"] / 1000] for r in rows])
        raise KeyError(name)

    def params(self):
        return dict(median=self.median, b1=list(map(float, self.b1)), route=list(map(float, self.route)),
                    speed_couriers=len(self.speed), speed_global=list(map(float, self.speed_global)))


DETERMINISTIC = ["B1_distance_linear", "SPEED_hist", "ROUTE_aware"]
RESIDUAL_STARTS = ["ROUTE_aware", "SPEED_hist", "B1_distance_linear"]


# ---------------------------------------------------------------- metrics
def point_metrics(y, p):
    e = p - y
    a = np.abs(e)
    return dict(n=int(len(y)), mae=round(float(a.mean()), 2), rmse=round(float(np.sqrt((e ** 2).mean())), 2),
                median_ae=round(float(np.median(a)), 2), p90_ae=round(float(np.percentile(a, 90)), 2),
                p95_ae=round(float(np.percentile(a, 95)), 2), bias=round(float(e.mean()), 2),
                under_rate=round(float((e < 0).mean()), 4), under_60_rate=round(float((e < -60).mean()), 4))


def pinball(y, q, alpha):
    d = y - q
    return float(np.mean(np.maximum(alpha * d, (alpha - 1) * d)))


def interval_metrics(y, p50, p90):
    return dict(n=int(len(y)), pinball_p50=round(pinball(y, p50, 0.5), 2), pinball_p90=round(pinball(y, p90, 0.9), 2),
                coverage_p50=round(float((y <= p50).mean()), 4), coverage_p90=round(float((y <= p90).mean()), 4),
                width_mean=round(float((p90 - p50).mean()), 2), width_median=round(float(np.median(p90 - p50)), 2))


# ---------------------------------------------------------------- models
def lgbm(obj, **extra):
    import lightgbm as lgb
    return lgb.LGBMRegressor(**{**LGB_BASE, **OBJECTIVES[obj], **extra})


def fit_lgbm(obj, Xtr, ytr, Xva, yva):
    import lightgbm as lgb
    m = lgbm(obj)
    t0 = time.perf_counter()
    m.fit(Xtr, ytr, eval_X=(Xva,), eval_y=(yva,), eval_metric=METRIC_FOR[obj], feature_name=FEATURES,
          categorical_feature=CATEGORICAL, callbacks=[lgb.early_stopping(30, verbose=False)])
    return m, time.perf_counter() - t0


def fit_quantile(alpha, Xtr, rtr):
    import lightgbm as lgb
    m = lgb.LGBMRegressor(**{**QUANT_BASE, "alpha": alpha})
    t0 = time.perf_counter()
    m.fit(Xtr, rtr, feature_name=FEATURES, categorical_feature=CATEGORICAL)
    return m, time.perf_counter() - t0


def reconstruct(baseline, resid_pred):
    """predicted_eta = max(0, baseline + predicted residual)."""
    return np.maximum(0.0, baseline + resid_pred)


def quantiles(base, r50, r90, correction=0.0):
    """Non-negative, non-crossing P50/P90 from residual quantiles; returns (p50, p90, raw_crossing_rate)."""
    raw50, raw90 = base + r50, base + r90
    crossing = float(np.mean(raw90 < raw50))
    p50 = np.maximum(0.0, raw50)
    p90 = np.maximum(p50, raw90 + correction)
    return p50, p90, crossing


def calibration_correction(y_cal, raw_p90_cal):
    """Split-conformal style shift: 0.9-quantile of (actual - raw P90) on calibration rows only."""
    return float(np.quantile(y_cal - raw_p90_cal, 0.90))


def model_bytes(m):
    if hasattr(m, "booster_"):
        return len(m.booster_.model_to_string().encode())
    return len(pickle.dumps(m))


def latency(m, Xte):
    t0 = time.perf_counter()
    m.predict(Xte)
    batch_us = (time.perf_counter() - t0) / len(Xte) * 1e6
    one = []
    for i in range(200):
        t0 = time.perf_counter()
        m.predict(Xte[i:i + 1])
        one.append(time.perf_counter() - t0)
    return dict(batch_us_per_row=round(batch_us, 2), single_row_ms_median=round(float(np.median(one)) * 1000, 3))


# ---------------------------------------------------------------- subgroups and bootstrap
def subgroups(rows, ref):
    """Masks over rows; thresholds come from training data (ref), never from evaluated labels."""
    at = np.array([r["active_tasks"] for r in rows])
    d = np.array([r["dist_m"] for r in rows])
    hn = np.array([r["courier_hist_n"] for r in rows])
    y = Y(rows)
    mon = np.array([r["ds"][:2] for r in rows])
    g = {"active_1": at == 1, "active_2": at == 2, "active_gt2": at > 2,
         "dist_short": d < ref["dist_median"], "dist_long": d >= ref["dist_median"],
         "courier_new_no_history": hn == 0, "courier_known": hn > 0,
         "long_duration_y_ge_train_p90": y >= ref["y_p90"]}
    for m in sorted(set(mon)):
        g[f"month_{m}"] = mon == m
    return g


def boot_ci(rows, y, pa, pb, reps=BOOT_REPS, seed=SEED):
    """Paired bootstrap over courier-day clusters: CI of metric(a) - metric(b)."""
    keys = np.array([f"{r['courier']}|{r['ds']}" for r in rows])
    uniq, inv = np.unique(keys, return_inverse=True)
    idx = [np.flatnonzero(inv == k) for k in range(len(uniq))]
    rng = np.random.default_rng(seed)
    out = defaultdict(list)
    for _ in range(reps):
        s = np.concatenate([idx[k] for k in rng.integers(0, len(idx), len(idx))])
        ea, eb = pa[s] - y[s], pb[s] - y[s]
        out["mae"].append(np.abs(ea).mean() - np.abs(eb).mean())
        out["rmse"].append(np.sqrt((ea ** 2).mean()) - np.sqrt((eb ** 2).mean()))
        out["p95_ae"].append(np.percentile(np.abs(ea), 95) - np.percentile(np.abs(eb), 95))
    return {k: dict(diff_mean=round(float(np.mean(v)), 2), ci95=[round(float(np.percentile(v, 2.5)), 2),
                                                               round(float(np.percentile(v, 97.5)), 2)])
            for k, v in out.items()} | {"clusters": int(len(uniq)), "reps": reps}


# ---------------------------------------------------------------- selection rules (PROTOCOL.md §3)
def choose_deterministic(sel_metrics):
    return min(DETERMINISTIC, key=lambda n: sel_metrics[n]["mae"])


def choose_point(sel_metrics, candidates, det):
    """Lowest valid_sel MAE among candidates whose valid_sel RMSE, p90 AE and p95 AE are no worse than
    the chosen deterministic baseline; if none qualifies, lowest valid_sel p95 AE."""
    ok = [c for c in candidates if all(sel_metrics[c][k] <= sel_metrics[det][k] for k in ("rmse", "p90_ae", "p95_ae"))]
    if ok:
        return min(ok, key=lambda c: sel_metrics[c]["mae"]), "tail-constrained lowest MAE"
    return min(candidates, key=lambda c: sel_metrics[c]["p95_ae"]), "no candidate met the tail constraint; lowest p95 AE"


# ---------------------------------------------------------------- phases
def versions():
    import lightgbm, sklearn
    return dict(python=platform.python_version(), numpy=np.__version__, lightgbm=lightgbm.__version__,
                sklearn=sklearn.__version__, platform=platform.platform(), cpu_only=True)


def predict_all(state, rows):
    """Every point prediction and the quantile pair for rows (uses frozen state only)."""
    B, models = state["baselines"], state["models"]
    Xe, Xp = X(rows), X(rows, PREV_FEATURES)
    P = {n: B.predict(n, rows) for n in ["B0_global_median", "SPEED_hist", "B1_distance_linear", "ROUTE_aware"]}
    b1 = P["B1_distance_linear"]
    P["PREV_R2_hgb_l1_residual"] = b1 + models["PREV_R2_hgb_l1_residual"].predict(Xp)
    P["PREV_mean_residual_hgb_l2"] = b1 + models["PREV_mean_residual_hgb_l2"].predict(Xp)
    for o in OBJECTIVES:
        P[f"DIRECT_lgbm_{o}"] = np.maximum(0.0, models[f"DIRECT_lgbm_{o}"].predict(Xe))
        for b in RESIDUAL_STARTS:
            P[f"RESID_lgbm_{o}_on_{b}"] = reconstruct(P[b], models[f"RESID_lgbm_{o}_on_{b}"].predict(Xe))
    qb = P[state["quantile_baseline"]]
    r50, r90 = models["Q50"].predict(Xe), models["Q90"].predict(Xe)
    p50, p90, cross = quantiles(qb, r50, r90, state["correction"])
    _, p90_raw, _ = quantiles(qb, r50, r90, 0.0)
    cb = state["const_band"]
    c50 = np.maximum(0.0, qb + cb["q50"])
    c90 = np.maximum(c50, qb + cb["q90"] + cb["correction"])
    return P, dict(p50=p50, p90=p90, p90_raw=p90_raw, crossing_raw=cross, const_p50=c50, const_p90=c90)


def evaluate(state, rows, ref, with_boot):
    y = Y(rows)
    P, Q = predict_all(state, rows)
    det, sel = state["deterministic"], state["selected_point"]
    res = dict(point={n: point_metrics(y, p) for n, p in P.items()},
               quantile=dict(calibrated=interval_metrics(y, Q["p50"], Q["p90"]),
                             raw_uncalibrated=interval_metrics(y, Q["p50"], Q["p90_raw"]),
                             constant_band_reference=interval_metrics(y, Q["const_p50"], Q["const_p90"]),
                             crossing_rate_before_correction=round(Q["crossing_raw"], 4)),
               quantile_as_point_p50=point_metrics(y, Q["p50"]))
    groups = subgroups(rows, ref)
    focus = [det, sel, "PREV_R2_hgb_l1_residual", "PREV_mean_residual_hgb_l2", "B0_global_median"]
    res["subgroups"] = {g: dict(n=int(m.sum()), **{n: point_metrics(y[m], P[n][m]) for n in focus},
                               quantile=interval_metrics(y[m], Q["p50"][m], Q["p90"][m]))
                        for g, m in groups.items() if m.sum() >= 30}
    if with_boot:
        res["bootstrap"] = {f"{sel} - {det}": boot_ci(rows, y, P[sel], P[det]),
                            f"{sel} - PREV_R2_hgb_l1_residual": boot_ci(rows, y, P[sel], P["PREV_R2_hgb_l1_residual"])}
    return res


def gates(ev, state):
    """PROTOCOL.md §4, applied mechanically."""
    det, sel = state["deterministic"], state["selected_point"]
    pm = ev["point"]
    g = {}
    rel = (pm[det]["mae"] - pm[sel]["mae"]) / pm[det]["mae"]
    g["mae_improvement_ge_5pct"] = dict(value=round(rel, 4), pass_=rel >= 0.05)
    for k in ("rmse", "p90_ae", "p95_ae"):
        g[f"no_{k}_regression"] = dict(candidate=pm[sel][k], baseline=pm[det][k], pass_=pm[sel][k] <= pm[det][k])
    worst = []
    for name, sg in ev["subgroups"].items():
        if sg["n"] >= 200 and sg[sel]["mae"] > 1.10 * sg[det]["mae"]:
            worst.append(dict(subgroup=name, n=sg["n"], candidate_mae=sg[sel]["mae"], baseline_mae=sg[det]["mae"]))
    g["no_severe_subgroup_deterioration"] = dict(failures=worst, pass_=not worst)
    g["point_overall_pass"] = all(v["pass_"] for v in g.values())
    q = ev["quantile"]
    cov = q["calibrated"]["coverage_p90"]
    qg = dict(coverage_p90_in_85_95=dict(value=cov, pass_=0.85 <= cov <= 0.95),
              width_not_wider_than_constant_band=dict(model=q["calibrated"]["width_mean"],
                                                      constant_band=q["constant_band_reference"]["width_mean"],
                                                      pass_=q["calibrated"]["width_mean"] <= q["constant_band_reference"]["width_mean"]))
    bad = [dict(subgroup=n, n=s["n"], coverage_p90=s["quantile"]["coverage_p90"]) for n, s in ev["subgroups"].items()
           if s["n"] >= 200 and s["quantile"]["coverage_p90"] < 0.75]
    qg["no_subgroup_coverage_below_75"] = dict(failures=bad, pass_=not bad)
    qg["quantile_overall_pass"] = all(v["pass_"] for v in qg.values())
    vs_prev = dict(mae=(pm["PREV_R2_hgb_l1_residual"]["mae"], pm[sel]["mae"]),
                   p95_ae=(pm["PREV_R2_hgb_l1_residual"]["p95_ae"], pm[sel]["p95_ae"]))
    return dict(point=g, quantile=qg, selected_vs_previous_residual=vs_prev)


def phase_benchmark(path, work, out):
    t_all = time.perf_counter()
    rows, dropped = load_city(path, "jl")
    S = jilin_splits(rows)
    tr, sel, cal, te = S["train"], S["sel"], S["cal"], S["test"]
    ytr, ysel, ycal = Y(tr), Y(sel), Y(cal)
    Xtr, Xsel, Xcal = X(tr), X(sel), X(cal)
    B = Baselines().fit(tr)
    models, train_s, best_iter = {}, {}, {}

    from sklearn.ensemble import HistGradientBoostingRegressor
    b1tr = B.predict("B1_distance_linear", tr)
    for name, loss in (("PREV_R2_hgb_l1_residual", "absolute_error"), ("PREV_mean_residual_hgb_l2", "squared_error")):
        m = HistGradientBoostingRegressor(loss=loss, max_iter=200, random_state=20261223,
                                          categorical_features=[False, False, True, False])
        t0 = time.perf_counter()
        m.fit(X(tr, PREV_FEATURES), ytr - b1tr)
        models[name], train_s[name] = m, time.perf_counter() - t0

    for o in OBJECTIVES:
        m, s = fit_lgbm(o, Xtr, ytr, Xsel, ysel)
        models[f"DIRECT_lgbm_{o}"], train_s[f"DIRECT_lgbm_{o}"], best_iter[f"DIRECT_lgbm_{o}"] = m, s, m.best_iteration_
        for b in RESIDUAL_STARTS:
            btr, bsel = B.predict(b, tr), B.predict(b, sel)
            m, s = fit_lgbm(o, Xtr, ytr - btr, Xsel, ysel - bsel)
            k = f"RESID_lgbm_{o}_on_{b}"
            models[k], train_s[k], best_iter[k] = m, s, m.best_iteration_

    state = dict(baselines=B, models=models, quantile_baseline="ROUTE_aware", correction=0.0,
                 const_band=dict(q50=0.0, q90=0.0, correction=0.0), deterministic=None, selected_point=None)
    # selection on valid_sel only
    Psel, _ = predict_all({**state, "models": {**models, "Q50": _Zero(), "Q90": _Zero()}}, sel)
    sel_m = {n: point_metrics(ysel, p) for n, p in Psel.items()}
    det = choose_deterministic(sel_m)
    point_cands = [n for n in Psel if n.startswith("RESID_") or n.startswith("DIRECT_")]
    chosen, why = choose_point(sel_m, point_cands, det)
    qbase = chosen.split("_on_")[1] if "_on_" in chosen else det
    # quantile models on the chosen baseline; calibration on cal only
    qtr = B.predict(qbase, tr)
    models["Q50"], train_s["Q50"] = fit_quantile(0.50, Xtr, ytr - qtr)
    models["Q90"], train_s["Q90"] = fit_quantile(0.90, Xtr, ytr - qtr)
    qcal = B.predict(qbase, cal)
    _, raw90_cal, _ = quantiles(qcal, models["Q50"].predict(Xcal), models["Q90"].predict(Xcal))
    corr = calibration_correction(ycal, raw90_cal)
    rres = ytr - qtr
    cq50, cq90 = float(np.quantile(rres, 0.5)), float(np.quantile(rres, 0.9))
    c50cal = np.maximum(0.0, qcal + cq50)
    ccorr = calibration_correction(ycal, np.maximum(c50cal, qcal + cq90))
    state.update(deterministic=det, selected_point=chosen, quantile_baseline=qbase, correction=corr,
                 const_band=dict(q50=cq50, q90=cq90, correction=ccorr))

    ref = dict(dist_median=float(np.median([r["dist_m"] for r in tr])), y_p90=float(np.quantile(ytr, 0.9)))
    ev_sel = evaluate(state, sel, ref, with_boot=False)
    ev_cal = evaluate(state, cal, ref, with_boot=False)
    ev_te = evaluate(state, te, ref, with_boot=True)
    Xte = X(te)
    cost = {n: dict(train_s=round(train_s[n], 3), best_iteration=best_iter.get(n), model_bytes=model_bytes(models[n]),
                    **latency(models[n], X(te, PREV_FEATURES) if n.startswith("PREV") else Xte)) for n in models}
    oct_shift = october(te)
    report = dict(
        phase="benchmark", benchmark_label="previously examined Jilin benchmark (exploratory)",
        task="acceptance-time ETA (not dynamic remaining-time ETA)",
        versions=versions(), seed=SEED, lgb_base=LGB_BASE, quant_base=QUANT_BASE, huber_alpha=HUBER_ALPHA,
        features=FEATURES, categorical=CATEGORICAL, dropped=dropped,
        splits={k: dict(rows=len(v), ds=[min(r["ds"] for r in v), max(r["ds"] for r in v)]) for k, v in
                (("train", tr), ("valid_sel", sel), ("valid_cal", cal), ("benchmark", te))},
        baselines=B.params(), selection=dict(valid_sel_metrics=sel_m, deterministic=det, selected_point=chosen,
                                             rule=why, quantile_baseline=qbase),
        calibration=dict(correction_min=round(corr, 2), constant_band=state["const_band"], calibration_rows=len(cal)),
        valid_sel=ev_sel, valid_cal=ev_cal, benchmark=ev_te, gates_benchmark=gates(ev_te, state), cost=cost,
        october_shift=oct_shift, reference_thresholds=ref, wall_s=round(time.perf_counter() - t_all, 1))
    os.makedirs(work, exist_ok=True)
    with open(os.path.join(work, "frozen_state.pkl"), "wb") as f:
        pickle.dump(dict(state=state, ref=ref), f)
    for n, m in models.items():
        if hasattr(m, "booster_"):
            m.booster_.save_model(os.path.join(work, f"{n}.lgb.txt"))
    os.makedirs(out, exist_ok=True)
    with open(os.path.join(out, "metrics_benchmark.json"), "w", encoding="utf-8") as f:
        json.dump(report, f, indent=1, default=_json)
    return report


def october(te):
    out = {}
    for m in ("09", "10"):
        rs = [r for r in te if r["ds"][:2] == m]
        y = Y(rs)
        out[m] = dict(n=len(rs), y_median=round(float(np.median(y)), 1), y_p90=round(float(np.quantile(y, .9)), 1),
                      **{f"mean_{f}": round(float(np.nanmean([r[f] for r in rs])), 2)
                         for f in ("dist_m", "active_tasks", "outstanding", "batch_size", "prior_accepts", "route_dist_m")},
                      couriers=len({r["courier"] for r in rs}),
                      new_courier_share=round(float(np.mean([r["courier_hist_n"] == 0 for r in rs])), 4))
    return out


def phase_holdout(path, work, out):
    with open(os.path.join(work, "frozen_state.pkl"), "rb") as f:
        fz = pickle.load(f)
    state, ref = fz["state"], fz["ref"]
    rows, dropped = load_city(path, "yt")
    ho = [r for r in rows if r["ds"] >= lp.TEST_FROM_DS]
    ev = evaluate(state, ho, ref, with_boot=True)
    y = Y(ho)
    shift = dict(holdout_y_quantiles={k: round(float(np.quantile(y, q)), 1) for k, q in (("p10", .1), ("p50", .5), ("p90", .9), ("p95", .95))},
                 holdout_means={f: round(float(np.nanmean([r[f] for r in ho])), 2) for f in ("dist_m", "active_tasks", "route_dist_m")},
                 new_courier_share=round(float(np.mean([r["courier_hist_n"] == 0 for r in ho])), 4))
    report = dict(phase="holdout", holdout_label="untouched Yantai chronological holdout (cross-city; scored once)",
                  task="acceptance-time ETA", versions=versions(), dropped=dropped, rows=len(ho),
                  ds=[min(r["ds"] for r in ho), max(r["ds"] for r in ho)], frozen_selection=dict(
                      deterministic=state["deterministic"], selected_point=state["selected_point"],
                      quantile_baseline=state["quantile_baseline"], correction_min=state["correction"]),
                  holdout=ev, gates_holdout=gates(ev, state), cross_city_shift=shift)
    os.makedirs(out, exist_ok=True)
    with open(os.path.join(out, "metrics_holdout.json"), "w", encoding="utf-8") as f:
        json.dump(report, f, indent=1, default=_json)
    return report


class _Zero:
    def predict(self, X):
        return np.zeros(len(X))


def _json(o):
    if isinstance(o, (np.bool_,)):
        return bool(o)
    if isinstance(o, (np.integer,)):
        return int(o)
    if isinstance(o, (np.floating,)):
        return float(o)
    return str(o)


if __name__ == "__main__":
    {"benchmark": phase_benchmark, "holdout": phase_holdout}[sys.argv[1]](*sys.argv[2:5])
