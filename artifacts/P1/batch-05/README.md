# Batch 5 evidence: checkpoint + P1-16 … P1-19 + P1-03 reconciler

Branch `p1-batch-05`, based on `p1-batch-04` @ `742d11c`. Two commits:
- checkpoint `5ef227d` (capacity regression, layering fix, session recovery);
- implementation `e19a6b8` (wake consumer, reconnect hint, reconciler, migration 0006).

All gate runs below are against **`e19a6b8`**, with a clean tree except this folder.

Environment: all runs on 2026-12-22, local Docker Desktop on a Windows 11 host, PostgreSQL 17.2, Redis 7.4.2. Race runs used `golang:1.26.3-bookworm` linux/amd64 containers on network `tomato_default`.

Deployed timers are unchanged: offer TTL 30 s, offline 60 s, revoke grace 600 s. Short TTLs exist only as in-process test overrides.

No secrets, tokens or personal data are stored here (`11-secret-scan.txt`). **Every run was executed by Claude; none is independent** (see `CODEX_HANDOFF.md`).

| # | Check | Command | Exit | Result | File |
|---|---|---|---|---|---|
| 1 | gofmt, vet, build | `gofmt -l .`; `go vet ./...`; `go vet -tags integration ./...`; `go build ./...` | 0 | clean | `01-fmt-vet-build.txt` |
| 2 | unit | `go test -count=1 ./...` | 0 | all packages ok (new: `application/wake` decision table, `archtest`) | `02-unit.txt` |
| 3 | full integration under race | container `go test -race -tags integration -count=1 -v ./...` | 0 | 166 tests + 32 subtests pass, 0 FAIL, 0 `DATA RACE`. Includes TestMigrate* (fresh `[1..6]`, upgrades from the batch 1–4 schemas) | `03-race-full.txt` |
| 4 | concurrency ×5 under race | `make concurrency` regex (44 tests, now including capacity-after-pickup, wake, reconnect, reconciler and session recovery), `-count=5` | 0 | 220/220 pass, 0 races | `04-concurrency-x5.txt` |
| 5 | compose rebuild + real DB upgrade | `docker compose … up -d --build --wait` | 0 | `migrations applied: [6]`; schema_migrations `1..6`. The 339 pre-0006 QUEUED wakes were all consumed → `OBSOLETE:RIDER_NOT_DISPATCHABLE_OFFLINE` (riders offline for hours) | `05-compose-rebuild.txt` |
| 6 | compose smoke | `bash scripts/smoke_local.sh` | 0 | 97/97, including the real 30 s expiry (observed 30 s), a next-rider offer after the timeout, accept, pickup, delivery, decline and redispatch | `06-smoke.txt` |
| 7 | mutation negative control | `python artifacts/P1/batch-05/negative_control.py` | 0 | 11/11 detected; files restored (sha256) and `git status` unchanged | `07-negative-control.txt` |
| 8 | API-driven traffic | `populate_p1.py http://127.0.0.1:8080 60 10 20261222` | 0 | 60 READY orders, 10 riders × cap 2. 20 offers visible (max 2 per rider) both after READY and after 70 s. 14 accepts (+14 replays), 3 declines, 11 pickups, 8 deliveries (+8 replays), 3 cancels while assigned, 12 while pending | `08-populate.txt` |
| 9 | independent invariant SQL on that DB | `psql < tests/sql/p0_invariants.sql` / `p1_invariants.sql` | 0 / 0 | P0 38 checks / 0 violations. P1 43 checks (38 + W01–W05) / 0 violations. Wakes: every one final (CONSUMED 31, NO_ELIGIBLE_WORK 3, OBSOLETE 376 including the 339 legacy ones), 0 QUEUED/RUNNING/DEAD | `09-p0-invariants.txt`, `09-p1-invariants.txt` |
| 10 | OpenAPI lint | `redocly/cli:1.25.15 lint api/openapi.json` | 0 | valid, 0 errors, 5 warnings (unchanged) | `10-openapi-lint.txt` |
| 11 | secret scan | `.env` values, JWT shape, email shape, home paths | — | PASS | `11-secret-scan.txt` |
| 12 | invariant-SQL negative controls | `TestP1InvariantSQLDetectsInjectedViolations` 9/9, `TestP1AssignmentInvariantSQLDetectsInjectedViolations` 11/11, new `TestP1WakeInvariantSQLDetectsInjectedViolations` 4/4 (W04 is index-guarded) | 0 | all detected (in run 3) | `03-race-full.txt` |

## Mutations (run 7)

| ID | Guard removed | Caught by |
|---|---|---|
| B5-M1 | pickup must not release the slot | `TestPickupKeepsCapacityUntilDelivery` |
| B5-M2 | session `recover` flag after a Redis flush | `TestRedisFlushAndRecovery` |
| B5-M3 | sequence stored with the epoch in `sess` | `TestSessionSequenceStateNotResurrected` |
| B5-M4 | wake keeps waiting while candidates are RUNNING/locked | `TestWakeRetriesWhileCandidateRunningOrLocked` |
| B5-M5 | wake radius | `TestWakeSchedulesOldestEligibleWithinRadius` |
| B5-M6 | UNKNOWN presence is not offline (wake) | `TestWakeDecisionTable` |
| B5-M7 | reconciler restores a missing dispatch job | `TestReconcilerRestoresMissingAndDeadDispatchJobs` |
| B5-M8 | reconciler per-generation cap | `TestReconcilerRestoresMissingAndDeadDispatchJobs` |
| B5-M9 | reconciler expires overdue offers | `TestReconcilerRepairsMissingAndOverdueExpiry` |
| B5-M10 | reconnect hint emitted | `TestReconnectEmitsCoalescedWakeHint` |
| B5-M11 | application must not import infrastructure | `TestLayerDependencies` |

## Observed interleavings

`TestConcurrentDeliveriesRefillFromWaitingBacklog`:
- The wake fast path refilled 19/20 slots (race full) and 18, 18, 18, 18, 17 of 20 (concurrency ×5).
- The rest ended `OBSOLETE:RIDER_FULL`: the job of that rider's wake had already filled another rider's slot.
- The polling backstop then filled 20/20 every time, with no DEAD wake.

## Flake fixes, with their reproductions (D32 §6)

- `TestOrdersCompeteForRiderCapacity`: failed 1 of 5 on the untouched `742d11c` tree.
- `TestAcceptVersusExpiryAtDeadline`: one full-suite failure, 8 generations inside `offerFor`.
- `TestConcurrentDeliveriesRefillFromWaitingBacklog`: hit the 50-round bound.
- `TestWebhookSignatureAndFreshness`: `+31 s` accepted on a slow host.

All four are harness timing problems, fixed without weakening any assertion. Since the fixes, the full suite passed twice on the host, plus runs 3 and 4 above.

## Known gaps

- **P1-19 public part BLOCKED.** The ticket asks for a deployed P1 smoke, and no hosting is authorized. The same smoke passed locally (run 6). Gate G-P1 requires "public endpoint updated", so **G-P1 is not passed**.
- No independent Codex run (`CODEX_HANDOFF.md`).
- P1-18 "relay failure": the public/internal outbox relay arrives with P2 (SSE). Wake-consumer failure, Redis failure, lease expiry and worker crash are covered.
- Pre-existing presence-sweep over-count (D32, last note). No correctness effect.
- No new third-party dependency or copied source in this batch (`docs/OSS_INTEGRATION_MATRIX.md` unchanged).
