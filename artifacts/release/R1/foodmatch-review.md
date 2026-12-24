# R1-08 FoodMatch research review

**Inputs:**
- Codex batch 11 (merged into `release/r1` unchanged): `artifacts/codex/batch-11/FOODMATCH_SPEC.md`, `FOODMATCH_BENCHMARK.md` and `foodmatch_experiments.py`. SciPy, seeds `20261224`–`20261228`, exit 0.
- Our own Batch 9 offline benchmark: `artifacts/P5/batch-09/benchmark/README.md`, arm D, "FoodMatch-inspired windowed matching".

**Licensing.** The FoodMatch repository has no license, so no code was used. Codex's experiment is independent SciPy code written from the paper's ideas, and nothing here copies upstream source.

## What our dispatch does today (the comparison baseline)

- **Per-order, immediate dispatch.** On READY, a durable job ranks eligible riders nearest first, using Redis GEO rings at 2, 5 and 10 km. The candidate set is complete within each ring; it is not a top-K cut. The job then reserves a PostgreSQL slot and sends one exclusive 30 s offer. When a rider frees up, waiting orders are woken.
- **Optional surge (D36).** Re-orders candidates within 1500 m of the nearest rider; orders older than 90 s go strictly nearest.
- **Optional batching (D38).** Exact insertion into each nearby rider's route within 2000 m, after capacity filtering, with a delay bound and the same age guard.

## Results

| Idea | Evidence | Demonstrated advantage over current dispatch? |
|---|---|---|
| Sparse top-K candidate pruning | Codex: −85% route evaluations, but it **missed 444/574 and 530/627 feasible pairs** | **No.** The saving comes from discarding feasible candidates. Our candidate counts at 2–10 km rings are small, and evaluation cost is not a measured bottleneck: the exact planner takes 14–37 ms per scenario run in Batch 9. |
| Route-aware prefilter (capacity and heading before route cost) | Codex: −40% route evaluations with no feasible pair lost, under a synthetic heading predicate | **No, as measured.** Batching already filters by free capacity before planning. The heading predicate is synthetic and unvalidated on real roads, and no latency problem exists for it to solve. |
| Minimum-cost backlog assignment | Codex: route proxy 71.30 → 65.04 (−8.8%) versus FIFO nearest, on five static balanced 16×16 snapshots. Our arm D: lowest km/order everywhere; under saturation, mean click-to-door 113.9 → 100.5 min | **Partly, but not demonstrated in a deployable form.** Codex's snapshots have no backlog, durable claims, offer declines, capacity races or road costs. Arm D's gain comes with a **fixed 30 s accumulation window**: mean ready→assigned 427 s versus 5 s in dense. It also needs a global batch step, which conflicts with per-order durable jobs and exclusive offers. |
| Fixed 7-minute buffering | Codex: mean wait 305.3 → 725.3 s, exactly +420 s; 16/16 snapshots violated the wait threshold | **No:** strictly worse waiting. The brief also rules out a fixed global delay. |
| Batch-affinity adjustment | Codex: route proxy 65.04 → ~65.24 | **No:** slightly worse. |

## Recommendation

1. **Do not adopt anything now.** Neither candidate pruning nor windowed or backlog matching has a demonstrated advantage over the current dispatch that holds up under its invariants:
   - durable per-order jobs;
   - PostgreSQL slot claims;
   - 30 s exclusive offers;
   - no fixed global delay;
   - evaluator cohort semantics.

   The verified assignment and route-planning components stay unchanged.
2. **One idea is worth a future, offline-only experiment:** naturally backlogged matching. The trigger is a rider freeing up while orders are already waiting (saturation), so no artificial wait is ever added. In that case, choose among the waiting orders by minimum marginal route cost instead of age-ordered wakes.
   - **Why it's promising.** Arm D's saturated-scenario gain is the only measured benefit, and a natural backlog keeps that benefit's precondition (many waiting orders) without arm D's fixed window.
   - **Why it's unproven.** Arm D's numbers mix the backlog benefit with the window effect, so the benefit of zero-window backlog matching itself is **not measured**.

### Minimal optional proposal (for approval; not integrated)

- **Step 1, measurement only.** Add arm "D0, natural-backlog matching, window 0" to the existing offline harness, `internal/application/dispatch/batchbench_test.go`.
  - **Arms and seeds:** compare D0 with A and C on the same three scenarios and seeds as Batch 9.
  - **Metrics:** ready→assigned (mean, p95, max), click-to-door (mean, p95), late rate, km/order.
  - **Scope:** no production code changes.
- **Step 2, only if D0 beats C under saturation and is no worse elsewhere.** Add a default-off flag `FEATURE_BACKLOG_MATCHING`. When a slot is released and two or more orders are waiting in the same cohort, the wake job would choose the order with minimum marginal route cost among the waiting orders that are older than the age guard's floor.
  - **Unchanged by this flag:**
    - the reservation path, SQL constraints, lock order and offer protocol;
    - age-guarded strict FIFO;
    - the evaluator profile (flag off).
  - **Required before enabling:**
    - integration race tests;
    - invariant SQL;
    - an A/B test on the moving simulator, with the full denominator and tail latency.
- **Rollback:** turn the flag off.

**Status:** research only. No dispatch code was changed in R1, and no LaDe training was started.
