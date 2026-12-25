# Feature schema (ML-05 … ML-08)

The exact order is `lade_ml.FEATURES`, pinned by `test_exact_feature_schema`. Every feature is computable at the prediction time *t*, the courier's accept time.

| # | Feature | Type | Definition | Source and leakage guard |
|---|---|---|---|---|
| 1 | `dist_m` | float, metres | haversine distance from the accept GPS fix to the stop | `lade_prep.parse` |
| 2 | `hour` | int 0–23 | hour of accept time | |
| 3 | `aoi_type` | categorical | stop area type; −1 when missing | LightGBM categorical feature |
| 4 | `prior_accepts` | int | packages this courier accepted strictly before *t* that day; ties are not counted | `test_prior_accepts_and_batch_are_strict_about_ties` |
| 5 | `batch_size` | int | packages accepted at exactly *t*, including this one | |
| 6 | `outstanding` | int | accepted before *t* and not delivered strictly before *t* | `test_outstanding_uses_only_deliveries_known_strictly_before_accept` |
| 7 | `route_dist_m` | float, metres | greedy nearest-neighbour distance from the accept fix to this stop, over the outstanding and same-batch stops; coordinates only | `test_route_is_nearest_neighbour_over_known_stops` |
| 8 | `stops_before` | int | stops visited before this one on that route | |
| 9 | `courier_hist_n` | int | this courier's deliveries completed **before the start of the row's day**; 0 for a cold start | `test_cold_start_courier_history_is_causal` |
| 10 | `courier_hist_mean_y` | float, minutes; NaN if none | mean duration of those deliveries | NaN is LightGBM's native missing value (`test_missing_values_are_handled`) |
| 11 | `courier_hist_min_per_km` | float; NaN if none | sum of duration / sum of km over those deliveries | |
| 12 | `active_tasks` | int | `outstanding + batch_size` | |

**Other rules:**
- **Courier identity** is namespaced by city (`jl:`, `yt:`), so histories never cross cities.
- **Yantai history:** Yantai rows before 0905 provide causal courier history for the holdout. They are never training labels.
- **Previous-model feature set** (batch-9 R2 and the mean-residual trial): `dist_m`, `hour`, `aoi_type`, `prior_accepts`.
- **Label:** `delivery_time − accept_time` in minutes. Filters (batch 9): GPS missing, GPS more than 50 km away, duration outside (0, 24 h].
- **Leakage guards** from ML-03 still hold: a row's features do not change when future rows change, and the row's own outcome never affects its features.

**Not available here:**
- Live rider position after accept, so **no dynamic remaining-time ETA**.
- Traffic, weather, road network routes and order-level food-preparation signals.
