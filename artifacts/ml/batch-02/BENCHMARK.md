# ML batch 02: LightGBM ETA benchmark (ML-05 … ML-08)

**Research only.** Production Go code, routing, dispatch, payments, migrations and the frontend are unchanged. No model is exported or integrated.

- **Run:** local, CPU only, Claude-executed, with no independent verification.
- **Task:** acceptance-time ETA. The target is `delivery_time − accept_time` in minutes, predicted at accept time. Dynamic remaining-time ETA is **not** evaluated, so these results do not validate live ETA updates.
- **Sign convention:** bias = mean(prediction − actual). Negative means the model predicts too early, i.e. under-predicts. "Under-predicted" counts predictions below the actual value; "under by > 60 min" counts those more than 60 minutes too early.
- **Protocol:** selection rules and gates were frozen in `PROTOCOL.md`, commit `174969f`, before any result existed. Nothing was changed afterwards.

## Evaluation sets

| Set | Rows | Days | Status |
|---|---|---|---|
| Jilin train | 16,140 | 0513–0810 | fitting |
| Jilin valid_sel | 4,198 | 0811–0825 | early stopping and selection |
| Jilin valid_cal | 2,753 | 0826–0904 | P90 calibration only |
| **Jilin benchmark** | 7,309 | 0905–1028 | **previously examined** in batches 9 and ML-01…04. The results are **exploratory**. |
| **Yantai holdout** | 63,924 | 0905–1031 | **untouched**. Scored once with the frozen models. It is also cross-city. |

- **Yantai rows dropped by the batch-9 filters:** 2,288 missing GPS, 3,019 duration out of range, and 124 with GPS more than 50 km away.
- **Missing-GPS rows** are outside both evaluation sets. This applies in Jilin too (948 rows), so no model is evaluated on missing GPS.

## Selection (valid_sel, per the frozen rules)

- **Deterministic reference: SPEED** (historical per-courier pace). Validation MAE 89.7, the lowest of the three deterministic baselines.
- **Point candidate: direct LightGBM with Huber loss** (`DIRECT_lgbm_huber`). Validation MAE 82.13 was the lowest among the candidates whose RMSE, p90 and p95 were no worse than SPEED.
- **Quantile models:** these sit on the selected model's baseline. Because a direct model has no baseline of its own, they use the deterministic reference, SPEED. This is my reading of PROTOCOL §3 for a direct winner.

## Point results (minutes)

| # | Model | Benchmark MAE | RMSE | Median AE | p90 AE | p95 AE | Bias | Under-predicted | Under by > 60 min | Yantai MAE | Yantai p95 AE | Yantai bias |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | Global median | 107.66 | 146.92 | 82.00 | 232.00 | 326.00 | −46.35 | 56.0% | 38.5% | 133.02 | 395.0 | −76.95 |
| 2 | Historical SPEED (reference) | 94.63 | 133.12 | 70.36 | 199.21 | 294.34 | −25.37 | 48.5% | 30.8% | 127.57 | 317.3 | +16.69 |
| 3 | Distance-linear (B1) | 103.29 | 137.61 | 83.09 | 206.42 | 297.17 | −20.17 | 46.4% | 31.2% | 127.57 | 317.3 | +16.69 |
| 4 | ROUTE-aware | 104.41 | 137.00 | 86.06 | 202.39 | 290.42 | −14.52 | 45.5% | 30.4% | 125.40 | 322.4 | +1.49 |
| 5 | Previous residual (batch-9 R2, HGB L1) | 94.19 | 136.50 | 63.78 | 219.69 | 308.66 | −42.57 | 54.2% | 34.1% | 128.46 | 349.0 | −5.19 |
| 6 | Previous mean-residual trial (HGB L2) | 96.74 | 130.33 | 75.12 | 195.14 | 279.92 | −12.62 | 43.2% | 27.8% | 131.26 | 342.2 | +17.42 |
| 7a | Direct LightGBM, L2 | 98.93 | 128.30 | 81.19 | 191.02 | **259.98** | +14.16 | 34.9% | 21.4% | 128.88 | 308.2 | +32.09 |
| 7b | Direct LightGBM, L1 | 91.99 | 128.80 | 66.85 | 187.94 | 292.76 | −14.10 | 42.9% | 26.4% | **117.97** | 298.5 | +10.32 |
| **7c** | **Direct LightGBM, Huber (selected)** | 93.84 | 129.66 | 69.90 | 190.58 | 288.68 | −8.19 | 40.5% | 25.0% | 118.91 | **293.5** | +12.25 |
| 8 | Mean residual LightGBM, on ROUTE / SPEED / B1 | 96.22 / 94.94 / 95.70 | 127.17 / 130.14 / **126.74** | 77.3 / 72.5 / 76.9 | 192.1 / 187.3 / **185.6** | 262.5 / 282.4 / 263.2 | +7.4 / −2.6 / +3.4 | | | 126.46 / 134.00 / 135.07 | 312.3 / 325.1 / 329.5 | +43.6 / +34.3 / +57.4 |
| 9 | Median residual LightGBM, on ROUTE / SPEED / B1 | **90.11** / 92.13 / 93.51 | 127.04 / 133.24 / 128.74 | **64.8** / 64.8 / 69.9 | 187.2 / 198.8 / 189.3 | 287.6 / 305.2 / 285.7 | −15.9 / −24.4 / −8.1 | | | 118.92 / 125.22 / 127.92 | 313.4 / 329.4 / 319.7 | +13.6 / +12.0 / +37.6 |
| 10 | Huber residual LightGBM, on ROUTE / SPEED / B1 | 95.66 / 94.88 / 95.55 | 129.44 / 133.42 / 130.36 | 74.0 / 69.5 / 73.0 | 190.4 / 198.5 / 189.8 | 273.4 / 301.1 / 285.7 | −2.4 / −11.7 / −6.9 | | | 126.78 / 128.49 / 134.52 | 308.9 / 324.5 / 331.7 | +38.1 / +22.7 / +54.9 |
| 11 | Quantile P50 used as a point | 92.78 | 135.43 | 62.37 | 208.89 | 310.90 | −33.31 | 54.2% | 31.1% | — | — | — |

- On Yantai the SPEED reference is identical to B1: none of the Yantai couriers appear in Jilin's history, so SPEED falls back to its global fit.
- The full metrics for every model and set, including under-prediction rates, are in `metrics.json`. The ML-01 mean-residual reference reproduces in the new harness: row 6 has the same model and features as `R2_l2_diag`, fitted on train only.

### Point gates for the selected Huber model vs SPEED (PROTOCOL §4)

| Gate | Benchmark (exploratory) | Yantai holdout |
|---|---|---|
| MAE improves by at least 5% | **FAIL: 0.8%** (bootstrap ΔMAE −0.79, CI [−3.50, 1.67]) | **PASS: 6.8%** (ΔMAE −8.64, CI [−9.87, −7.44]) |
| No RMSE regression | PASS (129.66 vs 133.12; ΔRMSE CI [−6.43, −0.60]) | PASS (155.16 vs 163.45) |
| No p90 / p95 AE regression | PASS (190.6 / 288.7 vs 199.2 / 294.3) | PASS (241.3 / 293.5 vs 253.9 / 317.3) |
| No severe subgroup deterioration | PASS | PASS. Worst case: active_1 MAE +9.1%, below the 10% threshold. |
| **Overall** | **FAIL** | **PASS** |

**Against the previous residual model (batch-9 R2):**
- Benchmark: MAE 93.84 vs 94.19 (CI includes 0); p95 288.7 vs 308.7 (Δ −21.8, CI [−35.2, −10.6]).
- Yantai: MAE 118.9 vs 128.5 (CI [−11.0, −8.1]); p95 293.5 vs 349.0.

The bootstrap resamples courier-day clusters: 429 on the benchmark, 4,500 on Yantai, 1,000 resamples each.

## Quantile results (residual on SPEED; calibrated on valid_cal)

| | Benchmark | Yantai |
|---|---|---|
| Crossing rate before correction | 1.35% | 0.53% |
| Calibration correction (from 2,753 cal rows) | +75.5 min | (same frozen value) |
| P50 coverage | 0.458 | 0.584 |
| P90 coverage, raw | 0.790 | 0.806 |
| **P90 coverage, calibrated** | **0.898** | **0.887** |
| Pinball loss P50 / P90 (calibrated) | 46.39 / 27.85 | 63.16 / 34.56 |
| Mean P90 − P50 width (constant-offset band) | 191.4 (201.7) | 212.0 (201.8) |
| Gate: coverage 0.85–0.95 | PASS | PASS |
| Gate: not wider than the constant band | PASS | **FAIL** (212.0 > 201.8) |
| Gate: no subgroup (n ≥ 200) below 0.75 | **FAIL**: long deliveries 0.326 | **FAIL**: long deliveries 0.526 |
| **Overall** | **FAIL** | **FAIL** |

- **P95 absolute error and P90 arrival time are separate metrics.** The first is a property of the point model's errors. The second is an estimated quantile, reported as coverage.
- **The long-delivery failure is partly structural.** That subgroup is selected on the label (y ≥ the train p90 of 363 min), so any conditional P90 under-covers it. The gate was nevertheless frozen as written, and it fails. Details are in `CALIBRATION.md`.

## Decision

**No candidate is adopted.**
- **Point model:** the selected direct Huber model fails the 5% MAE gate on the frozen benchmark, although it passes every point gate on the untouched Yantai holdout. Because the protocol requires the gates to hold on the benchmark, it is **not adopted**. It is the **recommended candidate for any further evaluation**, chiefly for its consistent tail gains (see `MODEL_CARD.md`).
- **Quantile model:** it fails on both sets (long-delivery coverage, and on Yantai the width).
- **Rejected alternatives** (with reasons in `MODEL_CARD.md`):
  - L2 models: the best benchmark RMSE and p95, but large positive cross-city bias of +32 to +57 min.
  - The median residual on ROUTE: the best benchmark MAE (90.11), but not the validation choice. It is not swapped in after the results; the tradeoff is reported instead.
  - Residuals on SPEED: weak cross-city transfer.
  - The previous R2: worse tails.

No accuracy claim transfers from Chinese parcel delivery (multi-hour horizons) to Tomato Live food delivery (minutes) without target-domain evidence. Production keeps the deterministic route-plan ETA.

## Other analyses

- Subgroups and the October shift: `SUBGROUPS.md`.
- Calibration details: `CALIBRATION.md`.
- Features: `FEATURES.md`.
- Configuration, versions and seeds: `training_config.json`.
- Model card: `MODEL_CARD.md`.

## Cost (CPU, n_jobs = 1)

| Model | Train time | Trees (early stop) | Model size | Batch inference | Single-row inference |
|---|---|---|---|---|---|
| Direct LightGBM, Huber | 0.44 s | 253 | 690 KB | 13.9 µs/row | 0.47 ms |
| Mean residual on ROUTE | 0.27 s | 164 | 414 KB | 10.6 µs/row | 0.44 ms |
| Q50 / Q90 | 0.49 / 0.47 s | 300 | 850 / 854 KB | 18–19 µs/row | 0.48 ms |
| Previous R2 (HGB) | 2.39 s | — | 205 KB (pickled) | 1.6 µs/row | 1.79 ms |

- The cost of every model is in `metrics.json` under `benchmark.cost`.
- The whole benchmark phase took 21 s of wall time, and the Yantai phase 46 s.

## Reproduce

Data and weights stay local (LaDe terms). Use the pinned files from `training_config.json`.

```sh
python -I scripts/research/lade_ml.py benchmark <delivery_jl.csv> <work_dir> <out_dir>
python -I scripts/research/lade_ml.py holdout   <delivery_yt.csv> <work_dir> <out_dir>
python -I -m pytest -q scripts/research/
```

The two phase reports were merged into `metrics.json` as its `benchmark` and `holdout` keys.
