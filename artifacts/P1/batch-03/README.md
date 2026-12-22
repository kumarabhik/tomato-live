# Batch 3 evidence: P1-01 … P1-10 (dispatch reservation, location, sessions, offers)

All runs below were executed on 2026-12-22 against the working tree of branch `p1-batch-03` that became code commit `c054f32` (the only edit after the gate is this README and ROADMAP.md).

- **Host:** Windows 11, AMD Ryzen 7 4800H (8C/16T), Docker Desktop.
- **Services:** PostgreSQL 17.2 and Redis 7.4.2 (digest-pinned, `deploy/compose.yaml`).
- **Race runs:** `golang:1.26.3-bookworm` on network `tomato_default`, because the Windows host cgo toolchain cannot run `-race`.

No secrets, JWTs or personal data are stored here. A scan for the deployed password, webhook secret, JWT key, `eyJ`, `whsec_` and `Bearer <token>` found 0 files.

## Gate results

| Check | Command (summary) | Exit | Result | File |
|---|---|---|---|---|
| gofmt, vet (both build tags), unit | `gofmt -l .`, `go vet ./...`, `go vet -tags integration ./...`, `go test -count=1 ./...` | 0 | no files to format, vet clean, all unit packages ok | `lint_unit.txt` |
| Integration, host | `go test -tags integration -count=1 ./...` | 0 | all packages ok | `integration_host.txt` |
| Integration, race detector | `go test -race -tags integration -count=1 -v ./...` (container) | 0 | 129 top-level tests and 21 subtests pass, 0 fail, 0 `DATA RACE` | `race_full.log` |
| Repeated concurrency | `go test -race -tags integration -count=5 -run '<make concurrency regex>'` (container) | 0 | 115/115 pass (23 distinct P0 and P1 race tests ×5), 0 `DATA RACE` | `race_concurrency_x5.log` |
| Mutation negative control | `python artifacts/P1/batch-03/negative_control.py` | 0 | **9/9 mutations detected**; source restored byte-for-byte (sha256 of every changed or untracked file compared before and after; only this output file differed) | `negative_control.txt`, `negative_control.py` |
| Invariant-SQL negative control | `TestP1InvariantSQLDetectsInjectedViolations` (in the race run) | 0 | 9/9 injected violation classes detected by `tests/sql/p1_invariants.sql` | `race_full.log` |
| Fresh migrations | every integration test migrates a fresh database `[1 2 3 4]` | 0 | pass | `race_full.log` |
| Existing-DB upgrade | `TestMigrateUpgradeFromBatch1Schema` (`[3 4]`), `TestMigrateUpgradeFromBatch2Schema` (`[4]`, data preserved, re-run no-op) | 0 | pass | `race_full.log` |
| Upgrade of the real compose DB | Existing compose database (Batch 2 schema, 307 orders) migrated by the new image: `migrations applied: [4]`, later rebuild `[]` | 0 | P0 invariants before upgrade 38/0 | `p0_invariants_pre_upgrade.txt` (the console line `[4]` was observed, not saved to a file) |
| Compose smoke | `bash scripts/smoke_local.sh` (rebuilt image) | 0 | **74/74 PASS**; READY → offer visible 0 s; offer visible → expired 31 s (window 27–36 s, deployed 30 s TTL) | `smoke_local.txt`, `compose_up.txt` |
| API-driven P1 traffic | `python scripts/populate_p1.py http://127.0.0.1:8080 60 10 20261222` | 0 | 60 READY orders, 10 riders × capacity 2: 20 offers visible (= capacity, max 2 per rider) after READY and again after 70 s; 12 cancels | `populate_p1.txt` |
| Independent invariants, P0 | `psql < tests/sql/p0_invariants.sql` | 0 | 38 checks, **0 violations** | `p0_invariants_post.txt` |
| Independent invariants, P1 | `psql < tests/sql/p1_invariants.sql` | 0 | 24 checks, **0 violations**. Population: 188 offers (20 PENDING / 142 EXPIRED / 26 CANCELLED), 188 claims (20 RESERVED / 142 released by expiry / 26 by cancel), 168 wake events | `p1_invariants_post.txt` |
| OpenAPI | `redocly/cli:1.25.15 lint` | 0 | 0 errors, 5 warnings (same as baseline: info-license, 4 health/docs 4xx) | `redocly.txt` |
| Offers read path | `TestOffersPollUsesPendingIndex`, `BenchmarkOffersPoll` (20k historic offers, 200 riders) | 0 | Index Scan on a pending-only partial index, no seq scan, < 100 buffers. Serial 3.55 ms/op, parallel-16 0.52 ms/op on this laptop through the Docker Desktop port, a baseline only | `bench_offers_poll.txt` |

## Required Batch 3 tests → test names

| Requirement | Test |
|---|---|
| Multiple dispatch jobs racing for one order | `TestConcurrentDispatchJobsSameOrder` (50 jobs → 1 claim) |
| Orders competing for capacity | `TestOrdersCompeteForRiderCapacity` (100 orders, 1 capacity-2 rider → 2 reserved, 98 deferred) |
| Nearest unavailable, next chosen | `TestNearestUnavailableNextEligibleChosen` (full / offline / unknown / stale GPS / disabled) |
| Last free slot race | `TestConcurrentReservationsLastFreeSlot` (20 racers → 1) |
| Out-of-order Redis updates | `TestStrictSessionOutOfOrderSequence` |
| Old session after rotation | `TestOldSessionRejectedAfterRotation`, `TestRotateHydrateInterleaving` |
| Redis flush and recovery | `TestRedisFlushAndRecovery`, `TestNoCacheBootstrapFromJWT`, `TestLocationRedisDown` |
| Repeated stationary coordinates | `TestStationaryPingsKeepOnlineWithoutSQLWrites` (pg_stat writes = 0, with a positive control) |
| Cohort isolation | `TestCohortIsolationGhostRiders`, `TestZeroRiderCohortFallbackGenuinePingOnly`, `TestDispatchGlobalCoordinates` |
| Worker crash before / after reservation commit | `TestWorkerCrashBeforeReservationCommit`, `TestWorkerCrashAfterReservationCommitBeforeAck` |
| P0 regression | the whole P0 suite inside `race_full.log` and `integration_host.txt`; P0 smoke steps inside the 74 smoke checks |

## Mutations (negative_control.py)

| ID | Mutation | Detected by |
|---|---|---|
| M1 | cohort isolation removed (scope, rank and reservation) | `TestCohortIsolationGhostRiders` |
| M2 | free-slot filter and `uq_live_slot_claim` removed | `TestConcurrentReservationsLastFreeSlot` |
| M3 | sequence fence removed from the ingest Lua | `TestStrictSessionOutOfOrderSequence` |
| M4 | expiry ignores the DB deadline | `TestOfferExpiryRedispatchesUntriedThenReuses` |
| M5 | non-monotone epoch activation | `TestNoCacheBootstrapFromJWT` |
| M6 | READY without its dispatch job | `TestReadyAtomicWithDispatchJob` |
| M7 | stale trustworthy GPS dispatchable | `TestNearestUnavailableNextEligibleChosen` |
| M8 | old session epoch accepted | `TestOldSessionRejectedAfterRotation` |
| M9 | cancel does not release the claim | `TestCancelReleasesPendingOffer` |

The first run of an earlier M1 (scope left intact) was *not* detected. Isolation also holds through the cohort-scoped GEO key, so M1 was strengthened to remove all three layers. That was a gap in the mutation, not in the product.

## Pending (out of batch scope; nothing faked)

- **Accept (P1-11):** the route still answers `501 FEATURE_NOT_READY`. Accept-vs-expiry boundary races and 100 accepts on one offer belong to P1-14.
- **Decline and the three-successive-offers regression (P1-12):** expiry and redispatch are verified here; decline is not implemented.
- **Pickup/delivery claim release and the stop plan (P1-13):** only the cancel release is implemented.
- **Offline revoke after the 600 s grace (P1-15):** not implemented. `KnownOfflineFor` exists and is unit-tested.
- **Wake consumer (P1-16/17):** wake rows are written per release and stay `QUEUED`. Dispatch currently relies on the ≤ 2 s jittered retry of deferred jobs.
- **Reconciler and dead-job alert (P1-18):** not implemented. Lease expiry and the 200 ms poll fallback are verified.
- **Public smoke (P1-19 deploy part):** blocked, because there is no authorized hosting target.
