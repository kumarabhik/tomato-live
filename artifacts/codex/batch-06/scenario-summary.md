# Fresh workload summary

Both runs used the exact integrated backend image from `497374b` and isolated
PostgreSQL/Redis projects.

| Scenario | Seed | Requested | Created | Assigned | Picked | Delivered | Failed operations | Waiting | Arrival window | Total |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| A | 20261230 | 200 | 200 | 200 | 200 | 200 | 0 | 0 | 122.721s | 126.035s |
| B | 20261231 | 300 | 300 | 299 | 299 | 295 | 84 | 1 | 119.682s | 123.031s |

Scenario A had no endpoint failures and no failure details. Scenario B's 84
failure details all had HTTP status 0 and `context canceled` errors, on offers,
acceptance, and terminal status calls. They were generated when the simulator's
120-second workload context ended; there were no HTTP/application error
responses in those details. Therefore they are workload cutoff effects, not
classified as backend endpoint defects. The uncompleted B orders were not
claimed as delivered.

Raw metrics are in `scenario-a-fresh.json` and `scenario-b-fresh.json`.
