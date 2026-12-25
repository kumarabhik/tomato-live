# Subgroup analysis (ML-08)

- **Thresholds** come from Jilin train only: median distance 2,304 m, and train p90 duration 363 min for "long delivery".
- **Cell format:** MAE / p95 AE / bias, in minutes. Bias = prediction − actual.
- **Coverage** is the calibrated P90 coverage of the quantile model.
- All values are in `metrics.json` under `benchmark.subgroups` and `holdout.subgroups`.

## Jilin benchmark (previously examined, exploratory)

| Subgroup | n | SPEED (reference) | Direct Huber (selected) | Previous R2 MAE | P90 coverage |
|---|---|---|---|---|---|
| 1 active task | 225 | 150.0 / 483.1 / −74.1 | 139.7 / 429.9 / −55.7 | 148.9 | 0.804 |
| 2 active tasks | 311 | 113.7 / 333.7 / −58.4 | 106.2 / 291.7 / −16.2 | 115.3 | 0.881 |
| More than 2 active tasks | 6,773 | 91.9 / 285.3 / −22.2 | 91.8 / 278.4 / −6.2 | 91.4 | 0.901 |
| Short distance | 3,877 | 93.4 / 312.0 / −26.8 | 92.7 / 299.4 / −15.4 | 95.0 | 0.901 |
| Long distance | 3,432 | 96.0 / 278.7 / −23.8 | 95.2 / 266.9 / −0.0 | 93.2 | 0.893 |
| New courier (no history) | 95 | 114.5 / 306.6 / −32.0 | 120.6 / 291.6 / −13.2 | 106.8 | 0.937 |
| Known courier | 7,214 | 94.4 / 293.9 / −25.3 | 93.5 / 288.3 / −8.1 | 94.0 | 0.897 |
| **Long delivery (y ≥ 363)** | 968 | 272.5 / 488.7 / −267.3 | 249.2 / 473.4 / −247.5 | 288.8 | **0.326** |
| September | 6,249 | 86.4 / 239.5 / −12.7 | 87.3 / 237.4 / +2.6 | 85.7 | 0.920 |
| **October** | 1,060 | 143.1 / 423.6 / −100.3 | 132.2 / 392.1 / −71.7 | 144.6 | **0.762** |

## Yantai holdout (untouched, cross-city)

| Subgroup | n | SPEED (reference; equal to B1 here) | Direct Huber (selected) | Previous R2 MAE | P90 coverage |
|---|---|---|---|---|---|
| 1 active task | 2,827 | 155.6 / 387.2 / −29.6 | **169.8** / 396.8 / −63.6 | 158.8 | 0.847 |
| 2 active tasks | 2,663 | 144.4 / 388.9 / +5.4 | 136.7 / 356.2 / −6.8 | 141.0 | 0.886 |
| More than 2 active tasks | 58,434 | 125.4 / 309.1 / +19.4 | 115.6 / 281.1 / +16.8 | 126.4 | 0.889 |
| Short distance | 15,861 | 108.0 / 305.4 / −2.2 | 108.2 / 290.6 / +12.9 | 104.4 | 0.856 |
| Long distance | 48,063 | 134.0 / 321.3 / +22.9 | 122.4 / 294.6 / +12.0 | 136.4 | 0.897 |
| New courier (no history) | 264 | 133.3 / 350.4 / +31.1 | 113.8 / 286.5 / −4.9 | 132.8 | 0.955 |
| Known courier | 63,660 | 127.5 / 317.2 / +16.6 | 118.9 / 293.5 / +12.3 | 128.4 | 0.887 |
| **Long delivery (y ≥ 363)** | 13,587 | 212.0 / 432.3 / −200.5 | 200.2 / 420.8 / −199.9 | 222.8 | **0.526** |
| September | 28,146 | 127.7 / 320.0 / +14.3 | 119.7 / 295.9 / +11.2 | 128.3 | 0.881 |
| October | 35,778 | 127.5 / 315.6 / +18.6 | 118.3 / 292.1 / +13.0 | 128.6 | 0.892 |

## Findings

1. **Long deliveries are improved, but not solved.**
   - The selected model cuts long-delivery MAE by 23 min on the benchmark and 12 min on Yantai. Its p95 also improves.
   - It still under-predicts these jobs by about 200–250 min on average. No candidate, quantile models included, captures them: P90 coverage is 0.33 and 0.53.
   - The features (distance, load, hour, area, courier history) do not carry the information that makes a parcel take many hours.
2. **Single-task orders** (benchmark n = 225, Yantai n = 2,827) are the hardest group.
   - On Yantai the selected model is 9.1% worse than SPEED there, just under the 10% "severe" threshold, and its bias moves to −63.6.
   - This is the most food-delivery-like regime (one active task). The model is weakest exactly there.
3. **Cold start.** "New courier" means no completed deliveries before the row's day.
   - The rows are few: 95 on the benchmark and 264 on Yantai.
   - Results are mixed (benchmark worse than SPEED, Yantai better).
   - Missing history is handled natively, as NaN features (`test_missing_values_are_handled`).
4. **Missing GPS** rows are excluded by the batch-9 filters (948 in Jilin, 2,288 in Yantai). No model is evaluated on them, so this is a gap, not a result.

## October shift (ML-01 follow-up)

| Jilin benchmark | September | October |
|---|---|---|
| Rows | 6,249 | 1,060 |
| Median / p90 duration | 175 / 370 | **236 / 540** |
| Mean active tasks | 12.4 | 9.4 |
| Mean outstanding | 8.3 | 5.7 |
| Mean prior accepts | 9.7 | 5.9 |
| Mean distance (m) | 2,412 | 1,891 |
| New-courier share | 0.7% | 5.1% |

- **Load and distance fell in October while durations rose.** So the shift is not explained by any feature we have: the models see lighter, shorter jobs and predict shorter durations.
- **Effect on the models:** every model under-predicts October heavily (bias −72 to −100). P90 coverage drops to 0.76.
- **Possible causes (not tested):** calendar effects such as public holidays, staffing or operational changes. These are plausible, but there is no data here to test them.
- **Yantai does not show this October jump** (bias and coverage are steady across September and October). That makes it a Jilin-specific, period-specific shift rather than a general seasonal pattern in the data.
