# Aborted diagnostic run: 5-second steps (NOT a P3-06 result)

This was meant as a harness smoke test with tiny rates. Empty `PERF_*_RATES`
values fell back to the defaults (`${VAR:-default}` treats empty as unset).
As a result, every default rate ran for only 5 s per step on a fresh
`tomato-p3-perf` stack: image 0a825fd1dae9 @ aae8bf0, plus an uncommitted k6
seed fix.

Findings:

- Per step (5 s; op latency in ms; target vs achieved from `iterations`
  and `dropped_iterations`):

  | step | iterations (target) | dropped | failed checks | p50 | p95 | p99 |
  |---|---|---|---|---|---|---|
  | orders 10/s | 51 (50) | 0 | 0 | 29 | 47.5 | 58.5 |
  | orders 25/s | 126 (125) | 0 | 0 | 26 | 63.5 | 113 |
  | gps 250/s | 1251 (1250) | 0 | 0 | 5 | 72.5 | 173 |
  | gps 500/s | 2501 (2500) | 0 | 0 | 172 | 667 | 846 |
  | gps 1000/s | 2514 (5000) | 727 | 12 (EOF) | 2569 | 5013 | 6078 |
  | offers 500/s | 2504 (2500) | 0 | 0 | 167 | 1152 | 1524 |
  | offers 1000/s | 2614 (5000) | 107 | 0 | 1127 | 3420 | 4109 |
  | offers 2000/s | 4083 (10000) | 1 | 613 (EOF) | 4008 | 16679 | 19449 |

  orders 50/s is in `k6-compact-summaries.json`. Latency rose sharply above
  ~250 req/s, while the API container stayed well below its 2-CPU limit
  (`docker-stats.csv`). In this setup, k6, the stack and other agents'
  stacks all share the 6-CPU VM. These steps can't separate a backend limit
  from a load-generator or VM limit.
- The `offers` 5000/s step never finished. At 21:55:26 UTC the load
  generator got `EOF`s, and soon after the Docker Desktop engine stopped
  answering (`HTTP 500` on `/containers/json`). Every container on the VM
  became unreachable, including other agents' stacks. The step and the
  harness were stopped.
- The API logs couldn't be collected, so the cause of the EOFs is
  **undetermined**: API restart, VM network or proxy saturation, or the load
  generator sharing the 6-CPU VM.
- k6 summaries were 590 KB each because every rider URL was its own tag
  value. Fixed by giving requests templated `name` tags. Only compact
  extracts are kept here.

5-second steps are too short for steady-state percentiles, so no number
here is reported as achieved throughput.
