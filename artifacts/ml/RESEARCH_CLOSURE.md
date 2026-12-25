# LaDe ETA research: closure (ML-09 … ML-12)

**Decision: no model adopted.** Tomato Live keeps its deterministic ETA (OSRM or the built-in heuristic, plus dwell times, from the route-aware plan). Production code was never changed by this research.

- **Owner approvals:** ML-01…04 at `4857fcd`, ML-05…08 at `ee9c53d`. The owner accepted the non-adoption, and the frozen gates were not changed.
- **Evidence:**
  - `artifacts/P5/batch-09/ml/`: the first experiment;
  - `artifacts/ml/batch-01/`: reproduction, provenance, snapshots and baselines;
  - `artifacts/ml/batch-02/`: `PROTOCOL.md`, `BENCHMARK.md`, `MODEL_CARD.md`, `SUBGROUPS.md`, `CALIBRATION.md`, `FEATURES.md`, `metrics.json`, `training_config.json`.

## What was done and found

- **Frozen selection protocol.**
  - Selection rules and gates were committed in `174969f` before any ML-05…08 result existed, and were not changed afterwards.
  - Selection used only Jilin validation days. P90 calibration used a separate, later validation slice.
- **Jilin benchmark limitations.** The 7,309 Jilin test rows had been examined in batch 9 and ML-01…04. Their results are therefore exploratory, not an unseen test.
- **Fresh Yantai holdout.** 63,924 Yantai rows (0905–1031), from a different city.
  - Before the freeze, only the header, day range and row count were inspected.
  - The holdout was scored once with the frozen models.
  - Its cross-city shift is reported separately (Yantai durations are longer: median 202 vs 182 min).
  - It is now spent: it is no longer untouched for future work.
- **Point results:** the selected model (direct LightGBM, Huber loss) against the SPEED reference.

  | | Jilin benchmark | Yantai holdout |
  |---|---|---|
  | MAE gain | **0.8%** | **6.8%** |
  | ΔMAE, 95% CI (courier-day cluster bootstrap) | −3.50 … +1.67 min | −9.87 … −7.44 min |
  | ΔRMSE, 95% CI | −6.43 … −0.60 | −9.72 … −6.85 |
  | p90 AE: candidate vs SPEED | 190.6 vs 199.2 | 241.3 vs 253.9 |
  | p95 AE: candidate vs SPEED | 288.7 vs 294.3 | 293.5 vs 317.3 (ΔCI −28.7 … −18.9) |

  Compared with the previous residual model, p95 improves by about 22 min on Jilin and about 56 min on Yantai.
- **Quantile calibration.**
  - Calibrated P90 coverage is 0.898 on Jilin and 0.887 on Yantai, and the raw crossing rate was 1.35%.
  - The model fails the frozen quantile gate. Coverage on the longest deliveries is 0.33 on Jilin and 0.53 on Yantai. On Yantai the band is also wider than a constant-offset band.
  - P50 is miscalibrated in opposite directions in the two cities.
- **Observed-outcome subgroups.** The "longest deliveries" subgroup is defined by the actual outcome (y at or above the train p90). Any conditional P90 will under-cover a group selected for having large outcomes, so low coverage there partly reflects how the group is defined, not only the model. The frozen gate still counts it, and the gate was **not** changed.
  - A fairer future check would use subgroups defined by features known at prediction time, such as predicted long jobs, load or distance.
- **October distribution shift (Jilin).**
  - The median duration rose from 175 to 236 min, while load and distance fell.
  - The features do not explain it, and every model under-predicts October (bias −72 to −100).
  - Yantai shows no such jump.
- **Weakness on single-task orders.** Single-task orders are the most food-delivery-like case, and the model is weakest there: on Yantai, MAE is 9.1% worse than SPEED and bias is −63.6.
- **Long deliveries.** They are improved but still under-predicted by about 200–250 min in every model.

## Why production adoption was rejected

1. The selected model fails the frozen 5% MAE gate on the Jilin benchmark, and the protocol requires it to pass there.
2. The quantile model fails its gate on both sets.
3. **Domain mismatch.** LaDe is Chinese parcel delivery with multi-hour horizons and dozens of parcels per courier. Tomato Live delivers food in minutes, with capacity 2 and 30 s offers. No accuracy claim transfers without target-domain evidence.
4. The weakest subgroup (single-task orders) is the one closest to food delivery.
5. Tomato Live has no real delivery history to validate or recalibrate on. Simulator outcomes are synthetic.

## Ticket closure

- **ML-09: DEFERRED.** FDNET-inspired route-conditioned features and M2G4RTP-inspired spatial features are not attempted. They could be investigated after obtaining relevant target-domain data **and** another fresh holdout, since Yantai has now been used.
- **ML-10: NOT ADOPTED.** No production model integration.
- **ML-11: NOT APPLICABLE.** There is no adopted model, so there is no inference path, fallback, stale-assignment fencing or inference limit to verify. The deterministic ETA, OSRM routing and route-aware planning stay unchanged, and no model metrics were added.
- **ML-12: DONE.** This document, plus the batch-02 benchmark and model card.

## Requirements for future work (target domain)

- **Data.** Real Tomato Live food-delivery outcomes collected by the existing `eta_predictions` table (predicted vs actual), across restaurants, hours and load levels, and including single-task orders.
- **Fresh holdout.** A new chronological holdout that is never examined before a protocol is frozen.
- **Task.** Dynamic remaining-time ETA, re-predicted as the rider moves, needs rider-position snapshots after acceptance. LaDe's acceptance-time data cannot validate it.
- **Gates.** Keep tail- and bias-aware gates, and check subgroup calibration on subgroups defined at prediction time.
- **Rollout.** Any adopted model must stay optional or shadow-only, be off in evaluator mode, be recalibrated on target data, and have fallback to the deterministic ETA (ROADMAP constraints).
