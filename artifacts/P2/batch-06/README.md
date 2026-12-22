# Batch 6 evidence: P2-01 … P2-09 (route plan ETA, outbox relay, SSE tracking, grounded support)

Branch `p2-batch-06`, based on `integration/p1` @ `3dfc672`. Commits:
- implementation `38032e1`;
- `0ac627b` (drops the unused `NotReady` response from the spec; updates `docs/ROUTE_MAP.md`).

Runs 1–2 and 4–14 were executed on the working tree that became `38032e1`. Run 8 (Redocly) was repeated on `0ac627b`. The combined Claude + Codex regression on `integration/p1` is in `combined/`.

Environment: 2026-12-22/23, local Docker Desktop on Windows 11, PostgreSQL 17.2, Redis 7.4.2. Race runs used `golang:1.26.3-bookworm` linux/amd64 containers on network `tomato_default`. OSRM: self-hosted `ghcr.io/project-osrm/osrm-backend:v6.0.0` on 127.0.0.1:55000, serving a synthetic grid built by `deploy/osrm/make_grid.py` (no OSM extract). Deployed timers are unchanged: offer TTL 30 s, offline 60 s, revoke grace 600 s. Short timers are only in-process test overrides.

No secrets, tokens or personal data are stored here (`14-secret-scan.txt`). **Every run was executed by Claude; none is independent** (see `CODEX_HANDOFF.md`). No live Anthropic API call was made (no key is configured). Provider behaviour was verified against a local fake Messages API only.

| # | Check | Command | Exit | Result | File |
|---|---|---|---|---|---|
| 1 | gofmt, vet, mod verify | `gofmt -l cmd internal tests scripts`; `go vet -tags integration ./...`; `go mod verify` | 0 | Clean. `spikes/` was unformatted at that time; Codex owns it and fixed it in `bfdec60` (see `combined/`) | `01-gofmt-vet.txt` |
| 2 | unit + integration on the host, with real OSRM | `go test -tags integration -count=1 ./...` (`TEST_OSRM_URL` set) | 0 | All packages ok | `02-integration-host.txt` |
| 3 | full integration under race | container `go test -race -tags integration -count=1 ./...` | 1 | Every package ok except `TestOpenAPIMatchesRouteTable`. The run started before the spec edit that marks track as implemented. Re-run of that package: pass, 0 races (`03b`). The full race run is repeated on the final tree in `combined/` | `03-race-integration.txt`, `03b-race-http-rerun.txt` |
| 4 | unit | `go test -count=1 ./...` | 0 | 27 packages ok (includes archtest) | `04-unit.txt` |
| 5 | concurrency ×5 under race | `make concurrency` regex (54 tests; now also `TestOutboxRelay*`, `TestOutboxConcurrentRelays*`, `TestTrack*`, `TestSweeperCounts*`), `-count=5` | 0 | 270/270 pass, 0 data races | `05-concurrency-x5.txt` |
| 6 | migrations | `go test -tags integration -run Migrat -v ./internal/infrastructure/postgres/` | 0 | Fresh `[1..7]`; upgrades from the batch 1–5 schemas; new `TestMigrateUpgradeFromBatch5Schema` (stray lease on a published row cleared; CHECK enforced). Real compose DB `1..7` | `06-migrations.txt` |
| 8 | OpenAPI lint | `redocly/cli:1.25.15 lint api/openapi.json` | 0 | Valid, 0 errors, 5 warnings (the same 5 as batch 5) | `08-redocly.txt` |
| 9 | mutation negative control | `python artifacts/P2/batch-06/negative_control.py` | 0 | 12/12 detected; files restored (sha256); `git status` unchanged. The first run found two gaps, fixed before this run (below) | `09-negative-control.txt` |
| 10 | compose rebuild + real DB upgrade | `docker compose … up -d --build --wait` | 0 | API healthy; migration 7 applied to the existing DB | `10-compose-rebuild.txt` |
| 11 | compose smoke (P0 + P1 + P2 M1–M7) | `bash scripts/smoke_local.sh` | 0 | 122 passed / 0 failed. P2 section: tracked order → offer → accept, SSE opened before movement (snapshot first, `READY→PICKED_UP→DELIVERED`, ids strictly increasing, ≥3 live locations all for the current assignment, no ids on location/ETA frames, ETA updates, server closes after DELIVERED), foreign customer 404, support (rider assigned, ETA grounded, mode labelled, tool calls, false premise rejected, cross-order 404) | `11-smoke-local.txt` |
| 12 | API-driven traffic | `populate_p1.py` (seed 20261222, 60 orders, 10 riders × cap 2) | 0 | 14 accepts (+14 replays), 3 declines, 11 pickups, 8 deliveries (+8 replays), 15 cancels; offers per rider ≤ 2 | `12-populate.txt` |
| 13 | independent invariants on that DB | `psql < tests/sql/p0_invariants.sql`, `p1_invariants.sql`; Codex `go run ./cmd/invariantcheck` (before and after populate) | all 0 | 0 violations in every SQL check. Checker: every supported check PASS, 0 violations. I12/I14/I16 reported as pending (not relational) | `13-invariants.txt` |
| 14 | secret scan | configured `.env` values (DB password, webhook secret, JWT signing key), JWT shapes, `sk-ant-`, bearer JWTs | — | CLEAN | `14-secret-scan.txt` |

## Mutations (run 9)

| ID | Mutation | Caught by |
|---|---|---|
| B6-M1 | Plan fence always passes (position shown after the claim ended) | `TestPlanFenceHidesPositionWhenClaimEnded` |
| B6-M2 | Sweeper counts stale presence again (pre-fix over-count) | `TestSweeperCountsActualRemovalsBeyondBatch` |
| B6-M3 | Outbox lease ignores live leases | `TestOutboxRelayAtLeastOnceCrashAndRetry` |
| B6-M4 | SSE re-sends an already-sent version | `TestTrackReplayAndDuplicatePublication` |
| B6-M5 | Stream outlives the token | `TestTrackBoundsAndTokenExpiry` |
| B6-M6 | No write deadline (slow consumer never closed) | `TestTrackSlowConsumerIsClosedByWriteDeadline` |
| B6-M7 | Shutdown does not end streams | `TestTrackServerShutdownEndsStreams` |
| B6-M8 | NO_ELIGIBLE_RIDER claimed without recorded evidence | `TestReadyWithoutEvidenceDoesNotInventRiderShortage` |
| B6-M9 | Accident premise silently accepted | `TestFalsePremises` |
| B6-M10 | Provider intent not validated | `TestProviderFailuresFallBack` |
| B6-M11 | Own pickup counted as a preceding stop | `TestSecondOrderIncludesPrecedingStops` |
| B6-M12 | Outbox row not written with the business event | `TestOutboxRelayAtLeastOnceCrashAndRetry` |

Gaps found by the first run and fixed (not by weakening anything):
- **B6-M1:** the original mutation only failed to compile. It was replaced by an always-pass fence, which the test catches.
- **B6-M4 was not detected.** Duplicate publication had only been exercised after CANCELLED, where the stream closes anyway. `TestTrackReplayAndDuplicatePublication` gained a non-terminal phase: it re-publishes every event while the order is READY and waits three reconcile ticks, then asserts no repeated `order_status`/`order_event` frame. It passed 3/3 on unmodified code and then caught the mutation.

## Defects found by tests during the batch (fixed in `38032e1`)

- **Token lifetime.** The SSE stream could outlive its token by the 30 s verifier leeway, so a reconnect was accepted. The stream now ends at `exp + ClockLeeway`, the same instant verification starts refusing.
- **`stops_before`.** It counted the order's own pickup. Now only other orders' stops count; the own pickup adds service time.
- **Presence sweeper `geo_removed`.** It counted every stale presence member, not actual GEO removals (Batch 5 follow-up).
- **Migration upgrade tests.** They hard-coded version lists that a new migration breaks. They now compute the expected sequence exactly, so the check is no weaker.

## Not claimed

Public deployment and public smoke (P0-15/16, P1-19, P2-09 public part, G-P1, G-P2) are not claimed. No live Anthropic call was made. OSRM was tested on a synthetic grid with v6.0.0, not on an OSM extract and not with 26.11. No load or SSE memory measurements were taken. No P3/P4/P5 work is claimed.
