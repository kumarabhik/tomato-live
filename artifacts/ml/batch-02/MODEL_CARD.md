# Preliminary model card: LaDe acceptance-time ETA (research candidate, NOT adopted)

| | |
|---|---|
| Candidate | `DIRECT_lgbm_huber`: LightGBM regressor, Huber loss (alpha = 60 min) |
| Status | **Not adopted.** It fails the 5% MAE gate on the frozen Jilin benchmark, and passes every point gate on the untouched Yantai holdout. Research only; not exported or integrated. |
| Intended use | An offline research comparison of acceptance-time ETA on parcel data. **Not** for Tomato Live production, the evaluator mode or customer-facing ETAs. |
| Task | Predict `delivery_time − accept_time` (minutes) at accept time. This is not a dynamic remaining-time ETA. |
| Training data | LaDe-D Jilin (`Cainiao-AI/LaDe` rev `be2cec0`, Apache-2.0 card, research use), 0513–0810, 16,140 rows; early stopping on 0811–0825 |
| Evaluation | Jilin 0905–1028 (7,309 rows; **previously examined**; exploratory) and Yantai 0905–1031 (63,924 rows; untouched; cross-city; scored once) |
| Features | the 12 accept-time features in `FEATURES.md` |
| Configuration | `training_config.json`: owner's starting parameters, 253 trees after early stopping, seed 42, CPU, deterministic |
| Cost | 0.44 s to train; 690 KB; about 14 µs per row in batch, 0.47 ms for a single row |
| Weights | local only, never committed (LaDe terms) |

## Performance (minutes; bias = prediction − actual)

| | MAE | RMSE | p95 AE | Bias | Long-delivery MAE |
|---|---|---|---|---|---|
| Jilin benchmark: candidate | 93.84 | 129.66 | 288.68 | −8.19 | 249.2 |
| Jilin benchmark: SPEED reference | 94.63 | 133.12 | 294.34 | −25.37 | 272.5 |
| Yantai holdout: candidate | 118.91 | 155.16 | 293.48 | +12.25 | 200.2 |
| Yantai holdout: SPEED reference (equal to B1 here) | 127.57 | 163.45 | 317.26 | +16.69 | 212.0 |

**Why it is the recommended candidate for further evaluation:**
- It was chosen by the frozen validation rule.
- It is one of only three candidates that are never worse than the reference on MAE, RMSE, p90 or p95 on either set. The other two are direct L1 and median residual on ROUTE.
- Of those three, it has the smallest benchmark bias (−8.2, against −14.1 and −15.9) and the best Yantai p95 (293.5).
- Its gains over the reference are significant on Yantai. On the benchmark, only the RMSE gain is significant; the MAE and p95 intervals include 0.

## Rejected alternatives

| Alternative | Reason |
|---|---|
| L2 (mean) models, direct and residual | Best benchmark RMSE and p95 (e.g. direct L2 p95 260.0). But they over-predict cross-city: Yantai bias +32 to +57. Benchmark MAE is no better than SPEED. |
| Median residual on ROUTE | Best benchmark MAE (90.11, 4.8% under SPEED: still below the 5% gate) and median error. It was not the validation choice (valid MAE 85.61 vs 82.13) and is not swapped in after seeing the benchmark. Bias −15.9. |
| Residuals on SPEED | Per-courier pace overfits Jilin couriers; they transfer worst to Yantai (MAE 125–134). |
| Previous residual (batch-9 R2) | Similar MAE, but clearly worse tails: p95 +20 on the benchmark and +56 on Yantai. Strong under-prediction bias (−42.6). |
| Quantile P50/P90 on SPEED | Calibrated overall coverage 0.89–0.90, but long-delivery coverage is 0.33 / 0.53, and on Yantai the band is wider than a constant band. Quantile gate FAIL. |

**Preferred integration path (ML-06 intent).** A residual model was the owner's preferred integration shape. The frozen selection picked a direct model instead. In the residual family, the best cross-city choices were L1 and Huber on ROUTE: Yantai MAE 118.9 and 126.8. Any future integration candidate should be chosen again on target-domain validation data.

## Limitations and risks

- **Domain.** These are Chinese parcel deliveries with multi-hour horizons. **No accuracy claim transfers to Tomato Live food delivery** (minutes, capacity 2, 30 s offers) without target-domain evidence.
- **Evaluation sets.** The Jilin benchmark was examined before, so its numbers are exploratory. The only untouched evidence is the Yantai holdout, which is also cross-city.
- **Long deliveries.** They stay badly under-predicted (about −200 min), with low P90 coverage.
- **Single-task orders.** These are the most food-like subgroup, and the model is weakest there (Yantai MAE +9.1% versus SPEED).
- **October shift.** It is unexplained by the features.
- **Missing GPS.** Rows with missing GPS are excluded, so the model is untested on them.
- **Uncertainty.** One seed and one split per city. The bootstrap intervals are clustered by courier-day, but do not cover model-training variance.
- **Hyperparameters.** No hyperparameter search was run, beyond the objective comparison and early stopping.
- **Governance.** If this is ever revisited, it must stay optional or shadow-only, off in evaluator mode, and come with recalibration and subgroup monitoring on target data (ROADMAP constraints; ML-09 and later need owner approval).
