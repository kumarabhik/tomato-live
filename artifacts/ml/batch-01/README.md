# ML batch 01: LaDe preparation (ML-01 … ML-04)

**Status: research only.** Nothing here touches the production ETA, dispatch, routing or payments. No LightGBM model was trained.

- **Run:** branch `ml/batch-01`, local and Claude-executed, with no independent verification. Nothing was pushed, published or deployed.
- **Environment:** Python 3.11.9, numpy 2.2.6, scikit-learn 1.9.0, pandas 3.0.3 (audit only) and pytest 8.3.3, on a Windows host.
- **Seed:** 20261223, the batch-9 seed.
- **Spec note:** no ticket-level ML specification beyond the roadmap lines was found in this session's record. The work follows the owner's 8 focus points from the batch-01 authorization.

## Files

| File | What it is |
|---|---|
| `scripts/research/lade_residual_eta.py` | The batch-9 experiment, unchanged. It is reused here, and its helpers are imported. |
| `scripts/research/lade_prep.py` | ML-03: leakage-free chronological snapshots (our own code). |
| `scripts/research/lade_baselines.py` | ML-04 baselines and the ML-01 tail analysis (our own code). |
| `scripts/research/test_lade_prep.py` | Preprocessing and leakage-guard tests: 10 of 10 pass. |
| `ml01-repro-batch9.json` | Output of the unchanged batch-9 script, re-run. |
| `snapshot-manifest.json` | Row counts, day ranges and the sha256 of each snapshot file. The files themselves are not committed. |
| `dataset-sha256.txt` | Hashes of the downloaded dataset file and its dataset card. |
| `baselines.json` | Matched baseline metrics, fitted coefficients and the tail analysis. |

**To reproduce:**

```sh
python -I scripts/research/lade_residual_eta.py <delivery_jl.csv> <out>
python -I scripts/research/lade_prep.py <delivery_jl.csv> <snapdir>
python -I scripts/research/lade_baselines.py <snapdir> <out.json>
python -I -m pytest -q scripts/research/test_lade_prep.py
```

Keep `<out>` and `<snapdir>` outside the repository.

## ML-02: dataset access, permissions and provenance (VERIFIED)

- **Source:** Hugging Face `Cainiao-AI/LaDe`, pinned revision `be2cec02775cafc8d52230303f32134382bcc50b`, file `delivery/delivery_jl.csv` (the Jilin subset of LaDe-D). Downloaded 2026-12-25 into a scratch directory outside the repository.
- **Integrity:** sha256 `12e2cf4664dd5b4475d39dddee8872f5a03b3082f08f0eece7f103baee6c6e73`, 4,736,342 bytes. This is identical to the batch-9 record. The file has 31,415 rows, 163 days (0512–1028) and 57 couriers.
- **Permissions:**
  - The card at the same revision (sha256 `f0513005…90c`) declares `license: apache-2.0` and says "LaDe can be used for research purposes."
  - The LaDe code repository has no license file, so none of its code was used or copied.
  - **No raw data, snapshots or model weights are committed or redistributed.** Only aggregate metrics, hashes and counts are.
- **Citation:** Wu et al., "LaDe: The First Comprehensive Last-mile Delivery Dataset from Industry", arXiv:2306.10675.

## ML-01: reproduction and tail-error investigation (VERIFIED)

**Reproduction.** Re-running the unchanged batch-9 script on the verified file gives output that is **identical** to the committed `artifacts/P5/batch-09/ml/lade_residual_eta.json`, field for field apart from the file path. Its R2 has MAE 92.16, median 63.51, p90 207.11 and p95 298.94.

**Data audit of the batch-9 features.**
- 78% of rows (24,633) share their accept minute with another package from the same courier.
- Batch 9's `queue` feature was the rank within a sort, so ties were broken by file order. Within ties, file order is uncorrelated with delivery order (mean r = −0.02 over 4,200 tie groups). So it was **noise, not leakage**.
- The new `prior_accepts` counts only packages accepted strictly earlier, and `batch_size` carries the tie information.
- The duration filter (0 < y ≤ 24 h) uses the label. It removes 58 rows, and it is kept only so the test rows match batch 9.

**Why the residual models made p90 and p95 worse** (`baselines.json` → `tail`):
1. **Loss choice: the main cause.**
   - The B1 residual on training data is right-skewed: mean 0.0, **median −31.0 min**, skew 1.34.
   - R2 used `absolute_error`, which fits the conditional *median* of the residual. That moves every prediction down by about 30 min: bias −31.3, against −13.1 for B1.
   - It also adds under-prediction of long jobs: 30.7% of test jobs are under-predicted by more than 60 min, against 29.6% for B1.
   - The same model with `squared_error` (diagnostic `R2_l2_diag`, not a candidate) has bias −2.6 and **the best tail so far**: p90 191.8, p95 270.7, p99 428.9. Its median error (75.8) is worse.
   - So the mean/median gains and the tail losses are a property of the loss function, not of the features.
2. **The features cannot explain long jobs.** Every model under-predicts the longest quintile by about 200–225 min (true median 395 min) and over-predicts the shortest. Distance, hour, AOI and the queue explain little of the variance in multi-hour parcel jobs.
3. **Temporal drift makes it worse.**
   - Test durations are longer than training durations: median 182 vs 171, p95 489 vs 456.
   - October's median is 236 min, against 153–190 in May–September.
   - A model fitted on earlier months under-predicts the later tail.

**Implication for ML-05+.** Judge models on the tail and on bias, and not only on MAE. Treat quantile (P50/P90) residual models as the principled answer to point 1. Monitor drift with a chronological validation split, which the snapshots now provide.

## ML-03: leakage-free chronological snapshots (VERIFIED)

- **Snapshot:** one package at its accept time *t*. Every feature uses only information available at *t*:
  - straight-line distance from the accept fix, accept hour, AOI type;
  - `prior_accepts` (strictly before *t*);
  - `batch_size` (accepted at exactly *t*);
  - `outstanding`: accepted before *t* and not delivered strictly before *t*. A delivery at *t* is not yet known;
  - a greedy nearest-neighbour route over the outstanding and same-batch stops, using coordinates only. This gives `route_dist_m` and `stops_before`.
- **Split:** chronological, by whole days, with no day shared between splits.

| Split | Days | ds range | Rows |
|---|---|---|---|
| train | 87 | 0513–0810 | 16,140 |
| valid | 25 | 0811–0904 | 6,951 |
| test | 49 | 0905–1028 | 7,309 (exactly the batch-9 test rows) |

- **History guard:** history-derived statistics (SPEED) use only rows delivered strictly before the first test minute. For this file the guard excluded 0 rows: no package was accepted before the test period and delivered inside it. The tests cover that case anyway.
- **Tests (10 of 10 pass):**
  - the batch-9 filters;
  - tie-strict `prior_accepts` and `batch_size`;
  - `outstanding` uses only deliveries known strictly before *t*;
  - a row's features do not change when future rows change;
  - a row's own outcome does not affect its features;
  - nearest-neighbour route correctness;
  - the split is chronological and disjoint, and keeps the batch-9 test days;
  - the history boundary excludes outcomes still pending at the boundary;
  - deterministic snapshot hashes;
  - the baseline metric sign convention, and SPEED using only its history argument.

## ML-04: matched baselines (VERIFIED)

All models are fitted on train+valid (23,091 rows, exactly the batch-9 training rows) and scored on the same 7,309 test rows. Values are absolute error in minutes, except bias, which is prediction minus actual. "Under-predicted by over 60 min" is the share of test jobs.

| Model | MAE | Median | p90 | p95 | p99 | Bias | Under-predicted by over 60 min |
|---|---|---|---|---|---|---|---|
| B0 global median | 106.89 | 83.00 | 224.00 | 318.00 | 479.00 | −38.35 | 36.5% |
| SPEED (historical per-courier pace) | 97.81 | 70.68 | 200.61 | 325.11 | 496.62 | −20.13 | 28.4% |
| B1 distance-linear (batch 9) | 103.92 | 85.58 | 200.74 | 290.17 | 439.94 | −13.06 | 29.6% |
| ROUTE-aware (nearest-neighbour route km + stops before) | 105.15 | 88.40 | **199.69** | **284.62** | **431.89** | **−8.03** | 29.0% |
| R1 binned residual (previous experiment, strict queue) | 98.50 | 70.95 | 212.52 | 298.96 | 455.74 | −28.58 | 31.8% |
| R2 HGB residual, L1 (previous experiment, strict queue) | **92.67** | **64.02** | 209.46 | 297.06 | 457.39 | −31.26 | 30.7% |
| *diagnostic: R2 with L2 loss* | 96.61 | 75.77 | 191.79 | 270.72 | 428.93 | −2.62 | 25.2% |

**Notes on the table:**
- **B0 and B1 match batch 9 exactly.**
- **R1 and R2 differ slightly** from batch 9 (R2 MAE 92.67 vs 92.16), only because the tie-broken queue was replaced by the strict `prior_accepts`. The exact batch-9 numbers are reproduced in `ml01-repro-batch9.json`.
- **Fitted coefficients:**
  - B1: 143.3 min plus 22.7 min/km.
  - ROUTE: 157.0 min, plus 14.5 min per route-km, plus **−1.66 min per stop before**.

  The negative stop coefficient suggests that LaDe parcel durations are not driven by visiting order. Couriers clear AOI clusters in practice, and the duration is dominated by the dispatch-to-delivery horizon. This is one more reason LaDe does not transfer to food-delivery routing.
- **SPEED coverage:** 32 couriers had their own fit (at least 30 history rows), covering 94.5% of test rows. The rest use the global fit.
- **Bar for ML-05+:** the deterministic tail bar is ROUTE-aware (p95 284.6). The central bar is SPEED (median 70.7). The previous-experiment bar is R2 (MAE 92.7). A learned model must beat these on the same rows, and must not make p90, p95 or bias worse.

## Limitations

- LaDe is parcel delivery over multi-hour horizons. Nothing here establishes food-delivery accuracy, and nothing is integrated (the ROADMAP constraints still hold).
- There is one city subset and one chronological split, with no confidence intervals yet; ML-08 is meant to add bootstrap intervals.
- The nearest-neighbour route is a heuristic, not the courier's real route. The SPEED baseline is our own definition (per-courier intercept and pace from history), not a copy of the LaDe paper's code.
