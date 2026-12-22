# Batch 4 evidence: P1-11 … P1-15 (accept, decline/expiry, release + stops, race barriers, offline revoke)

Branch `p1-batch-04`, based on `p1-batch-03` @ `f5f2ba1`. All runs on 2026-12-22, local Docker Desktop (Windows 11 host; race runs in `golang:1.26.3-bookworm` linux/amd64 containers on network `tomato_default`), PostgreSQL 17.2, Redis 7.4.2. Deployed timers unchanged (offer TTL 30 s, offline 60 s, revoke grace 600 s); short TTLs exist only as in-process test overrides. No secrets, tokens or personal data are stored here (`gate/09_secret_scan.txt`).

| # | Check | Command | Exit | Result | File |
|---|---|---|---|---|---|
| 1 | gofmt | `gofmt -l .` | 0 | no files listed | `gate/01_gofmt.txt` |
| 2 | vet | `go vet ./...` and `go vet -tags integration ./...` | 0 | clean | `gate/02_vet.txt` |
| 3 | build + unit | `go build ./... && go test -count=1 ./...` | 0 | all packages ok | `gate/03_unit.txt` |
| 4 | full integration under race | container `go test -race -tags integration -count=1 -v ./...` | 0 | 147 tests + 21 subtests pass, 0 FAIL, 0 `DATA RACE` (includes TestMigrate* fresh `[1..5]`, upgrades from batch 1/2/3 schemas) | `gate/04_race_full.log` |
| 5 | concurrency ×5 under race | `make concurrency` regex (31 tests incl. new accept/expiry/cancel/pickup/revoke/delivery races), `-count=5` | 0 | 155/155 pass, 0 races. Interleavings seen: accept-vs-expiry boundary 7/3 (×4) and 8/2 accepted/expired; pickup-vs-revoke pickup won 1–3/10; cancel-vs-accept accept first 0–2/10 per run | `gate/05_concurrency_x5.log` |
| 6 | mutation negative control | `python artifacts/P1/batch-04/negative_control.py` | 0 | 9/9 mutations detected by a failing assertion; every mutated file restored (sha256 verified) | `gate/06_mutations.txt`, `negative_control.py` |
| 7 | OpenAPI lint | `redocly/cli:1.25.15 lint api/openapi.json` | 0 | valid, 0 errors, 5 warnings (unchanged from batch 3) | `gate/07_redocly.txt` |
| 8 | compose smoke (rebuilt stack) | `bash scripts/smoke_local.sh` | 0 | 97/97 (was 74): real 30 s expiry, old accept 409 `OFFER_EXPIRED`, accept + replay, pickup, delivery + replays, decline + redispatch, cancel releasing an offer | `gate/08_smoke.txt` |
| 9 | API-driven traffic | `WEBHOOK_SECRET=… python scripts/populate_p1.py http://127.0.0.1:8080 60 10 20261222` | 0 | 60 READY orders, 10 riders × cap 2: 20 offers visible after READY and after 70 s; 14 accepts (+14 replays 200), 3 declines, 11 pickups, 8 deliveries (+8 replays 200), 3 cancels while assigned, 12 cancels while pending | `populate_p1.txt` |
| 10 | independent invariant SQL | `psql … < tests/sql/p0_invariants.sql` / `p1_invariants.sql` | 0 / 0 | P0 38 checks / 0 violations; P1 38 checks / 0 violations (offers 15 ACCEPTED, 243 EXPIRED, 4 DECLINED; claims 9 DELIVERED; stops 21 COMPLETED, 6 CANCELLED) | `p0_invariants.txt`, `p1_invariants.txt` |
| 11 | invariant-SQL negative control | `TestP1InvariantSQLDetectsInjectedViolations`, `TestP1AssignmentInvariantSQLDetectsInjectedViolations` (in run 4) | 0 | 9/9 and 11/11 planted classes detected | `gate/04_race_full.log` |
| 12 | real DB upgrade | compose `migrate` on the batch-3 database | 0 | `migrations applied: [5]`; schema_migrations `1,2,3,4,5` | (command output in completion report) |
| 13 | secret scan | grep for `.env` values, JWT shape, personal identifiers | — | PASS (only the published eval webhook secret, pre-existing docs) | `gate/09_secret_scan.txt` |

## Mutations (run 6)

| ID | Guard removed | Caught by |
|---|---|---|
| M1 | guarded accept `n.t < o.expires_at` **and** CHECK `offers_accept_before_deadline` (two independent layers) | `TestAcceptAfterDeadlineExpiresAndRedispatches` (got 200, want 409) |
| M2 | delivery releases the exact claim | `TestPickupDeliveryReleaseAndStopPlan` |
| M3 | revoke requires READY (candidate query + locked check) | `TestOfflineRevokeNeverWithoutKnownStaleEvidence` |
| M4 | rider assignment fence | `TestRiderAssignmentFence` (domain unit) |
| M5 | UNKNOWN presence is not offline | `TestOfflineRevokeNeverWithoutKnownStaleEvidence` |
| M6 | pickup ends the PICKUP stop | `TestPickupDeliveryReleaseAndStopPlan` |
| M7 | revoke ends the stops REVOKED | `TestOfflineRevokeBeforePickup` |
| M8 | late accept commits the expiry before 409 | `TestAcceptAfterDeadlineExpiresAndRedispatches` |
| M9 | cancel after accept ends the stops CANCELLED | `TestPickupDeliveryReleaseAndStopPlan` |

The first attempt at M1 removed only the UPDATE guard; the CHECK constraint still rejected the write (500), which shows the second layer works. The first attempt at M2 did not compile and was rewritten. Only the final run counts.

## Known gaps

- Cancel-vs-accept is a real race, so the accept-first ordering is not hit in every run (0/10 in two of five runs). The accept-then-cancel path is covered deterministically by `TestPickupDeliveryReleaseAndStopPlan` (stops ended CANCELLED, claim released CANCELLED).
- P1-03 reconciler and P1-16 … P1-19 (wake consumption, refill tests, crash/reconcile, P1 deploy smoke) are not part of this batch.
- No public deployment, repository or CI (P0-02/P0-15/P0-16/P0-17 still blocked on authorization).
- No new third-party dependency or copied source in this batch; see `docs/OSS_INTEGRATION_MATRIX.md` for the reuse decisions.
