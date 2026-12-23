# P4-04 A/B results (batch 8): surge off vs on, rate limit off vs on

**Harness:**
- `scripts/p4/run_ab_suite.sh` (strictly sequential, ABBA order for scenario A) and `scripts/p4/run_ab.sh`.
- Each run uses a fresh isolated compose project (`tomato-p3-<name>`) and the same image (`sha256:d54b9922d1dd`) at backend `493ddc6`.
- The simulator is the Codex/P3 simulator, unchanged. DB-side metrics come from `scripts/p4/ab_metrics.sql` (read-only, taken from the run's own database before teardown).
- Generated tables: `SUMMARY.md` and `summary.json` (`scripts/p4/summarize_ab.py`).

**Flags:**
- `FEATURE_SURGE_HEATMAP=true` in **both** arms, so aggregation overhead is identical; only `FEATURE_SURGE` (the ordering policy) differs.
- The EVAL_MODE baseline used for grading keeps every flag off.

**Same seed, not identical rider behaviour.** Order arrivals, positions and the rider fleet are seeded identically. Once a different rider receives an offer, the simulator's per-rider accept/decline/timeout draws diverge. Each pair is **one sample per arm**: the differences below are observations, not statistically established effects.

**Every run:** 0 invariant violations (P0/P1 SQL and `cmd/invariantcheck`) and 0 HTTP 429s. All delivery scenarios delivered every order.

## Surge-aware ordering (`FEATURE_SURGE`), rate limiting off

| Metric (on − off) | A seed 20261226 | A seed 20261326 | B seed 20261227 (both flags) | C saturation seed 20261228 |
|---|---|---|---|---|
| delivered / assigned | 200 = 200 | 200 = 200 | 300 = 300 | 196 = 196 assigned (no delivery; 104 waiting in both) |
| ready→first offer p95 | −0.005 s | +0.019 s | +0.004 s | +0.011 s |
| ready→assignment p50 / p95 | +0.04 / −0.21 s | −0.03 / −0.21 s | −0.04 / +0.01 s | +0.004 / +0.07 s |
| ready→assignment p99 / max | −0.1 / −29.9 s | −59.6 / +0.8 s | +0.2 / +0.04 s | +0.16 / +1.7 s |
| assigned pickup distance mean / p95 | **+108 / +272 m** | **+100 / +231 m** | **+88 / +200 m** | +6 / −51 m |
| assignments to a rider already carrying an order | **126 → 57** | **141 → 53** | **247 → 83** | 98 → 98 |
| riders used (of 100) | **47 → 76** | **40 → 76** | **34 → 74** | 98 → 98 |
| Gini of assignments per rider | **0.675 → 0.502** | **0.710 → 0.520** | **0.784 → 0.625** | 0.02 → 0.02 |
| max assignments per rider | 10 → 8 | 10 → 9 | 20 → 17 | 2 → 2 |
| throughput (delivered/min, DB span) | −0.03 | +10.2 | +1.8 | n/a |
| accepted offers reordered by the policy | 140 of 200 | 147 of 200 | 214 of 300 | 110 of 196 |

**Reading:**
1. **Consistent in all three delivery pairs (fairness and workload):** the policy spreads work across about twice as many riders and cuts assignments stacked on a rider already carrying an order by 55–66%. Gini drops by 0.16–0.19.
2. **Consistent cost:** riders travel farther to pickup, about +90–110 m on average and +200–270 m at p95. This is the intended trade (bounded by the 1500 m window). It is a cost, not an improvement.
3. **No consistent change** in dispatch wait p50/p95, completion (100% in both arms) or throughput. The p99/max wait tails are driven by 30 s offer-expiry cycles and moved in different directions per seed (e.g. −59.6 s and −0.1 s at p99). **No wait-time improvement is claimed.**
4. **Capacity saturation (C):** identical outcome. 196 live claims ≤ 200 slots in both arms, the same 104 orders waiting, the same riders used. Once every rider is full, the policy has nothing to choose between. The final snapshot shows one zone at level 3, zero supply, demand 104, free slots 0, 98 riders excluded as full.
5. The policy degraded to nearest 0 times (`tomato_dispatch_surge_policy_total{result="degraded"}` absent). In C the scorer left the baseline order unchanged for most dispatch attempts (3905 `unchanged` vs 176 `reordered`): with full riders, the eligible set was usually a single rider or empty.

## Rate limiting (`FEATURE_RATE_LIMIT`) under the evaluator-like scenario B (seed 20261227)

| Run | flags | 429s | failed ops | delivered | location p50 / p95 / p99 ms | offer poll p50 / p95 / p99 ms | API EVALSHA calls, mean latency |
|---|---|---|---|---|---|---|---|
| `b-s1-off` | none | 0 | 2 (connection reset on location) | 300 | 36 / 124 / 167 | 44 / 132 / 204 | 2 178, 6.2 ms |
| `b-s1-off2` (repeat) | none | 0 | 0 | 300 | 29 / 143 / 307 | 43 / 145 / 332 | 2 286, 6.9 ms |
| `b-s1-rl` | rate limit | 0 | 0 | 300 | **127** / 239 / 278 | 50 / 201 / 248 | **23 444, 11.7 ms** |
| `b-s1-both` | rate limit + surge | 0 | 0 | 300 | **99** / 229 / 1082 | 49 / 178 / 289 | **22 632, 10.8 ms** |

**Reading:**
1. **The generous budgets never limited the evaluator-like workload:** 0 × 429 over about 20 700 decisions per run. A handful of decisions (2 and 50) fell back to the local limiter when the 50 ms Redis deadline was missed.
2. **There is a measured latency cost.** Every budgeted request makes one extra Redis round trip, so API Redis script calls rise about 10× (mostly offer polls) and mean Redis script latency roughly doubles. Location pings, which run their own Redis Lua script, rose from p50 29–36 ms to 99–127 ms in both runs with the limiter. Offer polls changed little at p50.
3. The 1082 ms location p99 in `b-s1-both` did **not** reproduce in `b-s1-rl` (278 ms). With one sample, it is treated as noise. The p50 increase reproduced and is real.
4. Throughput and completion were unchanged (300/300, 107–109 deliveries/min).

The rate limiter is therefore an opt-in protection with a measurable cost on the Redis path. It stays off by default and off in EVAL_MODE. Possible mitigations, which are **not implemented**:
- a per-process pre-check before the Redis call;
- exempting the polling path;
- a dedicated Redis pool for the limiter.

## Earlier attempt

`../ab-run1-sql-bug/`: the same suite, but the DB-side metrics were lost to a SQL type error in the harness (see its README). Its client-side numbers are an extra variance sample.
