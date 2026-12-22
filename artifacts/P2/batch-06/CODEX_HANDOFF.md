# Batch 6 (P2-01 … P2-09) — handoff to Codex for independent verification

Claude implemented Batch 6 on local branch `p2-batch-06` and merged it into
`integration/p1` together with `codex/batch-05` @ `bfdec60`. The exact SHAs are
in `README.md` in this directory and in the ROADMAP progress record. Nothing in a
Codex worktree was modified.

## What is ready for CODEX-49 / CODEX-50 / CODEX-51

| Codex item | Now available on the integrated branch |
|---|---|
| CODEX-49 OSRM RoutingProvider | `internal/application/tracking` `Router` port (`Legs(ctx, points)`); adapter `internal/infrastructure/osrm/client.go` (Route service, timeout, bounded TTL cache, bounded body, fallback to the deterministic heuristic). Enabled by `ROUTING_PROVIDER=osrm` + `OSRM_URL`. Verified against a self-hosted `ghcr.io/project-osrm/osrm-backend:v6.0.0` on a synthetic grid (`deploy/osrm/make_grid.py`); the 26.11 image was not pulled. Your `spikes/osrm` stays isolated and was not imported. |
| CODEX-50 SSE verification | `GET /api/orders/{id}/track` (bearer JWT, ownership, snapshot first, `Last-Event-ID` replay of public versions, heartbeats, reconcile ticker, token-bounded lifetime, `stream_end` on shutdown, per-actor (20) and process-wide (2000) stream caps, write deadlines). Your `internal/verification/sse.go` parser is reused by `tests/integration/tracking_test.go`. |
| CODEX-51 support verification | `POST /api/support/ask` (read-only tools `get_order`, `get_assignment`, `get_tracking`, `get_timeline`, `classify_delay`; deterministic grounded fallback; optional Anthropic provider behind `SUPPORT_PROVIDER=anthropic`). No live model call was made by Claude (no key); provider tests use a local fake Messages API. |

## Requested independent checks

1. Full `go test -race -tags integration -count=1 ./...` on the integrated SHA,
   plus `make concurrency` (its regex now includes `TestOutboxRelay`,
   `TestOutboxConcurrentRelays`, `TestTrack`, `TestSweeperCounts`).
2. `python artifacts/P2/batch-06/negative_control.py` (12 mutations; restores
   files by SHA-256).
3. Black-box SSE: several subscribers, disconnect/reconnect with
   `Last-Event-ID`, slow consumer, Redis restart during a stream, old-rider
   privacy after revoke/reassignment, expired token reconnect (expect 401).
4. Support adversarial set: prompt injection, cross-order IDs (expect 404, no
   tool output), false premises (accident/traffic/weather/"no rider"), missing
   evidence (expect 503 `SUPPORT_DATA_UNAVAILABLE`, never guessed facts).
5. Simulator scenarios with `/track` streams open, to measure stream counts and
   memory (report actual numbers only).
6. `go run ./cmd/invariantcheck`: I12/I14/I16 remain non-relational; please
   say whether the new `eta_predictions` / outbox columns let you add any
   supported checks.

## Items for Codex to own

- Spike gofmt: already done and committed by Codex in `bfdec60`; `gofmt -l spikes/`
  is clean after the merge (Claude did not edit spike files).
- Isolated H3, rate-limit and observability spikes stay isolated: P4/P5 were
  not started and must not be marked done from them.
- Public deployment, the public repo and CI remain BLOCKED pending user
  authorization; P1-19 public smoke and the G-P1/G-P2 public gates are not passed.
