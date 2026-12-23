| scenario | arm | seeds | delivered | click-to-door mean / p95 (min) | ready→assigned mean / p95 / max (s) | late % | mean lateness (min) | km/order | batched % |
|---|---|---|---|---|---|---|---|---|---|
| dense_shared_restaurants | A_nearest_fifo | 3 | 360/360 | 47.9 / 66.8 | 16 / 84 / 268 | 84.2 | 19.8 | 4.19 | 69.2 |
| dense_shared_restaurants | C_batch_exact | 3 | 360/360 | 42.7 / 64.9 | 5 / 29 / 94 | 75.6 | 15.3 | 3.97 | 62.8 |
| dense_shared_restaurants | D_windowed_30s | 3 | 360/360 | 41.6 / 65.0 | 427 / 1538 / 2216 | 78.9 | 13.1 | 3.50 | 67.2 |
| dense_shared_restaurants | C2_batch_vroom | 1 | 120/120 | 45.9 / 69.6 | 10 / 79 / 94 | 82.5 | 17.7 | 4.28 | 67.5 |
| sparse_spread | A_nearest_fifo | 3 | 180/180 | 43.2 / 67.9 | 3 / 5 / 5 | 57.2 | 16.9 | 4.47 | 46.1 |
| sparse_spread | C_batch_exact | 3 | 180/180 | 36.5 / 48.9 | 3 / 5 / 5 | 48.9 | 6.1 | 4.07 | 22.2 |
| sparse_spread | D_windowed_30s | 3 | 180/180 | 36.1 / 47.8 | 51 / 237 / 901 | 52.8 | 4.8 | 3.98 | 24.4 |
| sparse_spread | C2_batch_vroom | 1 | 60/60 | 35.6 / 45.2 | 3 / 5 / 5 | 51.7 | 4.8 | 3.92 | 23.3 |
| saturated_burst | A_nearest_fifo | 3 | 311/540 | 113.9 / 203.9 | 3315 / 8301 / 9565 | 94.6 | 86.0 | 5.38 | 88.4 |
| saturated_burst | C_batch_exact | 3 | 313/540 | 113.9 / 205.5 | 3296 / 8326 / 10024 | 95.2 | 85.5 | 5.39 | 88.5 |
| saturated_burst | D_windowed_30s | 3 | 343/540 | 100.5 / 198.5 | 3795 / 9487 / 11054 | 95.5 | 71.6 | 3.87 | 89.5 |
| saturated_burst | C2_batch_vroom | 1 | 105/180 | 114.6 / 208.1 | 3314 / 8321 / 9499 | 94.3 | 87.1 | 5.35 | 88.6 |
