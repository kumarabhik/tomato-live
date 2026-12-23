# Batch 9: offline residual-ETA experiment (LaDe-D, Jilin)

**Status: research only. Not integrated into the service.**

## Provenance

- **Dataset:** Hugging Face `Cainiao-AI/LaDe`, revision `be2cec02775cafc8d52230303f32134382bcc50b`, file `delivery/delivery_jl.csv`.
  - sha256 `12e2cf4664dd5b4475d39dddee8872f5a03b3082f08f0eece7f103baee6c6e73`
  - 4,736,342 bytes
  - Downloaded 2026-12-23.
- **License:** the dataset card metadata says `apache-2.0`. The card text also says the data "can be used for research purposes".
  - We redistribute no data. Only the aggregate metrics in `lade_residual_eta.json` are committed.
  - The LaDe code repository (github.com/wenhaomin/LaDe @ 4d64660) has no license file, so none of its code was used.
- **Script:** `scripts/research/lade_residual_eta.py` (our own code), seed 20261223.
  - numpy 2.2.6, scikit-learn 1.9.0, Python 3.11.9, Windows host.
- **Citation:** Wu et al., "LaDe: The First Comprehensive Last-mile Delivery Dataset from Industry", arXiv:2306.10675.

## Design

- **Target:** `delivery_time - accept_time`, in minutes.
- **Prediction-time features only:**
  - Straight-line distance from the accept GPS fix to the stop.
  - Accept hour.
  - AOI type.
  - Number of packages the same courier accepted earlier that day.
- **Split:** temporal, by `ds`. Train covers 0513–0904 (23,091 rows); test covers 0905–1028 (7,309 rows).
- **Filtered rows:**
  - 948 with missing GPS.
  - 58 with a non-positive duration or one over 24 h.
  - 9 with an accept fix more than 50 km from the stop.

## Results (test set; absolute error in minutes)

| model | MAE | median | p90 | p95 | bias |
|---|---|---|---|---|---|
| B0 global median | 106.89 | 83.00 | 224.0 | 318.0 | −38.35 |
| B1 deterministic (143.3 min + 22.7 min/km) | 103.92 | 85.58 | 200.74 | 290.17 | −13.06 |
| R1 B1 + binned-median residual (96.3% coverage) | 98.21 | 70.25 | 211.70 | 296.53 | −28.79 |
| R2 B1 + gradient-boosted residual | 92.16 | 63.51 | 207.11 | 298.94 | −31.07 |

## Conclusion

1. **Mean and median improve, the tail does not.** The residual models cut MAE by 5–11% and median error by 18–26% versus the deterministic baseline. But p90 and p95 get *worse*, and the bias grows. Customer-visible ETA promises care most about the tail.
2. **The task does not transfer to food delivery.**
   - LaDe is parcel delivery. Couriers carry dozens of packages over multi-hour horizons, so the typical duration is about 2–3 h.
   - Tomato Live delivers food with 30 s offers, capacity 2 and horizons of about 10–40 min.
   - The dominant LaDe signal (queue position among many parcels) does not exist in our domain.
   - We make no claim that this model generalizes to food delivery.
3. **No usable in-domain training data.** Tomato Live has no real delivery history. Simulator deliveries are synthetic, and training on them would only learn the simulator.
4. **Decision: do not integrate.**
   - The service keeps the deterministic route-plan ETA (OSRM or the heuristic, plus dwell times), with `eta_predictions` recording predicted versus actual.
   - Revisit with a residual table, which is R1-style and dependency-free, once real food-delivery outcomes exist. Judge it on tail error, not only MAE.
