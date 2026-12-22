# Codex Batch 4 verification report

Date: 2026-12-22. Immutable backend under test: Claude `5ef227d` (Batch 5),
cherry-picked into this isolated branch as `e7dff77`. Codex Batch 3 baseline is
`7bf8b58`; current uncommitted Batch 4 work adds isolated tooling and simulator
accounting only. Claude's active worktree was not modified.

## CODEX-33 and CODEX-37: Scenario C accounting

The original 299 result was a simulator defect. `Run` launched create
goroutines into the same wait group as background workers, then immediately
cancelled the context for `--no-delivery` after issuing requests. In-flight
creates were therefore cancelled. The simulator also returned early from
workflow failures and did not expose requested, paid, failed, or phase timing
counts.

The fix adds a separate order wait group, waits for every create workflow before
cancelling no-delivery workers, counts failures, and records deterministic phase
metrics. The repeat was run with seed `20261224`, 100 riders, 300 orders,
capacity 2, and 120 seconds:

| Field | Result |
|---|---:|
| requested | 300 |
| `/api/orders` attempted/success/failure | 300 / 300 / 0 |
| committed PostgreSQL orders | 300 |
| committed order idempotency rows | 300 |
| paid / READY | 300 / 300 |
| offered / assigned | 198 / 198 |
| picked up / delivered / cancelled | 0 / 0 / 0 |
| queued READY remaining | 102 |
| failed operations | 0 |
| live claims | 198; capacity violations 0 |

Raw output: `artifacts/codex-batch-04-scenario-c-repeat.json`.

## CODEX-34/35: integration and Batch 5 verification

The isolated branch preserves the full history and includes Claude Batch 5.
Selected critical tests passed individually: pickup capacity retention,
Redis flush/session rotation recovery, worker crash before/after reservation,
expiry redispatch, offline revoke, duplicate dispatch, concurrent acceptance,
and accept-versus-expiry.

A combined selected invocation once failed at `TestOrdersCompeteForRiderCapacity`
with “jobs did not drain in 50 rounds”; rerunning that test alone passed in
6.328s. This is recorded as a test-environment/shared-Redis interaction to
investigate, not as a clean combined-suite pass.

## CODEX-36: invariants

The independent SQL checker inspected 2,110 orders and 936 claims with zero
supported violations. I12 and I16 are exercised by passing real location flush,
rotation, replay, stale/UNKNOWN, stationary, and reconnection integration tests,
but remain pending in the SQL checker because their authority spans Redis/API
state. I14 remains pending because support tools are not implemented in this
backend. Existing planted SQL negative controls passed and detected all 20
injected P1 violation classes.

## CODEX-38–41: isolated readiness work

* OSRM: the official pinned `26.11-assertions-debian` pull was retried but did
  not complete within the timebox. The public Route/Table proof remains
  executable; self-hosted execution is not claimed.
* H3: added tested READY-demand/fresh-free-slot aggregation at a pinned H3
  resolution, without changing dispatch.
* Rate limiting: added tested `redis_rate/v10` GCRA adapter with actor/namespace
  isolation, bounded local `x/time/rate` fallback, and Redis outage coverage.
  GPS and normal API budgets remain separate caller namespaces.
* Observability: added an isolated Prometheus/OpenTelemetry readiness module
  covering HTTP, queue, offers, GPS, DB, worker, Redis, and SSE metrics. Labels
  exclude order/customer/rider IDs.

## Commands and gaps

Passed: simulator/unit tests, H3 tests, rate adapter tests, observability build
and run, selected Batch 5 integration tests, negative controls, invariant
checker, and the earlier Batch 3 full/race/vet/build evidence. Final full
regression and `git diff --check` are required before commit.

Remaining P2 dependencies: SSE/tracking, support tools, full I12/I14/I16
coverage, self-hosted OSRM execution, and investigation of the combined
`TestOrdersCompeteForRiderCapacity` drain interaction.
