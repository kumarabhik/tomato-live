# Invariant map: I01–I18 → evidence (P3-01/02)

This page names, for each design invariant (design_doc_v1.1 §13), the checks
that verify it and the kind of check each one is. Only invariants that are
facts about persisted rows are checked in SQL. Freshness, session epochs,
stream visibility and support grounding depend on Redis, the clock or
behaviour, so API or behavioural tests cover them. They are not forced into
SQL.

**Sources:**
- **SQL-p0 / SQL-p1:** `tests/sql/p0_invariants.sql` and `tests/sql/p1_invariants.sql`. Each check reports a violations count, which must be 0.
- **checker:** `cmd/invariantcheck` (Codex, `internal/invariantcheck`). It is an independent re-implementation of the row checks and reports `PENDING` for I12, I14 and I16.
- **IT:** `tests/integration` against real PostgreSQL 17 and Redis 7.
- **unit:** package tests.
- **scenario:** `scripts/p3/run_scenario.sh`. It runs SQL-p0, SQL-p1 and the checker after every simulator run.

The SQL checks are proven able to fail. `TestP1InvariantSQLDetectsInjectedViolations`, `TestP1AssignmentInvariantSQLDetectsInjectedViolations` and `TestP1WakeInvariantSQLDetectsInjectedViolations` inject violations and require a non-zero count.

| ID | Invariant (short) | SQL (row facts) | Behavioural / API verification |
|---|---|---|---|
| I01 | One order per customer and idempotency key | SQL-p0 "I01 …" (4 checks); checker I01 ×2 | IT `TestCreateIdempotency`, `TestConcurrentSameKeyCreates`, `TestConcurrentSameKeyDifferentPayloads`, `TestConcurrentEquivalentPayloads` |
| I02 | Legal transitions; ACCEPTED requires an applied receipt | SQL-p0 "I02 …" ×2; checker I02 ×3 | IT `TestStatusTransitionsAndPaidGate`, `TestCancellationRules`, `TestConcurrentAcceptVersusPayment`; unit `internal/domain/order` |
| I03 | At most one live claim and one pending offer per order | SQL-p1 "I03 …" ×2; checker I03 ×2 | IT `TestConcurrentDispatchJobsSameOrder`, `TestConcurrentAcceptsSameOffer` |
| I04 | At most one live claim per slot, total within capacity | SQL-p1 "I04 …" ×4; checker I04 ×3 | IT `TestOrdersCompeteForRiderCapacity`, `TestConcurrentReservationsLastFreeSlot`, `TestPickupKeepsCapacityUntilDelivery`; scenario C (`riders_over_capacity_now` = 0, `live_claims_now` ≤ `rider_capacity_total`) |
| I05 | PENDING offer ⇔ exact RESERVED claim | SQL-p1 "I05 …" ×2; checker I05 ×2 | IT `TestWorkerCrashAfterReservationCommitBeforeAck`, `TestCancelReleasesPendingOffer` |
| I06 | ASSIGNED ⇔ ACCEPTED offer, order READY/PICKED_UP | SQL-p1 "I06 …" ×3; checker I06 ×3 | IT `TestAcceptAssignsReservedSlotAndBuildsStops`, `TestCancelVersusAccept`, `TestCancelVersusPickup` |
| I07 | New accept strictly before the deadline (DB clock); no reactivation | SQL-p1 "I07 offers accepted at or after their deadline"; checker I07 | IT `TestAcceptVersusExpiryAtDeadline`, `TestAcceptAcquiringLocksAfterDeadlineIsExpired`, `TestConcurrentOldAndNewOfferAccepts`, `TestAcceptAfterDeadlineExpiresAndRedispatches` |
| I08 | Terminal orders hold no live claim or stops; release exactly once | SQL-p1 "I08 …" ×6; checker I08 ×5 | IT `TestPickupDeliveryReleaseAndStopPlan`, `TestConcurrentDuplicateDelivery`, `TestCancelReleasesPendingOffer` |
| I09 | One applied receipt per order; unique events; one refund per receipt | SQL-p0 "I09 …" (13 checks); checker I09 ×11 | IT `TestDistinctPaymentsAndRefunds`, `TestConcurrentDuplicateWebhooks`, `TestConcurrentDistinctPaymentEvents`, `TestConcurrentCancelsRefundOnce`, `TestRefundDuplicateJobsAreIdempotent`, `TestRefundRetriesAfterProviderFailure` |
| I10 | Durable job and wake written atomically with the mutation | SQL-p0/p1 "I10 …" ×6; checker I10 ×2 | IT `TestReadyAtomicWithDispatchJob`, `TestReconcilerRestoresMissingAndDeadDispatchJobs`, `TestReconcilerRestoresMissingWakeAndRefundWork`, `TestOutboxRelayAtLeastOnceCrashAndRetry` |
| I11 | event_seq and public version monotone; SSE never regresses or crosses customers or assignments | SQL-p0 "I11 …" ×6; checker I11 ×3 (rows only) | **Behavioural (stream):** IT `TestTrackReplayAndDuplicatePublication`, `TestTrackAuthorizationAndMultipleSubscribers`, `TestTrackNeverLeaksRevokedOrSupersededRider`, `TestTrackStreamEndsOnAuthorizationRevocation` (batch 7) |
| I12 | New dispatch only from a known fresh location; UNKNOWN never proves offline | **Not SQL** (Redis + clock) | IT `TestReadyDispatchesNearestFreshRider`, `TestLocationRedisDown`, `TestRedisFlushAndRecovery`, `TestOfflineRevokeNeverWithoutKnownStaleEvidence`, `TestSweeperRemovesStaleKeepsEvidence`; unit `internal/domain/presence` |
| I13 | Expired leases, duplicate jobs and stale generations cause no duplicate effects | SQL-p1 "I13 …" ×2; checker I13 ×3 | IT `TestWorkerCrashBeforeReservationCommit`, `TestWorkerCrashAfterReservationCommitBeforeAck`, `TestWakeFailureRetryDeadAndLeaseExpiry`, `TestRefundRecoversFromWorkerInterruption`, `TestConcurrentWakeSchedulesNeverShareAJob` (batch 7) |
| I14 | Support is read-only; facts come from authorized tools | **Not SQL** (no persisted support state) | unit `internal/application/support`: `TestCrossOrderAccessIsNotFound`, `TestPromptInjectionCannotChangeFactsOrOrder`, `TestFalsePremises`, `TestActionRequestsAreRefusedReadOnly`, `TestProviderFailuresFallBack`, `TestConcurrentStatusChangeIsRevalidated`; IT `TestSupportAskGroundedDeterministic`, `TestSupportWhyLateUsesRecordedDispatchEvidence` |
| I15 | No handover before pickup; auto-revoke only READY with the exact claim, never after pickup | SQL-p1 "I15 …" ×2; checker I15 ×2 | IT `TestOfflineRevokeBeforePickup`, `TestPickupVersusRevoke`, `TestOfflineRevokeNeverWithoutKnownStaleEvidence` |
| I16 | Pings accept only the current epoch and a monotone sequence; Redis loss cannot authorize an old epoch | **Not SQL** (Redis + session advisory) | IT `TestStrictSessionOutOfOrderSequence`, `TestOldSessionRejectedAfterRotation`, `TestNoCacheBootstrapFromJWT`, `TestRotateHydrateInterleaving`, `TestSessionSequenceStateNotResurrected`, `TestColdHydrateUnderLockContentionFailsClosed` |
| I17 | Assigned orders have the right stops, pickup before dropoff, versioned plan | SQL-p1 "I17 …" ×6; checker I17 ×4 | IT `TestRoutePlanETAWithTwoOrdersAndCancellation`, `TestPickupDeliveryReleaseAndStopPlan` |
| I18 | Corrected webhook applies only if its ID was never processed; invalid signature or amount has no effect | SQL-p0 "I18 processed payment events whose amount <> order total"; checker I18 | IT `TestWebhookSignatureAndFreshness`, `TestWebhookDedupConflictAndAmountCorrection` |

## Scenario accounting (P3-01/02)

Every scenario run records two independent views:

1. **Simulator view** (`simulator.json`). Requested, created, paid, ready, offered, assigned, picked-up and delivered orders, plus cancelled and waiting ones. It also holds failed operations with a per-reason, per-endpoint breakdown, requests cancelled at shutdown (reported separately; not backend failures), offers declined or ignored by the simulator, accept conflicts, and the recorded run config.
2. **Database view** (`db-accounting.txt`, from `scripts/p3/accounting.sql`). Orders, idempotency rows, paid orders, payment events and receipts, orders that were ever READY or ever offered, offers by state, confirmed assignments, pickups, deliveries and cancellations. It also records orders still queued (READY and unassigned), live claims against total capacity, riders over capacity, unfinished and dead jobs, the unpublished outbox, and DB-time READY→offer and READY→assignment percentiles.

The two views are compared in the scenario report. The simulator cannot see server-side expiries of offers it ignored, so DB offer counts are authoritative.
