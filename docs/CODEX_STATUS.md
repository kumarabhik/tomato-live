# Codex Batch 5 status

This document is Codex-owned evidence/status tracking. It does not replace the
shared `ROADMAP.md`; shared roadmap edits require coordination with Claude.

## Immutable verification target

* Integration branch tested: `integration/p1`
* Exact SHA tested: `3dfc67252dd2995e47ec4182f4afb485345573ab`
* Parent integrated backend: `fabe94f` (Claude Batch 5/evidence plus Codex
  tooling); Claude implementation commit: `e19a6b8`.
* Codex worktree: `codex/batch-05`, disposable stacks `codex-batch05` and
  `codex-batch05c`.
* Codex evidence commit: `d5f5aa0`.

## Verification results

* `go build ./...`, `go vet ./...`, `go vet -tags integration ./...`, and
  `go test -count=1 ./...`: passed.
* `go test -race -tags integration -count=1 ./...`: passed in 344.914s.
* Wake/reconnect/reconciler race subset: passed in 58.429s.
* New-arrival drain scenario plus `TestOrdersCompeteForRiderCapacity`: passed
  under race in 86.359s.
* Batch 5 negative control: 11/11 mutations detected; all files restored by
  SHA-256 verification.
* Real API population: 40 orders, 86 claims, 66 wakes; independent checker
  reported zero supported violations, with I12/I14/I16 still explicitly
  pending. `tests/sql/p1_invariants.sql` reported zero across P1 and W01-W05.

## Simulator results

* Scenario A, persistent isolated stack: 200/200 created and paid; 189
  assigned, 187 picked up, 182 delivered, 11 waiting, 191 failed workflow
  operations. Arrival window 127.073s; total run 130.412s. This is a real
  partial workload result, not a completion claim.
* Scenario B, same stack: 300/300 created, assigned, picked up and delivered;
  zero failed operations; arrival window 119.470s; all eligible delivered at
  122.219s; total run 122.729s.
* Scenario C, fresh isolated stack: 300 orders and 300 idempotency rows in
  PostgreSQL; 200 offers and 200 claims; exactly 200 live claims; zero claims
  above rider capacity and zero duplicate physical slots. The first metrics
  path was mistyped, so timing JSON for this fresh C run was not claimed; the
  direct database accounting is retained.

## P2 status

The tested revision predates Claude's P2 implementation. `/api/orders/{id}/track`
and `/api/support/ask` remain feature-not-ready on this revision. CODEX-50 and
CODEX-51 are pending a stable committed P2 revision. No SSE concurrency,
tracking privacy, AI tool evidence, prompt-injection, or grounded-support
result is claimed.

## Open-source handoff

The spikes remain isolated and are not application integration:

| Component | Source | Pin | Interface/readiness | License |
|---|---|---|---|---|
| H3 | `spikes/h3/main.go`, `aggregation.go` | `github.com/uber/h3-go/v4 v4.6.0` | resolution-8 cell mapping and READY/fresh-free-slot aggregation | Apache-2.0 upstream |
| Redis Rate | `spikes/rate/main.go`, `adapter.go` | `redis_rate/v10 v10.0.1`, Redis v9.7.0, x/time v0.10.0 | `Adapter.Allow(namespace, identity)` with GCRA and bounded local fallback | MIT/upstream licenses |
| OpenTelemetry/Prometheus | `spikes/observability/*.go` | otelhttp v0.59.0, OTel v1.34.0, Prometheus client v1.20.5 | bounded-label `Instrumentation` registry and HTTP wrapper example | Apache-2.0 / MIT upstream licenses |
| OSRM | `spikes/osrm/main.go`, `main_test.go` | official OSRM 26.11 image attempted; no app adapter yet | Route/Table proof and deterministic fallback | BSD-2-Clause engine; OSM data has separate ODbL attribution |

Each spike has a standalone module and tests. H3, rate and observability
modules build/test locally. The official OSRM container did not complete within
the timebox; self-hosted OSRM is not claimed. No `RoutingProvider` exists on
the tested integration branch, so CODEX-49 awaits Claude's P2 interface.

## Roadmap coordination

`ROADMAP.md` still contains no CODEX labels and remains Claude-owned. P1-01
through P1-15 are checked there. Claude's `e19a6b8` implements P1-03 and
P1-16..P1-18, but independent verification is now recorded here; P1-19 and
public deployment remain pending. P2, P4 and P5 are not complete. Isolated H3,
rate, telemetry and OSRM spikes must not be used to mark P4/P5 complete.

## Batch 6 status (CODEX-53 through CODEX-62)

The immutable verification target for this batch is `497374b10e3d62a00375880966ace6a6d651df39` (`integration/p1`). The verification worktree is `codex/batch-06`; Claude's active worktree was not modified.

### Executed evidence

* `go build ./...`, `go vet ./...`, `go vet -tags integration ./...`, and `go test -count=1 ./...` passed on the target before simulator-only evidence instrumentation. The repeatable unit regression is recorded in `artifacts/codex/batch-06/unit-regression.txt`.
* The P2 integration subset covering tracking, support, relay/outbox, route/ETA, reconnect, concurrent wakes and sweepers passed (`74.399s`) against a real PostgreSQL/Redis disposable stack. The full race regression was not marked green: one suite run failed `TestConcurrentWakesScheduleDistinctJobs` with one job instead of two; three isolated reruns passed. This remains a suite-level flake/interaction requiring follow-up.
* The existing P2 negative-control suite detected all 12/12 mutations.
* Scenario A was independently rerun fresh with seed `20261230`: 200/200 created, assigned, picked and delivered; zero failed operations and zero waiting; 122.721s arrival window and 126.035s total. Scenario B with seed `20261231` produced 300/300 created and paid, 299 assigned/picked, 295 delivered, one waiting and 84 failed operations. All 84 had status 0 and `context canceled` at the simulator's 120-second cutoff; no HTTP/application error response was recorded. The old 191-failure result is not reproducible as an API failure on this SHA.
* A real OSRM v6.0.0 container processed the generated grid. Route returned distance `488.2` metres and duration `70.2` seconds; Table returned the corresponding `70.2` second matrix. The integrated `TestRoutePlanETAWithRealOSRM` passed for both the OSRM route and unreachable-engine heuristic fallback. This verifies coordinate ordering, units and deterministic fallback for the synthetic grid. It does not complete regional OSM verification.

### Implementation/evidence boundary

The only source change in this worktree is Codex-owned simulator evidence instrumentation in `internal/simulator/client.go` and `internal/simulator/metrics.go`; it records endpoint/status/error details for failed operations and passes `go test ./tests/simulator`. No Claude application module was changed, and no isolated OSS spike is treated as production integration.

CODEX-55/56/57/58/60 remain pending independent execution where the real container stack is required. Docker Desktop became unavailable after the interruption (`dockerDesktopLinuxEngine` named pipe missing), so no fresh container result is fabricated. CODEX-59 is partially verified by the real synthetic OSRM route/table run; timeout, unreachable, regional-data and fallback evidence remain pending. CODEX-61 is documentation handoff only; H3 and Redis Rate remain isolated and are not wired into the application.

> Imported verbatim by Claude in Batch 9 from `codex/batch-06` @ `c4b8e6c` (commit not merged: its simulator change was superseded by batch 7). Evidence files: `artifacts/codex/batch-06/`.

## Batch 7 status (CODEX-63 through CODEX-72)

The exact independent verification target is `45c738b` (`integration/p1`, tag
`p3-local-baseline`), which contains the gated P3 merge from `558572e`. Claude's
active P4 worktree was not modified. Codex worktree: `codex/batch-07`.

### Simulator conflict and recovery

Claude's simulator implementation was adopted deliberately: classified failure
reasons, templated/redacted endpoint samples, recorded configuration without
webhook secrets, pooled transport, per-offer decisions, drain timeout and
shutdown-cancellation accounting. Codex's conflicting raw failure-detail
implementation was not carried forward.

Codex added bounded transient status retries with exponential backoff and
authoritative `GET /api/orders/{id}` reconciliation. Defaults are five retries
with 250ms initial backoff. Retryable transport errors and 429/502/503/504 are
eligible; permanent errors such as 409 are not retried. Black-box simulator
tests verify ambiguous-write reconciliation performs no duplicate status write
and permanent errors perform one write only.

### Actual verification

* `go build ./...`, `go vet ./...`, `go test -count=1 ./...`: passed.
* Targeted `go test -race -tags integration` covering worker shutdown drain,
  wake scheduling, session rotation, reconciliation, outbox crash/retry, SSE
  revocation and Monaco OSRM: passed.
* P3 negative controls: 15/15 detected. P2 negative controls: 12/12 detected.
* Disposable chaos run, seed `20261263`, 100 riders/300 orders, 120s arrival,
  10s delivery, 240s drain: all 300 created, paid, READY, assigned, picked and
  delivered. Final DB: zero live claims, zero unfinished/dead jobs, zero
  unpublished outbox rows, zero riders over capacity. The initial three-retry
  attempt left 15 PICKED_UP; the five-retry rerun recovered all 300.
* The chaos rerun recorded 221 intermediate client failures, all attributable
  to the scheduled faults: connection refusal/EOF during API restart, and
  location timeouts/503 during Redis outage. No final order was lost.
* SQL invariant checks passed all supported checks; I12, I14 and I16 remain
  explicitly PENDING because they require Redis/SSE/support behavioral checks.

### Observability and contention

The real API/worker Prometheus scrape emitted bounded route/method/status
labels, GPS, dispatch, DB-pool and transaction metrics. No token, secret,
customer ID, rider ID or raw UUID appeared in metric labels. The chaos run
measured API pool acquire wait total 67.917s, 20 configured/idle pool
connections at final scrape, 1,359 empty-acquire events, and observed rider
tuple/transaction lock waits up to 2.86s with lock-timeout errors under the
shared six-CPU Docker workload. This supports reducing request fan-out and
contending rider-row work before increasing pool size; no pool or transaction
implementation was changed.

### SSE, OSS and VROOM

The existing P3 250-stream and stepped k6 evidence remains the source for SSE
performance; it reports the achieved denominator and resource limits in
`artifacts/P3/batch-07/perf/run1-summary.md`. This batch did not repeat a heavy
SSE benchmark concurrently with Claude. Existing P2/P3 SSE behavioral tests
passed in the targeted race set.

H3, Redis Rate and the observability spike remain isolated and reusable; no
competing production implementation was created. The isolated VROOM proof of
concept uses official `ghcr.io/vroom-project/vroom-docker:v1.15.0`, a directed
custom matrix, one capacity-2 vehicle and two shipments. It passed with code 0,
zero unassigned shipments, pickup-before-delivery and service/time-window
constraints. Invalid input returned code 2; an infeasible capacity case returned
zero routes and two unassigned steps. Solver timeout was not run in the
timebox and remains pending.

Evidence is under `artifacts/codex/batch-07/`. Shared `ROADMAP.md` was not
edited; coordination is represented only in this Codex-owned status document.

## Batch 8 status (CODEX-73 through CODEX-84)

Independent P4 verification and source research are recorded in
`artifacts/codex/batch-08/CODEX-73-84-REPORT.md` on the `codex/batch-08`
worktree. The immutable P4 target was `integration/p1` @ `9bcf39a`.

- CODEX-73: VERIFIED locally. Focused unit/race tests and real PostgreSQL/Redis
  integration passed for rate limiting, fallback, H3/surge, admin authorization,
  disabled flags, capacity and cohort isolation. Both `redis_rate/v10` and
  `h3-go/v4` are present in the production dependency graph and executed by
  production paths.
- CODEX-74: VERIFIED locally/audited. Redis GCRA is distributed; fallback is
  intentionally per-process. Existing A/B evidence shows a reproducible
  location-ping p50 increase with the limiter on; no middleware rewrite was
  made.
- CODEX-75: VERIFIED locally. Surge improves workload spread/fairness but has a
  measured pickup-distance cost and no consistent throughput or wait improvement.
- CODEX-76/79/80/81: research findings recorded; no unsupported source reuse,
  production modification, live model call, or generalization claim made.
- CODEX-77: VERIFIED for valid/infeasible/malformed/time-window/unreachable
  cases and timeout-option plumbing. Large-instance early-return timeout proof
  remains pending.
- CODEX-78: isolated matching experiment pending; FoodMatch source reuse is not
  recommended until licensing is established.
- CODEX-82: PENDING stable committed P5 revision from Claude.
- CODEX-83/84: report and research references prepared; public deployment,
  public smoke and CI remain externally blocked.

## Batch 9 status (CODEX-85 through CODEX-97)

Independent verification completed in `artifacts/codex/batch-09/` on isolated
`codex/batch-09`, based on `integration/p1 @ 4cc00b3`.

- CODEX-85: VERIFIED; Batch 8 is an ancestor and Batch 6 evidence remains
  preserved.
- CODEX-86/87/88/94: VERIFIED. Real PostgreSQL/Redis/VROOM batching integration
  passed race x5 (`241.349s`), all P1 SQL violation counts were 0, the negative
  control detected 11/11 mutations, and stale/malformed fallback, capacity,
  solver and matrix fallback paths passed.
- CODEX-89/90/91: VERIFIED as offline research. Benchmark tradeoffs are
  disclosed; FoodMatch remains benchmark-only and LaDe remains unintegrated.
- CODEX-92/93: VERIFIED for the focused independent regression scope; historical
  full-gate evidence remains under `artifacts/P5/batch-09/gate/`.
- CODEX-95: locally ready but BLOCKED for public verification: no approved
  public target, DNS/TLS, CI run, or deployment credentials are available.
- CODEX-96: VERIFIED locally; tracker module tests passed 10/10. Browser E2E
  and public TLS checks remain deployment-dependent.
- CODEX-97: final report is
  `artifacts/codex/batch-09/CODEX-85-97-REPORT.md`.

The shared `ROADMAP.md` was not edited; statuses are recorded here for
coordination with the implementation owner.

## Batch 11 status (CODEX-108 through CODEX-119)

Batch 11 work was performed in isolated `codex/batch-11`, based on
`integration/p1 @ 2679d2a`. Claude's immutable F3 revision
`frontend/f3 @ e4b6db1` was inspected read-only; the active frontend worktree
was not modified. The full coordinated report is
`artifacts/codex/batch-11/CODEX-108-119-REPORT.md`.

- CODEX-108/109: the previous independent F2 PostgreSQL/Redis cursor and
  authorization evidence at `codex/frontend-f2-verification @ 091821d` remains
  valid. The focused readmodel/HTTP/support/promquery package set passed again
  under both normal and `-race` runs on the integrated baseline.
- CODEX-110/118: detached F3 frontend verification passed 103/103 Vitest tests,
  the production build, license scan and secret scan. Live Codex browser
  journeys against a fresh backend remain pending Docker coordination; Claude's
  browser evidence is not relabeled as independent.
- CODEX-111: the real F3 Caddyfile was run against a live backend and detached
  frontend build. SPA fallback, nested navigation, backend precedence, health,
  OpenAPI, Swagger, disabled demo payment, asset 404/cache behavior, local
  `tls internal`, and unauthenticated SSE authorization behavior passed.
  Public TLS/DNS and authenticated SSE streaming were not claimed.
- CODEX-112: support ownership, false-premise, prompt-injection, unavailable
  provider and deterministic fallback paths were source-reviewed and focused
  tests passed. No live provider was used.
- CODEX-113..116: FoodMatch C++ source was inspected without reuse. The
  independent SciPy experiment found large top-K recall loss, a modest route
  proxy benefit from minimum-cost matching, and a one-for-one 420-second wait
  penalty. Recommendations are recorded as REJECT/EXPERIMENTAL/DEFER; no
  dispatch implementation changed.
- CODEX-117: current artifact scans found no real secret. Synthetic scanner
  fixtures and the intentionally documented evaluator webhook identifier were
  distinguished from credentials. Public deployment and publication remain
  blocked by authorization/credentials.

LaDe ML remains deferred. No production dispatch or frontend source was changed
in this batch.
