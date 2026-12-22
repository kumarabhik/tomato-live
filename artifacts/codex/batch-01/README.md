# Codex simulator batch 01 evidence

Branch: `infra/codex-simulator`

Base revision: `9e6b851`

Scope: independent public-HTTP simulator preparation only. No live backend,
database, Redis, deployment, or public smoke claim is made by this artifact.

## Implemented

- P3-01 subset: public API client, actor hook, stable order idempotency keys,
  raw-byte HMAC payment signing, moving rider pings, offer polling, legal
  acceptance/pickup/delivery calls, configurable rates and graceful signal
  cancellation.
- P3 metrics subset: endpoint status counts, request p50/p95/p99 latency,
  workload counters, seed, duration and JSON output.
- Prepared A-F command configurations and deployment checklist in
  `docs/codex-simulator.md`.
- Simulator-only tests cover validation, exact HMAC, Bearer/idempotency headers,
  deterministic seeded order generation, metrics aggregation and error status
  accounting.

## Verification commands

The following commands were run in this worktree and completed with exit code 0:

```text
gofmt -w cmd/simulator/main.go internal/simulator tests/simulator
go test ./...
go test -race ./internal/simulator ./tests/simulator ./cmd/simulator
go vet ./...
```

The focused race run is simulator-local. It is not evidence that PostgreSQL,
Redis, dispatch invariants, or a deployed backend pass.

## Known gaps

The independent SQL invariant checker, SSE subscriber/latency recorder, fault
injection harness, and actual integrated scenario runs remain unimplemented.
Those require P1/P2 backend routes and an approved functional deployment.
