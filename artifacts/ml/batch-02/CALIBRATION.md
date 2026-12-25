# Calibration analysis (ML-07)

## Procedure (frozen in PROTOCOL.md)

1. P50 and P90 residual LightGBM models (quantile objective; 300 trees; learning rate 0.03; 31 leaves; seed 42) are fitted on **Jilin train only**. Their target is the residual against SPEED, the deterministic reference, because the selected point model is direct.
2. The raw quantiles are `raw_pq = SPEED + model_q(X)`. The crossing rate (`raw_p90 < raw_p50`) is recorded **before** any correction: 1.35% on the benchmark and 0.53% on Yantai.
3. **Calibration set:** `valid_cal`, Jilin 0826–0904, 2,753 rows. These rows are chronologically after train and valid_sel, and before the benchmark. No model is trained or tuned on them.
4. `correction = quantile₀.₉(y_cal − raw_p90_cal)` = **+75.5 min**.
5. The final quantiles are `p50 = max(0, raw_p50)` and `p90 = max(p50, raw_p90 + correction)`.
6. **Reference band.** A constant offset on the same SPEED baseline: train residual quantiles 0.5 = −22.0 and 0.9 = +139.0, calibrated the same way (correction +40.8). Its width is 201.7–201.8 min.

`test_calibration_uses_only_calibration_rows` checks that the correction depends only on calibration labels and raw calibration predictions. `test_noncrossing_quantiles_and_crossing_rate` checks the ordering and clipping.

## Results

| | Benchmark (exploratory) | Yantai (untouched) |
|---|---|---|
| Raw P90 coverage | 0.790 | 0.806 |
| Calibrated P90 coverage | **0.898** | **0.887** |
| P50 coverage | 0.458 | 0.584 |
| Model width, mean / median | 191.4 / 190.4 | 212.0 / 204.8 |
| Constant-band width | 201.7 | 201.8 |
| Constant-band P90 coverage | 0.890 | 0.879 |
| Pinball P90: model vs constant band | 27.85 vs 29.34 | 34.56 vs 33.70 |

## Interpretation

- **Overall coverage.** The conformal-style shift brings P90 coverage into the 0.85–0.95 target on both sets. Without it, coverage would be about 0.79–0.81, as the 1.35% raw crossing rate and the raw coverage show.
- **Benchmark.** The model band is about 5% narrower than the constant band, and its pinball loss is lower. That is a small but real gain from conditioning.
- **Yantai.** The model band is **wider** than the constant band and has **worse** pinball loss. The conditional spread learned in Jilin does not transfer across cities, so the width gate fails there.
- **Subgroup calibration fails for long deliveries:** coverage 0.33 on the benchmark and 0.53 on Yantai. The October benchmark rows are at 0.76.
  - Long-delivery coverage is low by construction: that subgroup is selected on the label.
  - October reflects the unexplained distribution shift (see `SUBGROUPS.md`).
  - Single-task orders reach 0.80 on the benchmark and 0.85 on Yantai.
- **P50 is miscalibrated** in different directions in the two cities: 0.46 in Jilin (predicts too early) and 0.58 in Yantai (too late). That is the same drift and cross-city bias the point models show.

**Verdict: quantile gate FAIL on both sets** (PROTOCOL §4).

A P90 here is an estimated quantile, not a guarantee. Any future target-domain use would need recalibration on target-domain data, and calibration monitored per subgroup.
