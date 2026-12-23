# Batch 9 offline policy benchmark (P5 item 9)

- **Harness:** `internal/application/dispatch/batchbench_test.go`, opt-in with `BATCHBENCH=1`.
  - It drives the **production** batching ranking (`BatchPolicy.rerank` → `batching.Policy` → `domain/batch`) through a fake `BatchReader`, in a seeded discrete-time courier simulation with 5 s ticks.
- **Seeds:** 20261223, 20261224, 20261225. The VROOM arm ran on the first seed only, because of solver latency.
- **Raw output:** `run.txt` holds the full log (exit 0). `results.json` holds per-run records. `summary.md` holds the means over seeds.

## Why offline

The HTTP simulator (`internal/simulator`) uses a fixed pickup→delivery duration and does not follow the planned stop order. It can show safety and throughput under flags, but not travel or lateness effects.

## Arms

- **A — nearest + FIFO:** strict nearest free rider; stops appended FIFO. This is the evaluator baseline.
- **C — production batching, exact planner:** the default engine.
- **C2 — the same policy with the real VROOM v1.15.0 engine** (container `claude-b9-vroom`, 1 CPU).
- **D — FoodMatch-inspired windowed matching:**
  - Orders accumulate for 30 s.
  - Each pair is costed as marginal route time + 0.5 × ETA − age.
  - Greedy minimum-cost matching follows, one order per rider per window.
  - This is our own simplification. No FoodMatch code is used: that repository has no license.
- **Not run:**
  - B (surge) needs live zone heat; it was measured in the batch-8 A/B.
  - E (a global offline optimum) is out of scope. The exact per-route optimum is already inside C.

## Scenarios

All scenarios use capacity 2, 60 s dwell, 5 m/s, road factor 1.3, and the production promise formula (prep 900 s + allowance 120 s + dwell + direct travel + buffer 300 s). Orders are dispatched at READY.

| scenario | riders | orders | horizon | restaurants | notes |
|---|---|---|---|---|---|
| dense_shared_restaurants | 35 | 120 | 60 min | 6 (popularity skewed) | 30% of orders arrive in a burst |
| sparse_spread | 40 | 60 | 60 min | 30 | 6 km area |
| saturated_burst | 12 | 180 | 45 min | 8 | demand far beyond fleet capacity |

## Results (means over seeds; see summary.md)

| scenario | arm | click-to-door mean / p95 (min) | ready→assigned mean / p95 / max (s) | late % | km/order | batched % |
|---|---|---|---|---|---|---|
| dense | A nearest | 47.9 / 66.8 | 16 / 84 / 268 | 84.2 | 4.19 | 69.2 |
| dense | C batch exact | **42.7 / 64.9** | 5 / 29 / 94 | **75.6** | 3.97 | 62.8 |
| dense | D windowed | 41.6 / 65.0 | **427 / 1538 / 2216** | 78.9 | 3.50 | 67.2 |
| sparse | A nearest | 43.2 / 67.9 | 3 / 5 / 5 | 57.2 | 4.47 | 46.1 |
| sparse | C batch exact | **36.5 / 48.9** | 3 / 5 / 5 | **48.9** | 4.07 | 22.2 |
| sparse | D windowed | 36.1 / 47.8 | 51 / 237 / 901 | 52.8 | 3.98 | 24.4 |
| saturated | A nearest | 113.9 / 203.9 | 3315 / 8301 / 9565 | 94.6 | 5.38 | 88.4 |
| saturated | C batch exact | 113.9 / **205.5** | 3296 / 8326 / **10024** | **95.2** | 5.39 | 88.5 |
| saturated | D windowed | 100.5 / 198.5 | 3795 / 9487 / 11054 | 95.5 | 3.87 | 89.5 |

### C2 (VROOM) versus C (exact)

On every scenario's first seed, C2 produced **identical** per-order outcomes to C:
- dense: 45.9 / 69.6 min
- sparse: 35.6 / 45.2 min
- saturated: 114.6 / 208.1 min

The cost was wall time: 34.3 s, 10.4 s and 9.5 s versus 14–37 ms. That is consistent with the 200-problem agreement test (`../vroom/real-vroom-vs-exact.txt`).

## Findings

1. **Batching helps when there is slack.**
   - dense: mean click-to-door −11%, late rate −8.6 points, km/order −5%.
   - sparse: mean −15%, p95 −28%, mean lateness 16.9 → 6.1 min.
   - In sparse, C *reduces* doubling (46% → 22% batched). Nearest + FIFO double-loads riders blindly, while the route-aware policy rejects or demotes riders whose route cannot absorb the order.
2. **Batching is worse or neutral when saturated.**
   - The p95 rises (203.9 → 205.5 min), the maximum assignment wait rises (9565 → 10024 s) and the late rate rises (94.6 → 95.2%).
   - Every rider is full and the age guard (90 s) sends most dispatches back to strict nearest + FIFO.
   - Route-infeasible rejections can delay an order until a rider frees up.
   - These are the cases where batching is worse. They are reported, not hidden.
3. **The windowed (FoodMatch-like) variant does not fit this design.**
   - It gives the lowest km/order everywhere. It also improves lateness under saturation through tighter routes.
   - But it adds a fixed accumulation delay: mean ready→assigned is 427 s in dense versus 5 s for C. This is the "fixed global delay" the brief rules out.
   - It also needs a global batch step, which conflicts with per-order durable dispatch and exclusive 30 s offers.
   - Decision: **benchmark-only / documented future work**, not integrated.
4. **Late rates are high in every arm.** The promise formula's 120 s dispatch allowance plus 300 s buffer is short against straight-line rider repositioning at 3.85 m/s in these synthetic cities. Compare arms with each other, not with real-world on-time rates.

## Simplifications (all favour planning arms)

- Offers are accepted instantly: no 30 s offer window and no declines.
- Travel exactly equals the planner's heuristic matrix: no traffic surprise and no GPS noise.
- Riders move in straight lines.
- Orders are dispatched at READY, so the food-wait term is 0 throughout.
- Results are synthetic and are not a claim about production.
