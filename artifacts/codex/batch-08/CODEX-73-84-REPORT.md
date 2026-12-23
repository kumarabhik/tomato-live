# Codex batch 08: CODEX-73 through CODEX-84

Date: 2026-12-23

## Verification target and isolation

- Immutable P4 target: `integration/p1` @ `9bcf39a8ede2c22bc0baede31c731accff85f1a2`.
- Verification worktree: `codex/batch-08` at that SHA.
- Claude's active worktree was not modified. The active project worktree had moved to
  `p5-batch-09` during this batch; no files there were edited.
- Disposable application stack: Compose project `codex73-p4`, ports 18090/55490/56390.
  It was stopped and its own volume/network were removed after verification.

## CODEX-73: integrated P4 verification

Commands and observed results:

```text
go test ./internal/infrastructure/redis ./internal/domain/surge \
  ./internal/application/surge ./internal/application/dispatch \
  ./internal/transport/http ./internal/config       PASS
go test -race ./internal/infrastructure/redis ./internal/domain/surge \
  ./internal/application/surge ./internal/application/dispatch \
  ./internal/transport/http ./internal/config       PASS
go test -tags integration -count=1 ./tests/integration -run \
  'Test(RateLimit|AdminSurge|Surge|Capacity|.*PickupKeepsCapacity|.*CohortIsolation)' PASS
```

The real-stack integration run covered GCRA distribution across instances, Redis
outage/fallback/recovery, rate-limit-preserved order/payment/dispatch flow, cold
burst bounds, surge demand/supply aggregation, cohort isolation, admin-only
heatmap access, nearest behavior with surge disabled, surge reranking, saturated
capacity, pickup capacity retention, and eval cohort isolation.

`go list -deps ./cmd/tomato` showed both `github.com/go-redis/redis_rate/v10`
and `github.com/uber/h3-go/v4` in the production command dependency graph. The
actual application paths are `internal/infrastructure/redis/ratelimit.go`,
`internal/infrastructure/redis/surge.go`, `internal/domain/surge`,
`internal/application/surge`, and `internal/application/dispatch/surge.go`.

Status: VERIFIED locally. Public demonstration remains blocked by the deployment
blocker recorded in the roadmap.

## CODEX-74: rate-limit and contention audit

The adapter uses upstream `redis_rate/v10` GCRA for the distributed decision and
`x/time/rate` only for a bounded per-process fallback. The fallback is explicitly
not global: with N API instances and Redis unavailable, allowance can reach about
N times the local budget. This is a safety/liveness fallback, not an exact global
limit. Redis failures trip the breaker after three consecutive failures, with a
one-second cooldown; client cancellation is excluded from breaker accounting.

The existing P4 A/B evidence reports the following evaluator-like scenario B
measurements (same seed family, not a statistically powered benchmark):

| arm | 429 | delivered | location p50/p95/p99 ms | offer p50/p95/p99 ms |
|---|---:|---:|---:|---:|
| limiter off | 0 | 300 | 29--36 / 124--143 / 167--307 | 43--44 / 132--145 / 204--332 |
| limiter on | 0 | 300 | 99--127 / 229--239 / 278--1082 | 49--50 / 178--201 / 248--289 |

The location-ping p50 increase reproduced in both limiter-on runs and is the
main measured cost: the limiter adds a Redis round trip to budgeted requests,
while the location handler already executes its own Redis Lua path. The 1082 ms
location p99 occurred only in the combined arm and is treated as noise; the
limiter-only p99 was 278 ms. No production middleware rewrite is recommended in
this batch. Candidate follow-ups are a dedicated Redis pool or a carefully
measured pre-check, but both need a new benchmark and must preserve actor
isolation.

Status: VERIFIED by unit, race, and real-Redis integration tests; latency finding
is evidence from the existing P4 A/B run, not a new high-scale claim.

## CODEX-75: surge verification

Verified properties:

- H3 zones are keyed by cohort scope plus cell, preserving cohort isolation.
- Demand is READY+PAID without a live claim; an order with a pending offer is
  already consuming a slot and is not double-counted.
- Supply is free physical slots of dispatchable riders with a trustworthy fresh
  fix. Full, offline, stale-position, and unknown riders are excluded and
  counted in diagnostics.
- Admin heatmap access is rejected without authentication or with a customer
  token and succeeds for admin. With aggregation disabled, the endpoint reports
  disabled/nearest behavior.
- Surge only reorders candidates inside the configured 1500 m window, keeps
  untried candidates ahead of tried candidates, and fades to strict nearest at
  the 90 s age guard. Reservation constraints remain unchanged.

Claude's A/B results show a fairness/workload-spread effect, not a throughput
claim: already-loaded assignments fell 55--66%, Gini fell 0.16--0.19, and riders
used increased from 34--47 to 74--76. Mean pickup distance increased 88--108 m
(p95 +200--272 m). Delivery completion was 100% in both arms, with no consistent
wait p50/p95 or throughput improvement. Saturation was identical: 196 live
claims, 104 waiting, and zero capacity violations. Recommendation: keep the
feature off for the evaluator baseline and describe it as fairness/workload
spreading, not optimization of delivery time.

Status: VERIFIED locally.

## CODEX-76/79/80/81: research findings

Research revisions obtained with `git ls-remote` on 2026-12-23:

| project | revision | license / disposition |
|---|---|---|
| FoodMatch | `3270e0319e88c88134f9bb0100c41a024c2345ad` | No root license file found in checkout; no code reuse recommended |
| OR-Tools | `2c61db315f4f5ad2ac2aed73abc1daabedfdedaf` | Apache-2.0; reference solver only |
| VROOM | `3408457e6aab65448edfe74ee575255279869401` | BSD-2-Clause; existing isolated spike |
| mdrplib | `a3eca9c56fb70e2bf10768f45c99020a6b8b8e84` | Dataset/evaluator repository; review terms before redistribution |
| mdrp-sim | `94656681006f7bbc32b2f1970e288944c52d308a` | Source license must be checked before reuse; reference only here |
| Rust VRP | `e49bee0eccb9d732d0e020d7f9bbbb378e2de2bc` | Repository license requires file-level review; no integration |
| jsprit | `da13281b178f0c3c128763a718d87674db53fd6a` | Apache-2.0 core, NOTICE/dependency obligations |
| Traccar | `fa9e6b2b173216882dda9a062cc4447c8bae5b30` | Apache-2.0; reference/adaptation candidate |
| Fleet-Ops | `dc21be29038f15722169a57e8e131cff450d992e` | AGPL-3.0-or-later; no direct incorporation |
| LaDe code | `4d64660aa0c49c7dc9cf627411743faac7753e6f` | Research code; no project integration |

Concrete source findings:

- FoodMatch `Swiggy/include/vehicle_assignment.cpp` is the FoodMatch path;
  `Swiggy/include/vehicle_assignment_baseline.cpp` contains greedy and
  Hungarian baselines. `Swiggy/main.cpp` selects `GREEDY`, `HUNGARIAN`,
  `FM_BR`, `FM_BFS`, and `FM_FULL`. GrubHub's analogous entry is
  `GrubHub/include/vehicle_assignment.cpp`, with `main.cpp` selecting `FM`.
  The paper describes minimum-weight bipartite matching, best-first sparse
  graph construction, graph clustering for batching, and angular-distance
  anticipation. These are algorithm references only because licensing is not
  established.
- mdrp-sim exposes concrete policy references in
  `policies/dispatcher/matching/greedy.py`, `myopic.py`,
  `services/optimization_service/problem/matching_problem_builder.py`, and
  `services/optimization_service/model/constraints/route_assignment_constraint.py`.
  It is a Python/PostgreSQL/OSRM discrete-event simulator, not a drop-in
  adapter for Tomato's fenced physical-slot model.
- mdrplib supplies public instances under `public_instances/` and the evaluator
  under `MDRP_code/`. Its data uses courier schedules, order/retaurant files,
  preparation-time and travel-speed variants. It is suitable for a separate
  dataset experiment after terms are confirmed; it must not be mixed silently
  with synthetic Tomato simulator results.
- Traccar `src/main/java/org/traccar/handler/FilterHandler.java` implements
  invalid-position, static-position, distance, and speed/accuracy filtering;
  `FilterHandlerTest.java` provides regression coverage. `ConnectionManager`,
  `PositionUtil`, `MotionHandler`, and `NewMotionProcessor` are useful source
  references for liveness/movement handling. Preserve Apache notices if any
  concrete code is ever adapted.
- Fleet-Ops has useful route/dispatch concepts in
  `addon/services/route-optimization.js`, `route-engine.js`,
  `carrier-dispatch.js`, `driver-actions.js`, and route utility tests, but the
  AGPL license makes direct source reuse inappropriate for this repository.
- LaDe contains parcel-delivery ETA/route research code under
  `time_prediction/algorithm`, `time_prediction/data`, and
  `route_prediction/algorithm`. The dataset card describes millions of parcel
  events across couriers/cities, not food-delivery traffic; it is not a valid
  direct generalization source for Tomato. A lightweight residual experiment
  would require leakage-safe order/courier/time splits and separate reporting.

Algorithmic complexity and integration recommendation:

- Dense Hungarian assignment is O(n^3) in the number of rows/columns; sparse
  candidate generation reduces matrix construction but does not make route
  compatibility additive. Do not use independent rider-slot columns for
  two-order route costs.
- VROOM/jsprit/OR-Tools are solver references with nontrivial adapters,
  routing matrices, time budgets, and revalidation needs. VROOM remains the
  lowest-cost isolated engine because the project already has a pinned spike;
  it must be invoked outside business locks and its output must be fenced and
  revalidated.
- FoodMatch-style batching may improve fairness or wait under backlog, but no
  production recommendation is made without a Tomato-specific A/B that includes
  route detour, promise breach, starvation, and capacity invariants.

## CODEX-77: VROOM completion

Using `ghcr.io/vroom-project/vroom-docker:v1.15.0` in an isolated container:

- Valid custom directed matrix: code 0, 1 route, 0 unassigned; both pickups
  precede their matching deliveries; capacity 2 respected.
- Malformed JSON: HTTP 400.
- Infeasible capacity: code 0, 0 routes, 2 unassigned.
- Impossible time window: code 0, 0 routes, 1 unassigned.
- Unreachable custom matrix (`null` cells): HTTP 400.
- `options.l=0`: code 0, 1 route, 0 unassigned, 78 ms client elapsed and
  6 ms solver time for the spike instance. This verifies the timeout option
  reaches the pinned API, but it is not a stress timeout measurement.

The prior timeout gap is therefore narrowed but not fully closed: no large,
deliberately expensive instance was used to prove an early-return deadline.
The production recommendation remains isolated use only, with a hard caller
deadline, malformed-output validation, capacity/precedence checks, and fallback.

## CODEX-78: matching experiment and CODEX-82

No production matching implementation was created. A representative
FoodMatch-vs-nearest experiment remains pending because the current P5 revision
was not supplied as an immutable commit during this batch and because the
experiment must model route interactions rather than independent slot costs.
CODEX-82 is explicitly pending until Claude provides a stable committed P5
revision. The existing P4 results are not P5 correctness evidence.

## CODEX-83/84 status and blockers

- Existing simulator retry/reconciliation and classified metrics remain the
  source of truth; no competing simulator was created.
- No new 50,000-orders/day claim is made. Daily capacity requires a sustained,
  resource-accounted lifecycle workload, not a short create-only test.
- Public deployment, public smoke, GitHub CI, and live model validation remain
  blocked as documented in the roadmap.
- The unmerged `codex/batch-06` branch still contains unique simulator metric
  changes and evidence, but its code conflicts with the integrated simulator;
  it must not be merged blindly. Its evidence remains useful as historical
  batch-06 verification material.

