# ML batch 02 protocol (FROZEN before any ML-05 … ML-08 result was produced)

This file, `scripts/research/lade_ml.py` and its tests were committed **before** the benchmark phase ran. Any later change to selection rules or gates would show in git history and must be reported as a deviation.

## 1. Data and labels

**Task: acceptance-time ETA.**
- Prediction time is the courier's `accept_time`.
- y = `delivery_time − accept_time` (minutes).
- Dynamic remaining-time ETA, re-predicted as a delivery progresses, is **not** evaluated. These data do not validate continuous live ETA updates.

**Jilin (`delivery_jl.csv`, sha256 `12e2cf46…6e73`), from the ML-03 snapshots and features:**
- `train` 0513–0810;
- `valid_sel`: the first 15 validation days (0811–0825), used for early stopping and model selection;
- `valid_cal`: the last 10 validation days (0826–0904), used **only** for P90 calibration. No model is trained or tuned on these labels;
- `benchmark`: 0905–1028, 7,309 rows. These are the batch-9 test rows. They have been **examined in earlier batches**, so they are labelled "previously examined benchmark" and the results are **exploratory**.

**Yantai holdout (`delivery_yt.csv`, same pinned revision `be2cec0`, same dataset card):**
- Holdout rows are ds ≥ 0905.
- Before the freeze, only the header, the date range and the row count were inspected. No label has been looked at.
- It is scored **once**, after the benchmark phase, with the frozen models. There is no refitting and no tuning.
- Yantai rows before 0905 serve only as causal courier history for features. They are never training labels.
- This is a cross-city holdout: chronologically after all training data, from a different city. Its shift is reported separately.

**Filters** are the batch-9 rules: GPS missing, GPS more than 50 km away, duration outside (0, 24 h]. Missing-GPS rows are therefore outside the benchmark, and their count is reported.

## 2. Features (exact schema, `lade_ml.FEATURES`)

| Feature | Definition (known at accept time) |
|---|---|
| `dist_m` | straight-line distance, accept fix to the stop |
| `hour` | accept hour |
| `aoi_type` | stop area type (categorical) |
| `prior_accepts` | packages this courier accepted strictly earlier that day |
| `batch_size` | packages accepted in the same minute |
| `outstanding` | accepted earlier and not delivered strictly before *t* |
| `route_dist_m`, `stops_before` | greedy nearest-neighbour route over the outstanding and same-batch stops |
| `courier_hist_n`, `courier_hist_mean_y`, `courier_hist_min_per_km` | the courier's deliveries completed **before the start of the row's day**. NaN, which is LightGBM's native missing value, when there are none |
| `active_tasks` | `outstanding + batch_size` |

## 3. Models and selection (valid_sel only)

- **Baselines,** fitted on train only:
  - global median;
  - historical SPEED (per-courier intercept and pace, with at least 30 rows, else global);
  - distance-linear (batch-9 B1);
  - ROUTE-aware;
  - previous residual (batch-9 R2: HGB, L1, on B1);
  - previous mean-residual trial (the same with L2).
- **ML-05, direct LightGBM:** objectives `regression`, `regression_l1` and `huber`.
  - The huber alpha is fixed at 60 min a priori.
  - The owner's starting parameters are used, with `n_estimators` 300 as a cap and early stopping (30 rounds) on valid_sel.
  - CPU, seed 42, `deterministic=True`.
- **ML-06, residual LightGBM:** the same three objectives, each on ROUTE-aware, SPEED and B1. predicted = max(0, baseline + predicted residual).
- **ML-07, quantile residual LightGBM:** P50 and P90 with the owner's configuration (300 trees, no early stopping), on the baseline of the selected point model.
  - The crossing rate is recorded before correction.
  - correction = quantile₀.₉(y_cal − raw_p90_cal).
  - p50 = max(0, ·) and p90 = max(p50, raw_p90 + correction).
  - **Width reference:** a constant-offset band on the same baseline (train residual quantiles 0.5 and 0.9, calibrated the same way).
- **Selection rules:**
  - The **deterministic reference** is the deterministic baseline (B1, SPEED, ROUTE) with the lowest valid_sel MAE.
  - The **point candidate** is the direct or residual LightGBM model with the lowest valid_sel MAE among those whose valid_sel RMSE, p90 AE and p95 AE are all no worse than the deterministic reference. If none qualifies, take the lowest valid_sel p95 AE.

## 4. Gates (applied mechanically to the benchmark, then once to the Yantai holdout)

**Point candidate, versus the deterministic reference:**
1. MAE improves by at least 5% relative.
2. No RMSE regression.
3. No p90 AE regression and no p95 AE regression.
4. No severe subgroup deterioration. Severe means: a subgroup with n ≥ 200 where the candidate's MAE is more than 10% worse than the reference.

**Quantile model:**
1. Empirical P90 coverage between 0.85 and 0.95.
2. Mean P90 − P50 width no larger than the constant-offset band's width.
3. No subgroup with n ≥ 200 whose P90 coverage is below 0.75.

**Subgroups:**
- active tasks 1, 2 and more than 2;
- distance below or at least the train median;
- new courier (no history) versus known courier;
- each month;
- long deliveries: y at or above the train p90.

**Other comparisons:** the selected model is also compared with the previous residual model. The paired bootstrap uses 1,000 resamples of courier-day clusters, seed 42.

A model that improves MAE but fails a tail gate is **not** adopted. When different candidates win on different metrics, the tradeoff is reported. These gates are **not** changed after the results.
