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
