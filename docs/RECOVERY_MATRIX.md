# Recovery matrix (P3-05)

Each requested failure mode is listed with its deterministic regression test against real PostgreSQL 17 and Redis 7 (`tests/integration`, `-tags integration`, also run under `-race`), and with process-level evidence where it applies.

**Fault harness reuse.** Codex's `tests/blackbox/race_harness_test.go` is an env-gated placeholder that only fans out `GET /health/ready`. It injects no faults, so it is recorded as reused-but-insufficient. Process-level faults (container restart, SIGKILL, Redis flush and outage, API restart during live traffic) are injected by `scripts/p3/chaos_events.sh` through `run_scenario.sh` on an isolated stack. The results are in `artifacts/P3/batch-07/recovery/`.

| Failure mode | Expected behaviour (design) | Deterministic test(s) | Process-level evidence |
|---|---|---|---|
| Worker restart (graceful) | Leasing stops and in-flight jobs drain; others resume | `TestWorkerShutdownDrainsInFlightJobs` (batch 7). It **failed on 7cf92bb**: the handler context inherited shutdown cancellation, so a graceful restart rolled the in-flight job back to a retry. Fixed in 00982ba; mutation B7-M13 detects a revert. Related: `TestDrainLivenessWithWorkArrivingDuringDrain` (queue liveness) | chaos t+30 s `compose restart worker` |
| Worker crash mid-job (SIGKILL) | Unacked job re-leased after the 30 s lease; lease token fences the stale worker | `TestWorkerCrashBeforeReservationCommit`, `TestWorkerCrashAfterReservationCommitBeforeAck`, `TestRefundRecoversFromWorkerInterruption`, `TestWakeFailureRetryDeadAndLeaseExpiry` | chaos t+100 s and t+140 s `kill -s KILL worker` |
| Duplicate job execution | Generation and offer fences; at most one business effect | `TestConcurrentDispatchJobsSameOrder`, `TestRefundDuplicateJobsAreIdempotent`, `TestConcurrentWakeSchedulesNeverShareAJob` | SQL I13 after every scenario |
| Missing job | Reconciler re-creates dispatch, expiry, wake and refund work | `TestReconcilerRestoresMissingAndDeadDispatchJobs`, `TestReconcilerRestoresMissingWakeAndRefundWork` | — |
| Overdue job (expiry past deadline) | Reconciler repairs it; an accept after the deadline is EXPIRED | `TestReconcilerRepairsMissingAndOverdueExpiry`, `TestAcceptAcquiringLocksAfterDeadlineIsExpired` | — |
| Redis outage | Location UNKNOWN, never offline; pings 503; nothing revoked; recovers on reconnect | `TestLocationRedisDown`, `TestTrackRedisOutage`, `TestEvalSeedFailureRedisDownLeavesNoActors`, `TestOfflineRevokeNeverWithoutKnownStaleEvidence` | chaos t+70–85 s `stop`/`start redis` |
| Redis flush | Presence rebuilt by pings; session epoch re-hydrated from PostgreSQL; an old JWT cannot seed | `TestRedisFlushAndRecovery`, `TestNoCacheBootstrapFromJWT`, `TestSessionSequenceStateNotResurrected` | chaos t+50 s `FLUSHALL` |
| Outbox relay restart | At-least-once; leases expire and are re-taken | `TestOutboxRelayAtLeastOnceCrashAndRetry`, `TestOutboxConcurrentRelaysNeverDoubleLease` | worker restarts (the relay runs in the worker) |
| Crash after publish, before ack | Event re-published; subscribers deduplicate by version | `TestOutboxRelayAtLeastOnceCrashAndRetry` (crash-after-publish case), `TestTrackReplayAndDuplicatePublication` | — |
| SSE reconnect and replay | `Last-Event-ID` replays only visible versions, then the snapshot; no duplicates on one connection | `TestTrackReplayAndDuplicatePublication`, `TestTrackLifecycleSnapshotLiveStatusTerminal` | chaos t+120 s `restart api` (streams end with `SERVER_SHUTDOWN`) |
| SSE authorization revoked mid-stream | `stream_end AUTHORIZATION_REVOKED` within the reconcile interval | `TestTrackStreamEndsOnAuthorizationRevocation` (batch 7) | — |
| Payment provider failure | Refund retried; one refund per receipt | `TestRefundRetriesAfterProviderFailure` | — |
| Multiple payment events and refunds | One applied receipt; extras refunded once each | `TestDistinctPaymentsAndRefunds`, `TestConcurrentDistinctPaymentEvents`, `TestConcurrentCancelsRefundOnce`, `TestDeterministicPaymentRaceOrderings` | — |
| ETA provider (OSRM) failure | Heuristic fallback, labelled `eta_method=heuristic` | `TestRoutePlanETAWithRealOSRM/unreachable_falls_back`; `TestOSRMRealRoadNetworkMonaco` (timeout, swapped-coordinate and out-of-coverage cases) | Real OSRM v6.0.0 Monaco graph: before aae8bf0, out-of-extract points snapped to a Monaco road and returned an invented duration (even 0 s). Now each point carries a 1000 m snap radius and gets `NoSegment`, which falls back to the heuristic (`artifacts/P3/batch-07/osrm/`) |
| Support provider failure | `deterministic_fallback` with a reason | `TestProviderFailuresFallBack`, `TestSupportProviderModeAndFallback` | — |
| API restart during traffic | Clients retry: idempotent create, deduplicated webhook, same-state status no-op | `TestCreateIdempotency`, `TestConcurrentDuplicateWebhooks`, `TestStatusTransitionsAndPaidGate` | chaos t+120 s |

## Process-level run: chaos-b-run1 (image 2732c48fd6be @ 00982ba)

All faults above were injected in one Scenario B-shaped run (300 orders, 100
riders). Every SQL invariant passed. 300/300 orders were assigned and picked
up, and 268 delivered. No job was left dead or unfinished, and no outbox row
was unpublished. No rider was revoked by the Redis flush or outage (location
UNKNOWN is never treated as offline).

The 32 undelivered orders are a simulator limitation, not a backend failure.
Their `DELIVERED` calls fell inside the API restart, and the simulator does
not retry status transitions; the orders remain legally `PICKED_UP`.

All 379 client-side failures fall inside the injected fault windows.

Details: `artifacts/P3/batch-07/recovery/README.md`.
