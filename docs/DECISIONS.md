# Tomato Live — Architecture Decision Record

**Baseline:** design_doc_v1.1.md, FROZEN.  
**Date:** 22 December 2026.  
**Purpose:** Capture accepted decisions, review changes, tradeoffs; future deviations only supported by reproducible implementation/evaluator evidence. This is not a benchmark report. The source v1 document and subsequent discussion were available; the other reviewer's separately reported v1.1 files were not available for direct inspection. Reconstructed accepted decisions from the review transcript, not claimed independent test reproduction.

## Frozen ADRs

| ID | Decision | Reason and tradeoff | Verification / revisit trigger |
|---|---|---|---|
| D01 | Go modular monolith with API/worker/relay subcommands | One transaction domain, simpler deployment; independent resource pools without microservices | Actual sustained scaling need |
| D02 | PostgreSQL durable queue and outbox | Atomic READY/job and commit-derived events; avoids broker dual-write | Measured queue/poll/retention bottleneck |
| D03 | Physical capacity slots, unique live order/slot and pending offer | DB safety under races, reservations count capacity; more rows than counters but inspectable | Real invariant failure (never weaken) |
| D04 | One pending offer/order, 30s DB deadline | Simple exclusive reservation; ignored offers cost waiting but no speculative slot hoarding | Measured acceptance/timeout issue; baseline contract fixed |
| D05 | Universal order->rider->slot->offer lock discipline; queue leases separate | Prevent lock inversion, DB constraints guard final effects | Reproducible deadlock; add test before change |
| D06 | event_seq vs public_version | Fix repeated offer event duplicate keys; audit independent of public status | Three-offer expiry regression and SSE replay test |
| D07 | Redis GEO nearest known fresh; bulk SQL free-slot filter and lock revalidation | Efficient pings and proximity; no H3 ring correctness claim, no cross-store atomic freshness | Measured candidate miss or load issue |
| D08 | Eval actor cohort, restaurants exactly near, no eval geofence | Avoid ghost riders across test batches; same-cohort priority, zero-rider fallback only genuinely pinging fresh | Actual evaluator fixture behavior |
| D09 | Targeted durable wake event per release, no shared counter | Shared counter hot row and check/reschedule race; oldest eligible within radius, one job SKIP LOCKED, any unfinished job retain, poll fallback | Mid-search/queued-running race and 20 deliveries |
| D10 | Short retry for no candidates and prior expired/declined rider reuse | Prevent one-rider indefinite cooldown; no global optimizer delay | One nearby rider timeout/reoffer |
| D11 | Durable session epoch + monotone cache, SQL hydrate on miss; legacy arrival order | Prevent reset and Redis flush granting old JWT; tradeoff cold reads and explicit activation coordination | Restart, stale token, flush/rotate tests |
| D12 | ONLINE/OFFLINE/UNKNOWN, noeviction, retain presence evidence > grace | Redis loss not proof every rider offline; memory/cleanup design | Redis flush and sweeper race |
| D13 | Known offline 60s; auto revoke only READY after 600s grace and exact claim | Recover stuck pre-pickup orders; prevents premature evaluator reassignment. No handover until server pickup, never after pickup; revoked same rider excluded from auto reoffer | Pickup/revoke race, stale JWT/legacy action |
| D14 | Active/delivered accepted replay 200; cancelled/revoked -> 409 ASSIGNMENT_ENDED | Historical idempotent effect does not imply still authorized collection | Accept/cancel/accept regression |
| D15 | Exact decimal mock amount, controlled aliases; eval supplied total trusted | Taxes/fees unknown; no rupee/paise guessing, no floating money; strict production computed total | Actual evaluator schema/amount fixture |
| D16 | Raw HMAC + timestamp + idempotent event outcomes | Forgery/stale rejected, fresh duplicate 200/no effects, processed ID hash conflict 409 | Webhook signature/raw/replay test |
| D17 | Payment events, separate receipts and refund per receipt; one applied/order | Extra receipts refunded individually, no double applied payment. Mock event ID = charge assumption due brief omits real charge ID | Three-payment net and cancellation tests |
| D18 | Invalid amount separate rejection audit; not processed-ID consumption | Corrected valid signed event can succeed if prior invalid had no effects | Wrong amount then corrected same ID |
| D19 | Stable promise/prep baseline and stop list even batching off | ETA includes earlier stops, false delay premise handled; route mutations serialized, actual order progress rebuilds plan | Second-order ETA and out-of-order completion |
| D20 | SSE public_version replay, Redis notifications best effort, claim recheck | Durable canonical snapshot and privacy despite lossy bus; bounded DB read cost | Stream latency/load and old-claim regression |
| D21 | Read-only support typed evidence with optional constrained LLM, deterministic fallback | No hallucinated status, no prompt-driven unauthorized changes; provider optional | Tool trace/false premise tests |
| D22 | Timeout policies 15m unpaid/10m paid unaccepted normal, disabled eval by default | Avoid indefinite abandoned order in real policy while preserving unspecified test flow | Evaluator guidance/customer confirmation |
| D23 | P0 public deployment, P1 race tests alongside dispatch | Live URL mandatory; avoid late integration surprise | Actual deploy smoke and CI |
| D24 | Rate limit actor-scoped first bonus; H3 resolution8 surge second | Strong useful extras with low risk; shared IP tests; no dynamic pricing | Feature-flag A/B and baseline no regression |
| D25 | Route-aware batch Go third bonus; baseline plan FIFO | Small precedence permutation search; revalidate route version; no new language service | Actual route/detour evidence |
| D26 | Optional backlog-only Hungarian in Go, age penalty for unmatched | Matching normal low-rate orders not worth extra delay; independent additive costs only; route interaction caveat | Measured wait/distance/fairness benefit |
| D27 | Defer Rust/C++/C#/ONNX and real ML training | No dataset, unnecessary failure surface; ML future with prediction-time features and honest metrics | Genuine measured need + labeled data |
| D28 | Evidence-driven freeze | Paper reviews converged; real Go tests next, not synthetic claims | Implementation repro/evaluator clarification only |

## Review evidence disposition

- Review 1 reported small PostgreSQL slot-race tests (100 orders capacity2 -> 2 reservations; 50 jobs same order ->1), event collision, wake deadlock and synthetic ghost/H3 examples. Treated as rationale, not independently verified Go evidence.
- Review 2 refined custody, session, wake and receipt logic. Discussed synthetic matching benefit mainly backlog, no Rust/C++ necessity; Poisson windows vs order share distinguished.
- Final review reported reproduced wake interleavings, payment sketch net and diagrams, and closed UNKNOWN presence, offline grace and corrected invalid ID. Those scripts/results were not materialized here; repeat against Go integration and database.
- No benchmark numbers, public repo/deployment or model quality claimed prior to implementation. All SLOs prospective.

## Change template (append only)

```text
ADR / date / author:
Status: PROPOSED | ACCEPTED | REJECTED | SUPERSEDED
Affected design section and invariant IDs:
Trigger: exact failing test/evaluator clarification/measurement (link artifact)
Current expected vs observed:
Options, trade-offs:
Decision (smallest necessary change):
Compatibility/security effect:
Migration / rollback plan:
Regression test and actual result:
Affected docs/roadmap tickets:
```

Do not use ADR to retroactively justify an untested shortcut. Verify actual failure and fix; preserve external contract/hard invariants. If no evidence, keep baseline.

## Accepted changes

### D29: P1 location freshness split and dispatch refinements (Batch 3)

```text
ADR / date / author: D29 / 2026-12-22 / Batch 3 coding agent (reviewed by repo owner at batch approval)
Status: ACCEPTED (pending owner approval of Batch 3)
Affected design section and invariant IDs: §6 presence/location (D11, D12), §7 dispatch (D08), §5 jobs; I12 (stale/unknown never revoked), I10 (durable work)
Trigger: Batch 3 instruction to apply Traccar-style location quality rules, plus regression tests written for P1-01..P1-10 (artifacts/P1/batch-03/)
```

Each item below is the smallest change that keeps the external contract and the hard invariants. Each item names its regression test; all of them pass in `artifacts/P1/batch-03/race_full.log`.

1. **Heartbeat freshness and position freshness are separate.** `loc:<rider>` stores `hb_ms` (any authenticated ping) and `good_ms` (last fix with `accuracy` ≤ 100 m or no accuracy given).
   - *Before:* one `last_seen` timestamp, so a poor or repeated fix and a good fix were indistinguishable.
   - *Now:* online/offline uses only the heartbeat (60 s). Offering new work additionally requires a good fix under 55 s old. Missing data is `UNKNOWN`, never `OFFLINE`, including in the dispatch evidence counts (`skipped.UNKNOWN` vs `skipped.OFFLINE`). The 55 s position cutoff is 5 s below the 60 s offline cutoff (OSS_REUSE_PLAN suggested 60 s). The 5 s margin keeps the fix used for ranking from going stale during the search and reservation, so a rider is never offered work from a position older than the offline window.
   - *Why:* a stationary rider with a valid GPS stays online, while a rider whose GPS has degraded is not sent new orders from a wrong position. `KnownOfflineFor` (used by P1-15 later) is still driven only by a known heartbeat.
   - *Option rejected:* treating poor accuracy as offline. It would make revocation depend on GPS quality.
   - *Tests:* `TestDispatchableSeparatesHeartbeatFromGoodPosition`, `TestKnownOfflineNeverFromMissingData`, `TestStationaryPingsKeepOnlineWithoutSQLWrites`, `TestPoorAccuracyIsHeartbeatOnly`, `TestNearestUnavailableNextEligibleChosen/stale_gps`.
2. **Session and sequence checks are atomic with the GEO write.** One Lua script checks the session epoch and `seq` before any write. It then writes the heartbeat and, for a good fix only, GEOADD.
   - A rejected sample writes nothing. There are no PostgreSQL writes per ping.
   - *Tests:* `TestStrictSessionOutOfOrderSequence`, `TestOldSessionRejectedAfterRotation`, `TestRotateHydrateInterleaving`.
3. **Legacy tokens after strict mode.** Once a rider's durable `session_epoch` is > 0, a token without the `sep` claim gets `401 SESSION_REQUIRED`.
   - *Why:* the alternative, accepting it in arrival order, would let an old device overwrite the strict session.
   - Riders that never rotate (the evaluator flow) stay on the legacy path, which uses arrival order.
   - The cache is hydrated only from PostgreSQL under the per-rider advisory lock, never from a JWT.
   - *Tests:* `TestNoCacheBootstrapFromJWT`, `TestRedisFlushAndRecovery`.
4. **`OFFER_TTL_SECONDS` and `RIDER_OFFLINE_SECONDS` are contract-fixed.** Startup rejects any value other than 30 and 60, so a short test TTL cannot be deployed by accident. Tests use an in-process override.
   - *Test:* `TestValidationErrors`.
5. **Backlog deferral does not consume job attempts.** When no rider is eligible, the dispatch job is re-queued after 0.5–2 s of jitter (`jobs.DeferError` → `Queue.Defer`), with the same generation.
   - Using `attempts` would eventually mark a valid backlog order DEAD.
   - Real errors still back off exponentially and go DEAD after max attempts.
   - *Test:* `TestNoCandidateRetriesSameGeneration`.
6. **Cancelling an order releases its live claim in the same transaction.** This is the minimal piece of P1-13 that was needed. The pending offer becomes `CANCELLED`, the exact claim is released, and a wake event is written.
   - Without it, a cancelled order would hold a slot until the offer expired.
   - *Test:* `TestCancelReleasesPendingOffer`.
7. **The zero-rider cohort fallback uses a separate global GEO key.** `geo:{global}:riders` holds only real (non-seed) good fixes. The fallback can therefore reach only genuinely pinging riders, and cohort scopes stay isolated.
   - *Tests:* `TestCohortIsolationGhostRiders`, `TestZeroRiderCohortFallbackGenuinePingOnly`.

```text
Compatibility/security effect: legacy {lat,lng} payload unchanged; new optional fields (seq/sequence, accuracy, speed_mps, heading) and POST /api/riders/{id}/session are additive.
Migration / rollback plan: migration 0004 is additive; Redis keys gain fields only (old readers ignore them).
Affected docs/roadmap tickets: P1-04..P1-09, README, EVAL_COMPATIBILITY §6, ROUTE_MAP.
```


### D30: P1 accept, decline, release, stops and offline revoke (Batch 4)

```text
ADR / date / author: D30 / 2026-12-22 / Batch 4 coding agent (reviewed by repo owner at batch approval)
Status: ACCEPTED (pending owner approval of Batch 4)
Affected design section and invariant IDs: §7 accept/decline/release, §8 route plan; I05, I06, I07, I08, I12, I15, I17
Trigger: P1-11..P1-15 implementation and its regression tests (artifacts/P1/batch-04/)
```

1. **Accept response is the order view.** The brief fixes the route, not the body. We return the same order JSON as GET (with `id`, `status`, `total`) plus `assignment`. The request body is ignored. *Alternative:* a separate assignment object, rejected because a caller that reads the order fields would break. *Tests:* `TestAcceptAssignsReservedSlotAndBuildsStops`, `TestOpenAPIMatchesRouteTable`.
2. **A late accept commits the expiry before answering 409.** At first a sentinel error returned from the transaction rolled back the expiry (found by `TestAcceptAfterDeadlineExpiresAndRedispatches`). The guarded UPDATE now reads `clock_timestamp()` once after all locks; when it is at or after `expires_at`, the transaction expires the offer, releases the claim, advances the generation, commits, and only then returns `OFFER_EXPIRED`. *Tests:* `TestAcceptVersusExpiryAtDeadline`, `TestAcceptAcquiringLocksAfterDeadlineIsExpired`.
3. **Decline route (our addition).** `POST /api/riders/{id}/offers/{offerId}/decline`. It releases the exact claim `DECLINED` (or `EXPIRED` at/after the deadline), writes the wake event and a new-generation dispatch job in the same transaction. As with expiry, the redispatch tries other eligible riders first; the declining rider can be offered the order again only after the reuse delay (only a revoked rider is permanently excluded). *Test:* `TestDeclineReleasesAndRedispatches`.
4. **Migration 0005 adds `route_stops.end_reason`.** Values `COMPLETED`/`CANCELLED`/`REVOKED`, with a CHECK that a stop is inactive exactly when it has a reason. Existing inactive rows are backfilled `COMPLETED` (the only way a stop could end before 0005). It is additive and needs no downtime. *Tests:* `TestMigrateUpgradeFromBatch3Schema`, I17 checks in `tests/sql/p1_invariants.sql`.
5. **Baseline plan.** Accept appends PICKUP then DROPOFF at the end of the rider's active plan. Pickup completes the PICKUP stop; delivery completes the rest; cancel and revoke end the stops with their reason. Every change renumbers active positions 0..n-1 and bumps the rider's route version under the rider lock. *Test:* `TestPickupDeliveryReleaseAndStopPlan`.
6. **Offline revoke is a worker poll, not a durable per-assignment job.** Every 15 s the worker lists ASSIGNED claims older than the grace, reads Redis outside any transaction, re-reads each rider just before revoking, and revokes only on a known heartbeat older than 600 s. The revoke transaction locks order → rider → slot → offer → claim and requires READY plus the exact ASSIGNED claim. *Why:* the condition depends on Redis evidence that changes over time, so a fixed due time would still need a re-check. A poll is the simpler correct form, and the work is still idempotent and fenced. *Tests:* `TestOfflineRevokeBeforePickup`, `TestOfflineRevokeNeverWithoutKnownStaleEvidence`, `TestPickupVersusRevoke`.
7. **Optional rider fence.** A rider status body may carry `assignment_id` and/or `offer_id`; if either does not match the current assignment the update is `409 ASSIGNMENT_ENDED`. Status-only bodies (the evaluator) skip the fence. *Test:* `TestRiderAssignmentFence`.
8. **Rider visibility.** A rider sees an order only through its current ASSIGNED claim or a DELIVERED one. A revoked or cancelled rider gets 404 (no existence leak) on GET and status updates; their accept replay is `409 ASSIGNMENT_ENDED`.
9. **Physical custody assumption (P1-15).** The restaurant hands the food over only after the backend has accepted `PICKED_UP` from the currently assigned rider. Until then the order is not in anyone's hands and can be revoked and redispatched; from `PICKED_UP` on, nothing revokes it automatically (the revoke transaction requires `READY` under the order lock, so a pickup that commits first always wins). *Test:* `TestPickupVersusRevoke`, I15 SQL checks.

```text
Compatibility/security effect: accept now answers 200 instead of 501; decline route and optional fence fields are additive; no auth change.
Migration / rollback plan: 0005 is additive (nullable column + CHECK + partial index); rollback = ignore the column.
Affected docs/roadmap tickets: P1-11..P1-15, README, ROUTE_MAP, EVAL_COMPATIBILITY §7, OpenAPI 0.3.0-p1.
```

### D31: Batch 5 checkpoint — capacity on pickup, layering, session recovery

```text
ADR / date / author: D31 / 2026-12-22 / Batch 5 coding agent (reviewed by repo owner at batch approval)
Status: ACCEPTED (pending owner approval of Batch 5)
Affected design section and invariant IDs: §2 layering; §6 sessions (D11, D12); §7 capacity; I04, I06, I12, I16
Trigger: owner's Batch 5 checkpoint (capacity wording in the Batch 4 report, architecture audit, Redis-flush sequence weakness recorded in TestRedisFlushAndRecovery)
```

1. **Pickup never released capacity: the problem was the report's wording, not the code.** `riderProgress` (`internal/infrastructure/postgres/orders.go`) ends only the PICKUP stop on `PICKED_UP`. Only `DELIVERED` calls `releaseClaim`. Cancel, expiry, decline and revoke release only before pickup. The SQL check "I06 PICKED_UP orders without exactly one live ASSIGNED claim" already enforced this. The Batch 4 report said "pickup, delivery and cancellation each free the exact slot", which was wrong for pickup. *New regression test:* `TestPickupKeepsCapacityUntilDelivery` (capacity-2 rider, two orders picked up, a third order is not offered even after repeated retries until a delivery frees the exact slot). Mutation B5-M1 makes pickup release the slot, and the test catches it.
2. **Layering: one real violation, fixed.** `application/dispatch` imported `infrastructure/jobs` only to use `DeferError`/`PermanentError`. Those types now live in `application/jobresult`, and `infrastructure/jobs` aliases them, so callers are unchanged. `internal/archtest` now fails the build if domain imports application, infrastructure, transport or an I/O driver; if application imports infrastructure, transport or a driver; or if transport imports infrastructure. Not changed, by design: each atomic use case is one port method (`Store.Accept`, `Store.Revoke`, …). The application decides the boundary through that port's granularity, and the PostgreSQL adapter runs it as one transaction with the locks in the documented order. Moving `BEGIN/COMMIT` into the application would need a unit-of-work abstraction across every store, which is a large refactor with no correctness gain. `worker` depends on `infrastructure/redis` and `infrastructure/jobs`: it is a driving adapter like `transport` and is wired in `cmd/tomato`.
3. **Sequence state cannot be resurrected after Redis loses it.** Before: `seq` lived in `loc:<rider>` and the epoch in `sess:<rider>`. After a flush, the epoch was re-hydrated from PostgreSQL and any `seq` was accepted again in that epoch, so a replayed packet could pass. Now:
   - `seq` lives in `sess:<rider>` with the epoch, so they are lost together. Losing `loc:<rider>` alone reopens nothing.
   - A cold hydrate of a strict epoch (> 0) whose hash was lost sets `recover=1`. Strict pings then get `401 SESSION_RECOVERY_REQUIRED` and record nothing until the rider calls `POST /api/riders/{id}/session`. That call issues epoch + 1 with no sequence history, and every packet of the old epoch is then `SESSION_SUPERSEDED`.
   - An interrupted rotation (only `pending` set) keeps the intact sequence state.
   - Legacy epoch-0 riders recover silently, so the evaluator contract is unchanged.
   - Accepted pings refresh the `sess` TTL, so an active rider never hits forced recovery from TTL expiry.
   - No ping writes PostgreSQL. Only a cold hydrate (read) and a rotation (one UPDATE) touch it.
   *Alternative rejected:* persisting the last `seq` per ping in PostgreSQL, which would add a write per ping. *Tests:* `TestRedisFlushAndRecovery` (assertion strengthened from "accepted again" to "fails closed"), `TestSessionSequenceStateNotResurrected`.
4. **Lock contention.** Warm pings do not touch PostgreSQL, so order, rider and slot row locks never delay them. A cold-cache ping and a rotation take the per-rider advisory lock with a 2 s bound. When the bound is hit they fail closed with a retryable `503 LOCATION_UNAVAILABLE` and record nothing. Dispatch, accept, revoke and expiry transactions use a bounded `lock_timeout`; on timeout the job is retried (queue backoff) and the HTTP call returns a retryable error. Nothing is half-applied. *Test:* `TestColdHydrateUnderLockContentionFailsClosed`.
5. **Accuracy filtering is configurable.** `LOCATION_MAX_ACCURACY_M`: default 100; `off` disables it; validated range (0, 100000]. Pings without `accuracy` are always trusted. *Tests:* `TestLocationAccuracyFilter`, `TestAccuracyFilterConfigurable`.
6. **Unchanged and re-verified:**
   - 60 s offline is still enforced at startup.
   - The 55 s trustworthy-fix rule (D29 §1) stays. It is 5 s below the 60 s offline cutoff, so the fix used to rank a rider cannot age past the offline window during the search and reservation.
   - Redis UNKNOWN never revokes or reassigns (`TestOfflineRevokeNeverWithoutKnownStaleEvidence`).

```text
Compatibility/security effect: new 401 SESSION_RECOVERY_REQUIRED only for session-aware riders after cache loss; legacy pings unchanged; new optional env LOCATION_MAX_ACCURACY_M.
Migration / rollback plan: no SQL migration. Redis: sess hashes written before this change lack 'seq'; the script then falls back to loc's seq for the same epoch, so no replay window opens at deploy. loc 'seq' is still written for that fallback and for observability.
Affected docs/roadmap tickets: P1-05..P1-07 (re-verified), README, ROUTE_MAP, EVAL_COMPATIBILITY §8, OpenAPI.
```

### D32: Batch 5 durable wake consumer, reconnect hint, reconciler (P1-16 … P1-18, P1-03)

```text
ADR / date / author: D32 / 2026-12-22 / Batch 5 coding agent (reviewed by repo owner at batch approval)
Status: ACCEPTED (pending owner approval of Batch 5)
Affected design section and invariant IDs: §8.1 wake, §7.2 jobs, §13 recovery; I03, I04, I10, I12, I13
Trigger: ROADMAP P1-16 … P1-18 and the outstanding P1-03 reconciler; two time-dependent harness failures found while running the full suite
```

1. **Wake consumer (`internal/application/wake`, `internal/infrastructure/postgres/wake.go`).** The design follows §8.1 with no deviation.
   - Due wake events are leased with `SKIP LOCKED`. Expired `RUNNING` leases are taken over; the old lease's writes then fail with `ErrLeaseLost`.
   - Rider state and Redis presence are read **outside** any transaction.
   - The candidates are the unfinished current-generation `DISPATCH_ORDER` jobs that match all of these:
     - the order is READY+PAID with no live claim;
     - the order is in the rider's cohort;
     - the pickup is inside the outermost radius (bbox, then haversine in SQL);
     - the rider was never revoked from the order.
     They are taken oldest `ready_at` first.
   - The queue transaction locks only queue rows. It locks one QUEUED candidate with `FOR UPDATE OF j SKIP LOCKED`, sets `run_at = least(run_at, now)` and marks the event `CONSUMED`, all atomically.
   - If no candidate can be locked, the same transaction counts candidates still `QUEUED`/`RUNNING`. If there are any, the wake is retried with capped backoff (100 ms doubling to 2 s); otherwise it is `NO_ELIGIBLE_WORK`.
   - There is no shared counter. A wake never reserves capacity or names a rider. The dispatch job still picks the nearest eligible rider under locks, so I03/I04 stay enforced in one place.
   - Rider full or ineligible, or known offline or stale fix, gives `OBSOLETE`.
   - Redis `UNKNOWN` is retried and never treated as offline. Past the cap it becomes `OBSOLETE`, and polling still covers that rider.
   - Errors retry, and become `DEAD` after 25 attempts. The reconciler reports DEAD wakes.
   - *Liveness:* the existing ≤ 2 s jittered no-candidate retry of dispatch jobs remains the backstop, so a lost or obsolete wake cannot strand an order.
   - *Observed:* `TestConcurrentDeliveriesRefillFromWaitingBacklog` (20 simultaneous deliveries, 100 waiting orders). The wake fast path alone refilled 17–20 of 20 slots across the gate's 6 recorded runs (race full 19; race concurrency ×5: 18, 18, 18, 18, 17); earlier host runs gave 19–20. The missing ones were wakes whose job had been taken for another rider's slot first, ending `OBSOLETE:RIDER_FULL`. Every wake reached a final state, and polling filled all 20.
2. **Reconnect hint.** The ingest Lua already reads the previous heartbeat. When it was missing or ≥ 60 s old (UNKNOWN or known offline → fresh), the location service inserts one `RECONNECT` wake, and only if the rider has a free slot. The unique partial index `uq_wake_reconnect_unfinished` coalesces repeats (`ON CONFLICT DO NOTHING`). This is the only PostgreSQL write on the ping path, and it happens only on that transition, never per ping. A failure is logged and never fails the ping; polling covers it.
3. **Reconciler (`internal/application/recovery`, worker every 10 s).**
   - Overdue `PENDING` offers (deadline + 5 s grace, DB clock) are expired through the real `dispatch.Service.Expire`, so release, wake, generation and redispatch happen exactly as in the job path.
   - Guarded `INSERT … SELECT` repairs, each with a deterministic dedup key so concurrent reconcilers create one row:
     - a missing `EXPIRE_OFFER` job, due at `expires_at`;
     - a missing current-generation `DISPATCH_ORDER` job, capped at 3 reconciler jobs per order generation so a poison order cannot loop;
     - a missing release wake (last 24 h);
     - a missing refund job.
   - Health counts are logged: overdue/dead/expired-lease jobs and wakes, and READY orders without work.
   - DEAD jobs past the cap stay visible as `READY without work`; they are never silently retried forever.
4. **Migration 0006 (additive).** It adds:
   - `wake_events.outcome_reason`, `scheduled_job_id` (FK) and `last_error`;
   - CHECK `wake_consumed_has_job`;
   - the reconnect coalescing index;
   - two reconciler lookup indexes.
   Rows written before it keep NULLs. Every pre-0006 wake is still `QUEUED` and is consumed normally (`TestMigrateUpgradeFromBatch4Schema`). An extra pending-offer expiry index was tried and dropped, because the planner then stopped using the index that `TestOffersPollUsesPendingIndex` requires. The test was kept unchanged.
5. **New invariant checks W01–W05** in `tests/sql/p1_invariants.sql`:
   - W01: a release wake matches its claim's rider, reason and RELEASED state;
   - W02: RECONNECT ⇔ no claim;
   - W03: CONSUMED ⇒ a DISPATCH_ORDER job;
   - W04: one unfinished RECONNECT per rider (cross-check);
   - W05: every final wake has a reason.
   Negative control: `TestP1WakeInvariantSQLDetectsInjectedViolations`.
6. **Harness fixes (tests only, no assertion weakened).** `drainJobs` loops until a round leases nothing. On a loaded Windows host, a round can outlast short backoffs or a 400 ms test TTL, so jobs that become due *during* the drain keep it running. The repros:
   - `TestOrdersCompeteForRiderCapacity` failed 1 of 5 on the untouched 742d11c tree ("jobs did not drain in 50 rounds").
   - `TestAcceptVersusExpiryAtDeadline` failed once in a full-suite run: the new offer's own expiry job ran inside `offerFor`, and the order cycled through 8 generations.
   - `TestConcurrentDeliveriesRefillFromWaitingBacklog` hit the same bound while 100 jobs re-deferred.
   The new `drainDueOnce` attempts exactly the jobs due when it starts, bounded at 1000 rounds. It is now used by `offerFor` and those backlog drains. Separately, `TestWebhookSignatureAndFreshness` signed its `+31 s` future and `−299 s` edge cases with a `now` captured before several requests; on a slow host the skew could shrink to `+30 s`. They now read the clock at the call. The exact 30 s/300 s boundaries stay pinned with an injected clock in `internal/application/payments/payments_test.go`.

```text
Compatibility/security effect: none on the public contract (no route, field or status change). One new worker loop pair (wake 200 ms poll, reconciler 10 s).
Migration / rollback plan: 0006 is additive; rollback = stop the waker/reconciler loops (wakes then accumulate harmlessly as QUEUED; polling keeps dispatch live). No data migration.
Alternatives rejected: wake reserving a rider directly (would duplicate I03/I04 logic outside the dispatch transaction); a shared per-scope wake counter (forbidden by AGENTS §3.2); per-ping PostgreSQL presence writes for reconnect (forbidden; transition-only hint instead).
Affected docs/roadmap tickets: P1-03, P1-16 … P1-19, SYSTEM wake row, README.
Known gap found during the gate (pre-existing, P1-06, not changed here): the presence sweep re-processes members retained for 24 h on every pass, and its Lua returns 1 even when the GEO member is already gone, so `geo_removed` over-counts (968 every 5 s on the compose stack) and a scope with > 1000 retained stale members re-scans the same first 1000. Correctness is unaffected (dispatch and wake revalidate presence through Samples/Dispatchable). Proposed fix in P3 observability: count actual ZREM results and range over the GEO set.
```

### D33: Batch 6 — route-plan ETA, outbox relay, SSE tracking, grounded support (P2-01 … P2-09)

```text
ADR / date / author: D33 / 2026-12-22 / Batch 6 coding agent (reviewed by repo owner at batch approval)
Status: ACCEPTED (pending owner approval of Batch 6)
Affected design section and invariant IDs: §10.1 ETA, §11 tracking, §12 support, §14 failure modes; I11, I14, I17
Trigger: ROADMAP P2-01 … P2-09; two defects found by the new tests (below)
```

1. **Route plan (P2-01).** No schema change was needed. Batch 4's `route_stops` (one PICKUP and one DROPOFF per claim, `position`, `route_version`) is the plan.
   - `TrackingStore.Plan` reads `route_version` and the active stops together in one REPEATABLE READ read-only transaction.
   - Cancellation, revocation and delivery already end their claim's stops and bump `route_version` in the releasing transaction (Batch 4). The new test proves that the second order's ETA drops when the first is cancelled.
   - Pickup keeps the claim, and so the slot (D31).
2. **ETA (P2-02, `internal/domain/eta/live.go`).** The ETA is pure and deterministic, following the §10.1 stage table:
   - PLACED/ACCEPTED: a rough estimate;
   - READY without an assignment: null (`AWAITING_RIDER`);
   - assigned: computed from the rider's last *usable* fix (younger than 60 s) through every remaining plan stop up to this order's dropoff, adding pickup dwell and the dropoff dwell of other customers' stops;
   - terminal: none.
   Unknown, stale or offline location gives null with an explicit reason, never a guess. `promised_at` is never recomputed. Confidence is `medium` only for fixes ≤ 15 s old. The range is [0.8×, 1.5×].
   - *Defect fixed:* `stops_before` counted the order's **own** pickup, so a single order told the customer "1 stop before yours". It now counts only other orders' stops; the own pickup remains service time. Found by `TestTrackLifecycleSnapshotLiveStatusTerminal`. The unit test asserted the old count; it now asserts the corrected exact values (2, and 0 after cancellation).
   - *Prediction snapshots:* new table `eta_predictions` (migration 0007). Writes are best-effort, outside business transactions, and limited to one per order per method per minute. Dispatch never reads them; outcomes stay on `orders`.
   - *Optional road-aware legs:* `ROUTING_PROVIDER=osrm` plus `OSRM_URL` (self-hosted only; any `project-osrm.org` host is rejected).
     - The client adapts Codex's `spikes/osrm`: 300 ms timeout, a bounded 60 s cache keyed at 1e-4°, strict leg-count and null checks.
     - Provider legs are used only for a fresh fix and only when the leg count matches; otherwise the heuristic is used. The OSRM call happens in the read path, never inside a transaction.
     - *Verified against the real upstream C++ engine* `ghcr.io/project-osrm/osrm-backend:v6.0.0` (digest `sha256:729461bc…`), on a **synthetic 21×21 grid** (`deploy/osrm/make_grid.py`; not real roads, no ODbL data). The matrix's `v26.11.0` tag does not exist as an image.
     - Production road data, image choice and hosting stay undecided and unauthorized. The default is `none`.
3. **Outbox relay (P2-03, `internal/application/relay`, worker loop every 100 ms).** Business writes already insert `order_events` and `outbox_events` in one transaction (P0). The relay works as follows:
   - It leases rows with `FOR UPDATE SKIP LOCKED` (default batch 100, 10 s lease) and publishes with bounded concurrency (8).
   - It acks only under its lease token; a failed publish gets capped backoff (200 ms → 5 s).
   - A crash after publish but before ack republishes the same `event_id` after lease expiry, so delivery is at-least-once. Consumers deduplicate by public version and always re-read PostgreSQL.
   - Migration 0007 adds `outbox_published_no_lease`. It first clears stray leases on already-published rows, so the upgrade is safe for any existing data.
   - Redis Pub/Sub carries only `{event_id, event_seq, public_version, type}`, never state.
   - Location changes are signalled by the ingest Lua (`PUBLISH tl:r:<rider>` on a good fix); they are not outbox events.
4. **SSE (P2-04, `GET /api/orders/{id}/track`).** Behaviour:
   - One `PSUBSCRIBE` per API process (`redisx.Hub`), with a one-slot coalescing channel per stream. Every re-subscription signals all streams to reconcile.
   - The stream subscribes **before** the canonical snapshot. Its first frame is `order_status` with `id` set to the public version.
   - `Last-Event-ID` replays the visible events after it (`order_event`, whitelisted fields), never past the snapshot.
   - `rider_location`, `eta_update` and `tracking_stale` carry no id and are sent only on change.
   - There is a `: keepalive` heartbeat every 15 s, a reconcile against PostgreSQL every 5 s (this alone delivers status when Pub/Sub is down), a 1 s live-update coalescing interval and a 10 s per-write deadline (slow consumers are closed).
   - Caps: 2000 streams per process and 20 per actor (429 `TOO_MANY_STREAMS`).
   - The lifetime is min(1 h, the time the token stops authenticating). The stream closes after a terminal status.
   - *Privacy fence (I11/I17).* A position is attached only when all of these hold:
     - the committed order view shows an **active** assignment;
     - the position is read for exactly that rider;
     - the rider's plan, read **after** the position, still holds an active stop of this order for exactly that claim.
     Claims never reactivate, so a revoked or superseded assignment cannot leak a position.
   - *Defect fixed:* the stream originally ended at token `exp` while the verifier accepts `exp` + 30 s leeway. A client reconnecting in that window would get a stream that ended at once, repeatedly. The lifetime now ends at `exp + auth.ClockLeeway`: the same constant the verifier uses.
   - *Graceful shutdown:* `http.Server.Shutdown` does not cancel request contexts, so `RegisterOnShutdown(CloseStreams)` ends streams with `stream_end SERVER_SHUTDOWN`.
5. **Support (P2-06 … P2-08, `POST /api/support/ask`).** Behaviour:
   - The order is resolved and authorized by the server before any tool or model sees the request:
     - an explicit `order_id` goes through `orders.Get`, so a foreign order is 404;
     - with no `order_id`, a customer's sole active order is used, several give `AMBIGUOUS` with redacted choices, none gives `NONE_ACTIVE`;
     - an admin must name the order.
   - The five tools are read-only and **take no arguments**, so neither a question nor a model can select another order.
   - Answers are composed by deterministic templates from executed tool results. False premises (accident, traffic, weather, rider conduct, delivered, refunded, cancelled, rider present or absent) are detected server-side and answered with "cannot confirm" or the contradicting fact.
   - The bundle re-reads the order version after the tools run and recomputes everything once if it moved.
   - Delay classes come from the pure domain `internal/domain/delay`. A reason needs a recorded fact: NO_ELIGIBLE_RIDER requires a recorded `NO_CANDIDATE` deferral, not just READY, and DELIVERY_TRAVEL_DELAY explicitly says the cause is unknown. Traffic, accidents and weather are never inferred.
   - *Optional provider* (`SUPPORT_PROVIDER=anthropic`, official `anthropic-sdk-go/v2` v2.26.0, Apache-2.0, default model `claude-opus-5-5`, low effort):
     - the loop is manual and bounded to 4 turns;
     - tools are `strict` with closed schemas;
     - the model must finish with `respond{intent, claims}` (closed enums);
     - server-side refusal fallbacks are requested with the `server-side-fallback-2026-07-01` beta and `fallbacks: "default"`;
     - timeout, refusal, malformed output, an unsupported tool or an API error each give `mode=deterministic_fallback` with `fallback_reason`;
     - `tool_calls[].caller` records whether the model or the server ran each tool.
   - *No live Anthropic call was made:* the SDK path is tested against local fake Messages endpoints only.
6. **Presence sweep count.** `Sweep` used to count every stale rider in the 24 h presence set as `geo_removed` on every pass. The Lua returned 1 unconditionally. It now iterates the GEO set and counts actual `ZREM`s. The removal condition and dispatch behaviour are unchanged; regression tests cover re-sweep = 0 and batching.
7. **Dependency changes.** Adding `anthropic-sdk-go/v2` raised `golang.org/x/crypto` from 0.31.0 to 0.40.0, and `x/sync` and `x/text` with it (minimal version selection). It also brings transitive OpenTelemetry, `tidwall/*`, `invopop/jsonschema` and `go.yaml.in/yaml/v4` (rc). All are pinned in `go.sum`.
8. **Migration-test maintenance.** The upgrade tests from earlier schemas hard-coded their tail versions. They now compute "every embedded version after N", which keeps the exact-sequence assertion without editing old tests every batch. A new 0006→0007 upgrade test covers outbox rows written before the relay.

### D34: Batch 7 — observability, scenario evidence and evidence-driven fixes (P3-01 … P3-09)

Status: accepted. Every item below is either additive (observability, tooling) or a regression fix backed by a failing test or measured evidence. None changes the frozen design.

1. **Observability (P3-07).**
   - **Design:**
     - a private Prometheus registry served on a separate internal listener (`METRICS_ADDR`, default `:9090`, never the public port);
     - scrape-time SQL collectors run in the worker only (queue depth and oldest due job, outbox, waiting READY orders, live claims, lock waiters, deadlocks);
     - pool collectors run in both processes;
     - a pgx tracer classifies failed statements by SQLSTATE class;
     - a go-redis hook counts commands and results.
   - **Application layer stays free of infrastructure imports.** Dispatch reports outcomes through an `Observe` hook wired in `main`, and archtest forbids `observability` imports from domain and application. `observability` itself is a leaf package.
   - **Ops delay aggregation** reuses the support classifier (recorded evidence only) with a system principal and exports `tomato_orders_delay{reason,assessment}`. No new public endpoint was added.
   - **Tracing:** Codex's spike used `otelhttp`, which records the raw path, query string, client address and user agent. Rather than post-filter, a ~40-line span middleware records only method, route template and status. `otelhttp` is therefore not linked into the binary (it remains only in the isolated spike).
   - **Alternatives rejected:** exposing `/metrics` on the public mux (internet-facing); per-ID labels (unbounded cardinality); an admin delay endpoint (new API surface not required by the brief).
2. **Defect: concurrent wakes could schedule the same job.**
   - **Cause:** `WakeStore.Schedule` preferred a not-yet-due job only through `ORDER BY`. PostgreSQL's EvalPlanQual recheck re-evaluates `WHERE` but not `ORDER BY`, so a row whose locker committed after the statement snapshot was re-selected.
   - **Fix:** the preference is now a `WHERE` predicate, with due jobs as a fallback query.
   - **Regression:** `TestConcurrentWakeSchedulesNeverShareAJob` fails 3/3 on the old code and passes 16/16 with the fix.
   - **Invariant impact:** liveness only (one freed slot might wait for its job's backoff); no I01–I18 violation.
3. **Defect: Postgres pool silently capped at 6 connections.**
   - **Cause:** `Open` applied its intended default of 20 only when `MaxConns < 4`, but `pgxpool.ParseConfig` already sets max(4, NumCPU)=6 on the 6-CPU VM.
   - **Evidence:** found through the new pool metrics (880 empty acquires in a 10-rider smoke).
   - **Fix:** the default of 20 applies unless the URL sets `pool_max_conns`. API 20 + worker 20 stays below Postgres's default `max_connections` of 100.
   - **Regression:** `TestPoolConfigSize`.
4. **Defect: tracking streams outlived authorization revocation.**
   - Per-request auth checks enabled/role/token_version, but an open stream only re-checked order visibility, so a disabled actor or a token-version bump kept receiving events until token expiry (up to 1 h).
   - Streams now call `auth.Service.Revalidate` on every refresh and end with `stream_end AUTHORIZATION_REVOKED`. Detection takes at most the 5 s reconcile interval.
   - **Regression:** `TestTrackStreamEndsOnAuthorizationRevocation`. It fails when the check is disabled (mutation run).
5. **Defect: client disconnects were logged as internal errors.**
   - A request whose client went away (e.g. a 10 s client timeout) surfaced as `context canceled` and was logged at ERROR as `internal error`. Prelim scenario B had 120 such lines for zero server faults.
   - These requests are now logged at INFO and recorded as status 499.
   - Server-side timeouts (`DeadlineExceeded`) and genuine errors are unchanged (`TestWriteErrorClientClosedIsNotInternal`).
6. **Deploy defect: migrate refused on fresh volumes.**
   - The postgres healthcheck used the Unix socket, which the image's first-boot temporary server answers while TCP is still closed.
   - Both compose files now probe `-h 127.0.0.1`. Evidence: 3/3 fresh starts (`artifacts/P3/batch-07/fixes/`).
7. **Simulator (Codex-owned; evidence-driven changes recorded in `CODEX_HANDOFF.md`).**
   - **Defects found reproducing Scenario A:**
     - the decline endpoint was never called;
     - failures had no reason and endpoint keys contained IDs;
     - the run config was not recorded;
     - a rider blocked on a 30 s delivery and then accepted stale offers (409 OFFER_EXPIRED);
     - the end window was fixed;
     - "timeout" decisions were re-rolled on every poll;
     - the HTTP transport was unpooled.
   - All are fixed and covered by `tests/simulator/workload_fixes_test.go`.
   - Requests the harness cancels at shutdown are reported as `requests_canceled_at_shutdown` (by endpoint), not as failed operations.
   - Codex has a concurrent uncommitted change in the same files (a different `RecordFailure` signature). It is not overwritten; resolution is requested in the handoff.
8. **Dependencies.**
   - `prometheus/client_golang` v1.20.5 (Apache-2.0); OpenTelemetry `otel`, `sdk`, `trace`, `metric` and `otlptracehttp` v1.34.0 (Apache-2.0). These are the same versions as Codex's spike.
   - Transitive: `prometheus/client_model`, `common`, `procfs` (Apache-2.0), `beorn7/perks` (MIT), `cespare/xxhash/v2` (MIT), `munnerz/goautoneg` (BSD-3), `klauspost/compress` (Apache-2.0/BSD-3/MIT), `grpc-gateway/v2`, `genproto`, `grpc`, `protobuf` (Apache-2.0 / BSD-3), `cenkalti/backoff/v4` (MIT).
   - Test-only: `kylelemons/godebug` (Apache-2.0).
9. **Defect: graceful worker shutdown rolled back in-flight jobs** (00982ba).
   - `jobs.Worker.run` derived each handler's context from the shutdown
     context. A SIGTERM therefore cancelled the running handler, and the job
     was retried, even though `Run` promised that in-flight jobs drain.
   - The handler context is now `WithoutCancel(ctx)`, still bounded by the
     30 s lease. A hard kill still falls back to lease expiry and an
     idempotent re-run. Compose `stop_grace_period` is 40 s for the worker.
   - **Regression:** `TestWorkerShutdownDrainsInFlightJobs` failed before
     the fix (`fixes/worker-drain-before.txt`); mutation B7-M13.
10. **Defect: OSRM invented routes for points outside the extract** (aae8bf0).
    - Against a real OSRM v6.0.0 Monaco graph, swapped lat/lng and
      out-of-region coordinates snapped to a Monaco road and returned
      plausible durations, even 0 s.
    - Requests now send `radiuses` (default 1000 m per point). OSRM answers
      `NoSegment`, and tracking falls back to the labelled heuristic.
    - **Regression:** a unit assertion on the request plus
      `TestOSRMRealRoadNetworkMonaco` (gated by `TEST_OSRM_REAL_URL`);
      mutation B7-M14.
11. **Defect: data race on shared `apperr` sentinels** (7779e2e; pre-existing since 0b9be8d).
    - `WithCause`/`WithDetails` mutated the receiver, and package-level
      sentinels are shared by concurrent requests. This was a race, and one
      request's cause could be logged against another's error.
    - Both now return a copy. `Error.Is` matches kind, code and message, so
      `errors.Is(err, Sentinel)` keeps working. No code compared sentinels
      with `==`.
    - **Regression:** `TestWithCauseAndDetailsNeverMutateSharedSentinel`;
      mutation B7-M15. Found by concurrency ×5 under `-race`
      (`artifacts/P3/batch-07/gate/05a-…`).
12. **Test-fixture fix: per-round stacks in `TestRotateHydrateInterleaving`.**
    - The new pool default (item 3) made this test keep five 20-connection
      pools open at once. Together with the shared dev stack, that exceeded
      PostgreSQL `max_connections` (`too many clients`, rotation 503).
    - Each round is now a subtest, so its stack closes before the next
      round. No assertion was changed. Peak measured afterwards: 27
      connections.
    - Operational note: API pool + worker pool (20 + 20) must stay below
      `max_connections` across all replicas. Scale `pool_max_conns` down, or
      raise `max_connections`, when adding API replicas.
13. **Load-test safety.** A 5000 offers/s probe hung the shared Docker
    Desktop engine.
    - `run_perf.sh` now checks engine health before each step and stops a
      phase at its first missed rate.
    - k6 `maxVUs` is capped at 1500.
    - k6 summaries omit `setup_data`, because it contains the seeded actors'
      JWTs.

### D35: Batch 8 — optional distributed rate limiting (P4-01)

- **Status:** ACCEPTED (local verification; public demonstration BLOCKED with the deployment).
- **Affected design:** §13.1 rate limiting; §3.3 API/evaluator/security. No invariant I01–I18 changes: the limiter runs before handlers and never touches PostgreSQL.
- **Upstream code reused (imports, unmodified):**
  - `github.com/go-redis/redis_rate/v10` v10.0.1 (BSD-2-Clause). Its GCRA Lua script is the distributed limiter.
  - `golang.org/x/time` v0.10.0 (`rate.Limiter`) is the per-process fallback.
- **Codex code reused:** `spikes/rate/adapter.go` and its tests were moved to `internal/infrastructure/redis/ratelimit.go`. Changes are listed in THIRD_PARTY_NOTICES.md and in the file header.
- **Behavioural refinement, recorded as required by OSS_REUSE_PLAN:** the design says "token bucket". redis_rate implements GCRA, which gives the same steady rate plus burst capacity. Differences: GCRA is computed from a theoretical arrival time rather than a token count, and the denial carries an exact `RetryAfter`. The user's Batch 8 instruction selects redis_rate explicitly. `TestRateLimitGCRAOnRealRedis` pins the observed semantics: burst `b` allowed, the next request denied with `RetryAfter` ≤ one emission interval, and allowed again after it.
- **Decisions:**
  1. **Keying.** Authenticated routes are keyed by actor id, applied inside `requireAuth` after the role and ownership checks, so 401/403 requests consume no actor budget. Only login, the eval hook and the payment webhook are keyed by client IP. That IP is the TCP peer: forwarding headers are not trusted, because clients could rotate them.
  2. **Generous defaults.** `ratelimit.DefaultBudgets`: polls 5/s burst 10, pings 2/s burst 10, webhooks 200/s burst 400 per IP, and so on. `RATE_LIMIT_BUDGETS` overrides them, and a typo is a startup error.
  3. **429 contract.** `RATE_LIMITED` with `Retry-After` in whole seconds, rounded up, minimum 1. `details` carries `category` and `retry_after_seconds`.
  4. **Redis outage.** The bounded fallback runs: an LRU of at most `RATE_LIMIT_FALLBACK_MAX_KEYS` keys (default 10 000), with idle entries swept after 10 min. **It is not a global limit:** with N API instances a key can get up to N× its budget while Redis is down. Decisions are labelled `backend="local"` in metrics. There is never an unlimited bypass.
  5. **Bounded Redis cost.** Each decision has a 50 ms deadline (`RATE_LIMIT_REDIS_TIMEOUT_MS`). A breaker opens after 3 consecutive Redis failures, for 1 s. A request cancelled by its client is not counted as a failure.
  6. **Flag.** `FEATURE_RATE_LIMIT=false` (the default) wires no limiter: `rateLimited` returns the handler itself.
- **Defect found during verification (fixed before commit b9b5f2e):**
  - The first breaker opened on a **single** failure.
  - With a cold connection pool, 100 concurrent decisions on a healthy Redis timed out 53 times. Each new dial through the Windows Docker port proxy costs about 50–90 ms (`dial tcp … i/o timeout`).
  - One timeout therefore sent the whole process to the local limiter for 1 s.
  - The breaker now needs 3 consecutive failures.
  - **Regression:** `TestIsolatedFailuresDoNotOpenBreaker`, `TestBreakerSkipsRedisDuringCooldown`, `TestRateLimitColdBurstStaysBounded`.
- **Disclosed limitation:** in a cold-pool dial storm, requests whose Redis call times out are decided locally. The measured worst case admitted the global burst plus one local burst (50 of 100 for burst 25). That is bounded, but it is not exact.
- **Observed in the flags-on smoke (`artifacts/P4/batch-08/flags-on-smoke*`):**
  - **No limit was reached during the full M1–M7 smoke.** It ran 122/122 with every decision made by the Redis backend.
  - **One rider, 60 concurrent offer polls:** 15 × 200 and 45 × 429 (`Retry-After: 1`), all decided by Redis.
  - **60 concurrent failed logins from one IP:** 0 × 429. This is correct: each failed login costs a bcrypt comparison, so the API returns fewer than 10 per second, under the 10/s budget.
  - **The same login burst sent 33 of 61 (`-run2`), 19 of 61 (`-run3`) and 38 of 61 (final run) decisions to the local fallback; the sequential burst in `-run1` used Redis for all 61.** With the API's 2 CPUs saturated by bcrypt, the 50 ms Redis deadline was missed three times in a row, so the breaker opened.
  - With one API process this changes nothing. With N processes the bound loosens to N× while the CPU stays saturated.
  - `RATE_LIMIT_REDIS_TIMEOUT_MS` is the tuning knob. Every such decision is visible as `backend="local"`.
  - Run 3 is kept as a harness defect (a CR in the token read on Windows gave 400s). It is not a result.
- **Regression tests and results:**
  - Unit: `internal/application/ratelimit`, `internal/infrastructure/redis/ratelimit_test.go`, `internal/transport/http/ratelimit_test.go`.
  - Integration on real Redis and the full HTTP stack, in `tests/integration/ratelimit_test.go`:
    - GCRA semantics;
    - exactly burst=25 admitted out of 200 concurrent decisions across two instances;
    - outage through a TCP cut-proxy, then recovery with Redis state preserved;
    - 100 riders × a full poll burst plus 300 webhooks from one IP: 0 × 429;
    - an abusive rider is limited alone;
    - order, payment, accept and auth behave unchanged.
  - Results are in `artifacts/P4/batch-08/`.

### D36: Batch 8 — optional H3 surge heatmap and surge-aware ordering (P4-02, P4-03)

- **Status:** ACCEPTED as an optional bonus. The evaluator baseline stays `FEATURE_SURGE=false` (EVAL_COMPATIBILITY A24).
- **Affected design:** §13.2. Invariants I01–I18 are unchanged: surge only reorders already-eligible candidates. Every reservation still uses the same transaction, lock order, DB clock and partial unique indexes.
- **Upstream code reused:** `github.com/uber/h3-go/v4` v4.6.0 (Apache-2.0).
  - It is pure Go since v4.6.0, verified: no cgo files in the module, and the CHANGELOG says so. It builds in the `CGO_ENABLED=0` image.
  - Only `LatLngToCellString`, `CellFromString` and `Cell.LatLng` are used. H3 is never used for the nearest-rider search.
- **Codex code reused:** `spikes/h3/aggregation.go` (`AggregateDemandSupply`) and its test were moved to `internal/domain/surge`.
- **Decisions:**
  1. **Demand** is READY + PAID orders **without a live claim**. An order holding a pending offer already occupies a rider slot, so counting it as demand as well would double count.
  2. **Supply** is the free physical slots (`capacity − live RESERVED/ASSIGNED claims`) of enabled riders in READY cohorts that are `presence.Dispatchable`: ONLINE with a trustworthy fix younger than 55 s. This is the dispatch rule itself. OFFLINE, STALE_POSITION and UNKNOWN riders, and occupied or reserved slots, are never supply. Exclusions are counted, never hidden.
  3. **Zones are (location scope, H3 cell).** Two cohorts in the same cell are different zones (cohort isolation).
  4. **Ratio** is `demand / max(free, 1)`, clamped to 10. Zero supply is flagged separately. Smoothing is EWMA with α = 0.5 (`SURGE_EWMA_ALPHA`). Levels 0–3 use thresholds 1.0 / 1.5 / 2.5 with 0.2 hysteresis. Vanished zones decay, and a snapshot keeps at most 2000 zones (truncation is reported).
  5. **Tick.** A worker tick runs every `SURGE_INTERVAL_SECONDS` (default 10). One worker per interval wins it (Redis `SET NX PX`). The snapshot lives in Redis with a TTL of 3 intervals, so there is no PostgreSQL write. A missing or stale snapshot turns the zone term off.
  6. **Admin endpoint.** `GET /api/admin/surge` is admin-only and reports `as_of`, `fresh`, the counts and the zones. With the feature off it answers `enabled=false`.
  7. **Surge score,** in equivalent metres, applied only when `FEATURE_SURGE=true`:
     - load penalty: 400 m per occupied slot;
     - zone penalty: 300 m per unit of the rider's zone ratio above 1, but only when the rider is in a *different* zone from the pickup; capped at 3 units;
     - idle bonus: up to 300 m, reached at 10 min idle.
  8. **Bounds on the score:**
     - Only candidates within `SURGE_WINDOW_M` (default 1500 m) of the nearest may be reordered, so nobody is preferred over a rider more than 1500 m closer.
     - Untried riders always stay ahead of riders already tried for this order.
     - The non-distance terms fade linearly to zero at `SURGE_AGE_GUARD_SECONDS` (default 90 s). An older order is dispatched strictly nearest (starvation guard).
     - Any failure (workload query, snapshot) degrades to nearest and never fails the dispatch.
  9. **Prices.** No price, charge, fee or payment is read or changed (`TestSurgeOnPrefersIdleRiderAndKeepsInvariants` checks that the order total equals the applied receipt).
  10. **Evidence.** With surge on, the offer evidence gains `surge{policy,result,baseline_rank,score_m,adjustment_m,zones,order_age_s}`. With it off the evidence is byte-identical to the baseline (`TestSurgeOffIsStrictNearestWithBaselineEvidence`).
  11. **Migration 0008** adds one index, `ix_claims_rider_reserved`, used only by the surge workload query. It is additive, and `IF NOT EXISTS` makes it re-runnable.
- **Defaults** are initial guesses, not calibrated.
- **A/B outcome** (`artifacts/P4/batch-08/ab/README.md`):
  - **Setup:** same seeds, the heatmap on in both arms, one sample per arm, rate limiting off except in the "both" pair.
  - **Delivery scenarios** (A ×2 seeds, B ×1):
    - 100% completion in both arms; no consistent change in dispatch-wait p50/p95 or throughput.
    - Assignments to riders already carrying an order fall 55–66%; riders used rise from 34–47 to 74–76; Gini of assignments per rider drops 0.16–0.19.
    - Mean assigned pickup distance rises 88–108 m (p95 +200–272 m).
  - **Wait tails:** the p99/max assignment waits moved in different directions per seed (driven by 30 s offer-expiry cycles). **No wait-time improvement is claimed.**
  - **Saturation scenario C:** identical outcome (196 assigned ≤ 200 slots, 104 waiting).
  - **Result:** the policy trades pickup distance for workload spread. It is not an efficiency gain, which is why it stays off by default.
- **Rate limiting under scenario B** (D35):
  - 0 × 429 out of about 20 700 decisions per run, but every budgeted request adds a Redis round trip.
  - API Redis script calls ×10; mean script latency ~6.5 → ~11 ms; location-ping p50 29–36 → 99–127 ms in both runs with the limiter.
- **Smoke test defect found here:** the smoke's "forged token" changed the *last* character of the signature. In unpadded base64url that character carries only 4 significant bits, and Go's non-strict decoder accepts the edited character for about 1 in 16 tokens (measured: 244 of 4096). The "forgery" was then the genuine signature (observability run 1).
  - Not an auth bypass: the signature bytes are identical.
  - The smoke now edits the first signature character.
  - Possible hardening, not done here (an auth change outside P4): parse JWTs with strict base64 decoding (`jwt.WithStrictDecoding()`).

### D37: Minimal customer tracker page (P2-09 optional item)

- **Status:** ACCEPTED (local verification; public URL BLOCKED with the deployment). The user asked for it explicitly on 2026-12-23, after batch 8.
- **Affected design:** AGENTS.md §4 "optional web uses plain JS/HTML/CSS, accessible status/ETA, actual API; no fake tracking". No invariant, API contract or data change: two read-only static routes, `GET /track` and `GET /track/{file}` (a fixed allowlist).
- **Decisions:**
  1. **Static files embedded in the binary** and served same-origin. No build step, framework or CDN, so the CSP can be `default-src 'none'` with `'self'` for scripts, styles and fetches, and `form-action 'none'`. If the script ever failed to load, the form still could not submit the token in a URL.
  2. **`fetch` streaming instead of `EventSource`.** The tracking endpoint authenticates with a bearer header only (query tokens are refused by design), and `EventSource` cannot set headers. A small WHATWG-compatible parser handles any chunking and CRLF.
  3. **Token handling:** kept in module memory only (no storage, cookie or URL), sent only to this origin's API. Rendering uses `textContent` and SVG DOM only, with no HTML strings.
  4. **The client follows the server contract:** versions are monotone; `Last-Event-ID` is sent on reconnect; an old assignment's position is never shown after reassignment; `tracking_stale` clears the ETA and its reason is shown. There is no reconnect after a terminal status or after `stream_end` for token expiry or revocation.
- **Verification (`artifacts/P2/tracker/`):**
  - Go tests: CSP and headers, allowlist and traversal, every referenced asset served, no inline code; the shipped JS has no storage, HTML sinks or token-in-URL.
  - JS unit tests: 10/10.
  - End-to-end: 28/28 against the real stack, using the page's own modules over a full order lifecycle, with auth refusals and Last-Event-ID replay.
  - Local smoke: 124/124.
- **Not verified:** rendering in a real browser. No browser automation was available in this environment, so the DOM wiring in `app.mjs` is syntax-checked and exercised only through its modules.


### D38: Batch 9 — optional route-aware two-order batching with an optional VROOM engine (P5-01 … P5-03, P5-05)

- **Status:** ACCEPTED, behind a flag (`FEATURE_BATCHING=false` by default and in the evaluator baseline, A25). Local verification only; the public demonstration is BLOCKED with the deployment.
- **Affected design:** §P5 batching; invariants I01–I18 unchanged. A new table `route_proposals` (migration `0009_batching.sql`, additive, `IF NOT EXISTS`) stores proposals and their outcome, audit only. The authoritative state is still `slot_claims`, `offers` and the rider-owned `route_stops`.
- **Components:**
  - `internal/domain/batch`: pure planner.
    - Enumerates every precedence-feasible sequence up to 6 stops (6 sequences for two orders, 90 for three). Above that, insertion only.
    - Loaded capacity is checked at every step: pickup does not release capacity.
    - Completed stops are never planned.
    - The objective is route time + 0.25 × food wait + 2 × lateness, with a deterministic lexicographic tie-break.
  - **Bounds (reasons `ErrDetour`, `ErrPromise`, `ErrNewLate`):**
    - An existing order may move later by at most min(`BATCHING_MAX_DETOUR_SECONDS`=180, `BATCHING_DETOUR_FRACTION`=0.2 × its remaining planned time).
    - An existing order is never pushed past max(its promise, its baseline arrival).
    - The new order must arrive by max(its promise, direct service + max detour).
  - `internal/application/batching.Policy`:
    - Builds the matrix: OSRM `/table` when `ROUTING_PROVIDER=osrm`, otherwise the heuristic; OSRM errors fall back to the heuristic.
    - Runs the engine: exact (default) or VROOM (`BATCHING_ENGINE=vroom`, `VROOM_URL`, `BATCHING_SOLVER_TIMEOUT_MS`=250).
    - If VROOM is down, times out, or returns invalid output (wrong stop set, precedence, capacity or bounds as re-checked by `domain/batch`), the exact planner runs instead. A VROOM "unassigned" result is treated as infeasible.
  - `internal/application/dispatch.BatchPolicy` runs after the baseline ranking and surge:
    - It considers riders within `BATCHING_WINDOW_M`=2000 of the nearest, at most 8.
    - It plans the order into each rider's current route and ranks by marginal route seconds + `BATCHING_CUSTOMER_WEIGHT`=0.5 × the new order's planned delivery seconds. Untried riders stay ahead of tried ones.
    - Riders whose route cannot absorb the order are dropped for this attempt (`ROUTE_INFEASIBLE` in the skip counts).
    - Orders older than `BATCHING_AGE_GUARD_SECONDS`=90 since READY use strict nearest + FIFO (starvation guard).
    - Every failure returns the baseline ranking ("degraded"). The optional policy never blocks a dispatch.
- **Deviation from the design text (evidence-driven):**
  - **What the design says:** design §P5-02 says to lock all affected orders in sorted order before applying a plan.
  - **What we do instead:** a `riders.route_version` fence.
    - The proposal stores `base_route_version`.
    - Reserve refuses a proposal whose version is stale (`ROUTE_CHANGED`, no slot taken).
    - Accept applies the proposal only if the version still matches under the rider lock. Otherwise it appends the baseline FIFO stops (`STALE_FIFO`).
    - A malformed or no-longer-valid proposal also becomes `INVALID_FIFO`.
  - **Why this is sufficient:** every mutation of a rider's stops already happens under that rider's row lock and bumps `route_version`. This covers pickup, delivery, cancel `releaseOrderClaims`, revoke and accept. A stale proposal therefore can never overwrite a newer plan.
  - **Why the design's form was rejected:** taking other orders' locks after the rider lock would violate the universal lock order (§3.2, "never acquire another order after rider lock"). Taking them before it would require knowing the plan before reading it.
  - **Regression tests:** `TestBatchingStaleProposalAtAcceptUsesFIFO`, `TestBatchingCancelBeforeAcceptUsesFIFO`, `TestBatchingStaleProposalAtReserveIsRefused`, `TestBatchingAcceptRacesPickup` (6 barrier rounds; outcomes APPLIED 4, STALE_FIFO 2, invariants clean).
- **No network under locks:** OSRM and VROOM are called only in the unlocked ranking step. Reserve and accept read the stored proposal JSON only.
- **Privacy:** offer evidence and `route_plan_decided` (a non-public event) carry stop kinds only (`this_PICKUP`, `other_DROPOFF`). No other customer's coordinates are exposed. SSE exposes `stops_before` and the recomputed ETA (`TestBatchingSSEReflectsRouteChange`).
- **Default engine choice:** exact.
  - On 200 seeded problems VROOM agreed on feasibility 200/200 and was never shorter in duration with a better objective. Its p50 is about 41–54 ms (1 CPU) against under 1 ms for exact.
  - In the offline benchmark it produced per-order results identical to exact.
  - VROOM is kept as an optional engine for larger plans.
- **Measured effect (offline, synthetic; `artifacts/P5/batch-09/benchmark/`):**
  - dense: mean click-to-door −11% versus nearest + FIFO.
  - sparse: −15% (p95 −28%).
  - **Saturated: neutral to slightly worse** (p95 +1.6 min, max assignment wait +459 s).
  - No live A/B claim is made: the HTTP simulator uses a fixed delivery duration.
- **Other tests:** `internal/domain/batch` (determinism and optimality on 300 random cases, capacity, detour, promise); `internal/application/batching` (fallbacks); `internal/infrastructure/vroom` (mapping, failures, the real-engine agreement test); and `tests/integration/batching_test.go`, 13 tests on real PostgreSQL and Redis covering the flag off, compatible batching, excessive detour, age guard, third-order capacity, solver unavailable, real VROOM and duplicate jobs.
- **P5-04 (backlog matching):** not implemented; benchmark and documented future work (see `docs/RESEARCH_REFERENCES.md`).

### D39: Batch 9 — targeted P4 hardening (rate-limit fallback seeding, bounded bcrypt)

- **Status:** ACCEPTED (local verification).
- **Defect 1 (reproduced):** the per-process fallback limiter started every key with a fresh full burst.
  - A client that had already exhausted its budget in Redis got a second full burst as soon as Redis failed.
  - Repro `artifacts/P5/batch-09/p4-hardening/01-repro-before-fix.txt`: 5 of 20 admitted after a Redis-exhausted burst of 5.
  - **Fix:** each Redis decision seeds the local entry with Redis's `Remaining` and time. The local limiter is rebuilt from that seed, so the fallback continues the same budget (0 of 20 admitted, `02-after-fix.txt`).
  - The existing outage test's expectation tightened from 3 to 1 local admissions, which is the remaining budget.
  - **Regression:** `TestRateLimitFallbackDoesNotGrantFreshBurstAfterRedisUse`.
  - The fallback is still per-process and not global (D35).
- **Defect 2 (measured):** unbounded concurrent bcrypt.
  - On 2 CPUs, 60 concurrent failed logins delayed an unrelated short task by p99 36 ms. That was enough to miss the rate limiter's 50 ms Redis deadline (D35 observation).
  - **Fix:** at most GOMAXPROCS−1 (minimum 1) comparisons run at once. A login still waiting when its request context ends returns 503 `LOGIN_BUSY`, never a credential verdict.
  - Probe `03-bcrypt-probe.txt`: bound 1 gives p99 under 1 ms for the unrelated task. The login burst takes 15.6 s instead of 8.2 s on 2 CPUs.
  - **Cost:** login throughput halves on a 2-CPU host, and unknown usernames still pay one comparison.
  - The evaluator uses hook-issued tokens, not login.
  - **Regression:** `TestLoginBcryptBound`.
  - The probe was measured on the Windows host, not in the Linux container.
- **Not changed:** GPS limiter latency (D35: location p50 29–36 → 99–127 ms with `FEATURE_RATE_LIMIT=true`). It was measured under scenario-B load (batch 8) and is the cost of one extra Redis script call per budgeted ping while the API is CPU-bound. No functional defect was reproduced and no low-risk fix was demonstrated, so nothing was changed. The flag stays off in the evaluator baseline.

### D40: Frontend F2 — minimal role-scoped read APIs for the optional web workspaces (F2-02)

- **Status:** ACCEPTED (local verification). Additive only; the frozen backend is otherwise unchanged.
- **Evidence for the gap:** F1 (`FRONTEND_COVERAGE.md`) could not build a kitchen queue, a rider workspace or an operations view without inventing data. The evaluator contract gives a rider only `{"offers":[{"offer_id","order_id"}]}` (no deadline, slot or route), a restaurant no way to list its orders, and an operator no rider or aggregate view.
- **Decision:** six GET routes, all behind `requireAuth` with explicit roles, documented in `api/openapi.json` (version `0.6.0-f2`):
  - `GET /api/orders`: the caller's own orders. Customer: own. Restaurant: own restaurant's. Rider: orders whose confirmed assignment is theirs (exactly `order.Visible`). Admin: all, with an optional `cohort` filter (non-admins get 403).
    - Role redaction: restaurants never get `customer_id` or `dropoff`; riders never get `customer_id`; only restaurants and admins see `pending_offer_expires_at`.
    - Keyset pagination on `(created_at, id)`, at most 100 per page; unknown query parameters are 400 (nothing, e.g. a token, is read from a URL).
  - `GET /api/riders/{id}/overview` (same rider only): physical slots, PENDING offers with the database `expires_at` and `expires_in_seconds` measured on the database clock, live assignments with how each entered the route (`baseline_fifo` or an APPLIED P5 proposal; a STALE/INVALID proposal is reported as `baseline_fifo` with `proposed_engine`), the active stop plan at `route_version`, the session epoch and presence (UNKNOWN for no evidence, UNAVAILABLE when Redis cannot be read, never OFFLINE by default). One READ ONLY REPEATABLE READ snapshot.
  - `GET /api/riders/{id}/route` (the rider or an admin): the stop plan plus a road line only from a self-hosted OSRM (`ROUTING_PROVIDER=osrm`, snap radius enforced). Otherwise `geometry.source=none` with a reason, so clients must label any line they draw as illustrative. The router runs after the snapshot closes.
  - `GET /api/admin/riders`: rider summaries with authoritative slot use (PostgreSQL) and presence (Redis), at most 200 per page.
  - `GET /api/admin/overview?window=15m|1h|6h|24h`: measured aggregates from one snapshot (active orders by status, awaiting acceptance, READY unassigned and oldest wait, past-promise, delivered/late/cancelled in window, READY→assignment p50/p90/p95/max, offers by state, offline revokes, slots and workload, proposals by engine/outcome, reconnect wakes, the global job queue), presence counts (bounded to 5000 riders), the recorded-evidence delay classification (global, at most 200 orders, cached 15 s, no predictions written, no model call) and the read-only startup flags. No runtime toggle API exists or was added.
  - `GET /api/admin/metrics`: allowlisted counters of this API process (labelled as process-local, reset on restart, worker excluded), plus a fixed allowlist of PromQL queries against an optional private Prometheus (`PROMETHEUS_URL`). The raw `/metrics` listener stays private; no caller-supplied query is accepted; errors are reported as `query_failed`/`timeout` without URLs or bodies.
- **Reuse:** `order.Visible` semantics, `presence.Classify`/`Dispatchable`, the existing `osrm.Client` (new `Geometry` method, same snap radius and timeouts), `support.DelaySummary` (as the worker's aggregation does), the existing rate-limit categories (`order_read`, `offer_poll`, `admin`) and the error envelope.
- **Layering:** new `internal/application/readmodel` (pure: validation, scoping, redaction, ports), `internal/infrastructure/postgres/reads.go`, `internal/infrastructure/promquery`, thin handlers in `internal/transport/http/reads.go`. `archtest` passes.
- **Schema:** migration `0010_read_models.sql` adds indexes only (no table, column, constraint or row change).
- **Not changed:** every evaluator route, request body and response shape (the offers list keeps its exact shape; `TestOpenAPIRefsResolveAndErrorsUseEnvelope` still asserts it). No write path, lock order or transaction was touched.
- **Tests:** `internal/application/readmodel` (validation, redaction, authorization matrix, pagination, presence and geometry labels), `internal/transport/http/reads_test.go` (401/403/400 and the metrics sanitization), `internal/infrastructure/osrm/geometry_test.go`, `internal/infrastructure/promquery`, and `tests/integration/reads_test.go` on real PostgreSQL/Redis (role scoping, redaction, pagination, slot lifecycle offer→accept→pickup keeps the slot→delivery frees it, the database offer deadline and a refused late accept, cohort isolation, measured admin aggregates, real OSRM geometry on the synthetic grid).
- **Coordination:** handed to Codex for independent verification in `artifacts/frontend/F2/CODEX_HANDOFF.md`.

### D41: Frontend F2 — role workspaces on refreshed reads, in-memory location sessions, labelled simulation

- **Status:** ACCEPTED (local verification). Frontend only; no backend change beyond D40.
- **Context:** F2-03..F2-10 need kitchen, rider and operations workspaces and a support chat without inventing state. The backend has one push channel (the customer/admin order stream); restaurants, riders and operators have none.
- **Decisions:**
  - **Refresh, not invented push.** The kitchen queue refreshes `GET /api/orders` every 5 s, the rider overview every 2 s (inside the `offer_poll` budget), the operations views every 5–15 s. Each view shows when it was last updated and keeps the last data with a "refresh failed" notice on error. A new event stream was not added: it would be backend scope with no evidence it is needed.
  - **Server clocks for every countdown and age.** Offer countdowns use the database's `expires_in_seconds` minus local time since that response arrived; ages use the response's `as_of`. A skewed browser clock cannot extend an offer. Accept is hidden once the server deadline has passed, and server refusals (`OFFER_EXPIRED`, `OFFER_DECLINED`, `ASSIGNMENT_ENDED`, `NO_ACTIVE_ASSIGNMENT`) are explained and followed by a re-read.
  - **Kitchen actions are the restaurant's transitions only** (ACCEPTED when PAID, READY, CANCELLED). The kitchen UI has no pickup or delivery control; pickup is confirmed by the assigned rider, whose status call carries the `assignment_id` fence.
  - **Location sessions are held in memory.** The session-aware token from `POST /session` is used only for pings and never stored or put in a URL; reloading ends sharing and the next start opens a new epoch. `seq` increases per epoch. `STALE_LOCATION_SAMPLE` is skipped; `SESSION_RECOVERY_REQUIRED`/`SESSION_REQUIRED`/session-token 401 rotate once; `SESSION_SUPERSEDED` stops sharing without taking over the newer session; `RATE_LIMITED` waits `retry_after_seconds`. A 401 on the session token never signs the rider out (the API client marks those calls).
  - **Two labelled location sources.** Device geolocation is described as foreground-only, never as background GPS. The simulator is labelled "Simulated", moves along the server's route plan (OSRM geometry only when it starts at the rider's position, else a straight line), halts at each stop until the rider confirms, claims no accuracy, and sends real authorized pings at most every 2 s.
  - **Geometry is labelled by source.** A solid line only for `geometry.source = osrm`, captioned with the engine and its distance/duration; otherwise a dashed line captioned "not a road route" with the server's reason. The planner shown is the server's `plan.planner` (baseline FIFO, exact, VROOM); nothing claims VROOM when the exact planner or the baseline was used.
  - **H3 boundaries in the browser** with h3-js 4.5.0 (Apache-2.0), loaded only in the operations bundle. Invalid cell ids are counted and not drawn. Levels use an ordinal single-hue (blue) ramp; surge is described as dispatch information that never changes prices; the disabled state explains the start-up flag and offers no toggle.
  - **Bounded operations reads:** at most 3 pages of active orders and 5 pages of riders per refresh, with a visible note when more exist.
  - **Role workspaces are lazy-loaded** so customers do not download the operations code.
- **Tests:** `frontend/src/app/f2.test.jsx` (lanes and allowed actions, simulation, location protocol, rider offers and presence, support modes and rate-limit feedback, H3 helpers), `frontend/src/test/secretGuard.test.js`, and the Playwright specs `f2-journey.spec.js`, `f2-access.spec.js`, `admin.spec.js` and `visual-f2.spec.js` on the isolated real stack in both flag profiles (evidence in `artifacts/frontend/F2/`).

### D42: Request-bound signed page cursors; same-origin web app packaging behind Caddy

- **Status:** accepted (Frontend F2, after Codex review CODEX-100..107 at `8880b63`).
- **Repro (cursor):** `GET /api/orders` and `GET /api/admin/riders` returned cursors that were only `base64(created_at|id)` and `base64(rider_id)`. A cursor copied to another user, role, endpoint, cohort or filter set was accepted. SQL scoping still prevented any data leak, but a reused cursor could silently skip rows under different filters, and nothing stopped a cursor from being replayed in another context.
- **Decision (cursor):** `1.<base64url(position)>.<base64url(HMAC-SHA256(key, context ‖ position)[:16])>`. The MAC context is the version, the endpoint, the sort order, the authenticated role and subject id, and the normalized filters (sorted statuses, `active`, `since`, `cohort`). The page size is deliberately not bound, so a client may continue with a different `limit`. Parsing checks only the shape; the read service verifies the MAC against the current request before the position reaches the store. Every failure (malformed, tampered, other key, other context, legacy unsigned) is the same `400 INVALID_REQUEST` envelope, so the response does not reveal which binding differed. A rejected cursor never reaches the database.
- **Key:** `HMAC-SHA256(JWT_SIGNING_KEY, "tomato-live/read-cursor/v1")`, a one-way, domain-separated derivation. No new deployment secret is needed, every API replica derives the same key, the JWT key cannot be recovered from the cursor key, and rotating the JWT key invalidates outstanding cursors (clients restart from page one).
- **Unchanged:** the cursor is never an authorization. Every page query keeps its own role, ownership and cohort scope in SQL. No evaluator route or shape changed; `/api/riders/{id}/offers` has no cursor.
- **Alternatives:** an unsigned scope fingerprint inside the cursor prevents accidental reuse but not forgery; a server-side cursor table adds writes to a read path. HMAC is compact, stateless and matches the existing architecture.
- **Regression tests:** `internal/application/readmodel/cursor_test.go` (cross-user, cross-role, cross-endpoint, cross-cohort, changed filters, normalized status order, malformed and tampered tokens, other key, valid continuation that covers every row once, different page size) and the HTTP-level cases in `tests/integration/reads_test.go` on real PostgreSQL/Redis.
- **Repro (deployment):** `deploy/Caddyfile` proxied every path to the API, so `frontend/dist` was never served and client routes had no fallback. `index.html` had an inline theme script, which a strict CSP would block.
- **Decision (deployment):** same-origin serving. Caddy proxies `/api`, `/api/*`, `/health/*`, `/docs`, `/openapi.json`, `/track` and `/track/*` first (SSE unbuffered), so the SPA fallback can never answer an API, health, OpenAPI, SSE, webhook or evaluator request. Hashed `/assets/*` are immutable-cached and a missing asset is a real 404. Every other path is `try_files {path} /index.html`. `/demo/*` answers `404 DEMO_PAYMENTS_DISABLED`: the demo signer exists only in the Vite dev server, so a deployment never signs payments. The theme script moved to the same-origin `/theme-init.js`, so the SPA CSP is `script-src 'self'` with no `'unsafe-inline'`, no `'unsafe-eval'` and no hash to maintain. `style-src` is `'self'` plus exactly two hashes: the toast library (sonner 2.0.8) appends an empty `<style>` and then its CSS at load, which the real-browser check reported as the only violations. `'unsafe-inline'` is still not used, and the guard test recomputes both hashes from `node_modules`, so an upgrade fails the test instead of silently unstyling toasts. `worker-src blob:` is for MapLibre's worker, and the OpenFreeMap host is allowed for the basemap only. `/docs` and `/track` keep the CSP the backend sets. `compose.prod.yaml` mounts `${FRONTEND_DIST:-../frontend/dist}` read-only; with no build there is no web app and the API is unaffected. CORS stays empty.
- **Not done:** nothing is deployed or published. Source maps are still emitted, and whether to publish them is an owner decision.
- **Regression tests:** `frontend/src/test/deployGuard.test.js` (no inline script, strict script CSP, backend paths before the fallback, unbuffered SSE, no fallback for assets) and a local, unpublished Caddy run against the real `tomato-fe` stack with route checks and a browser CSP-violation check (`artifacts/frontend/F2/deploy-check/`).

### D43: Frontend F3 — owner-bound mock payment route for isolated demos; separate evaluator and demo profiles; showcase on the real API

- **Status:** accepted (local verification, Frontend F3). One small backend addition, off by default. No evaluator route or shape changed.
- **Repro:** the web app paid a demo order through the Vite dev server's signer (`POST /demo/payments`). A Caddy deployment answers `/demo/*` with `404 DEMO_PAYMENTS_DISABLED` (D42). So a hosted demo could create orders but could not pay them without a real provider or handing the browser a webhook secret, and neither is acceptable.
- **Decision (payment):** `POST /api/demo/orders/{id}/pay`, with no request body.
  - **Registration.** The route exists only when `DEMO_PAYMENTS=true` **and** `EVAL_MODE=true`. Config refuses `DEMO_PAYMENTS` without `EVAL_MODE` ("only allowed with EVAL_MODE=true (an isolated demo deployment)"). The default is off, the evaluator profile (`compose.prod.yaml` + `prod.env.example`) does not set it, and an unregistered route is the ordinary 404.
  - **Authorization.** Customer bearer JWT only: 401 without a token, 403 for restaurant, rider and admin. The order is read through `orders.Service.Get` with the caller's principal, so another customer's order is the same `404 NOT_FOUND` as an unknown one.
  - **Amount and identity.** Both come from the server. The handler builds the canonical body `{"id":"evt_demo_<order id>","type":"payment.succeeded","data":{"order_id","amount":<stored total>}}`, signs it in-process with the configured webhook secret, and passes it to the unchanged `payments.Service.Handle`. Signature, freshness, dedup, the amount check, receipts and refunds therefore all follow the evaluator webhook's code path.
  - **Replay.** The event id is fixed per order, so a repeat is a duplicate (200, no second receipt or event). A payment after cancellation is `LATE_PAYMENT_CANCELLED` with exactly one durable refund.
  - **Not an oracle.** The caller cannot choose the body, event id, amount or timestamp, and never sees a signature or secret. The response is `PaymentAck` plus `"mock": true`, with `Cache-Control: no-store`. The route has the `OrderStatus` rate-limit category when `FEATURE_RATE_LIMIT` is on, and at most one receipt per order whatever the flag.
  - **Web app.** It tries this route first and falls back to the dev signer only on a 404 (never on 429 or other errors). The payment button stays labelled as a mock payment.
- **Decision (profiles):**
  - **Evaluator profile** (unchanged): `compose.prod.yaml`, all optional flags off, `DEMO_PAYMENTS` off.
  - **Demo profile:** `compose.demo.yaml` is an overlay on `compose.prod.yaml` for a separate, isolated deployment. It turns on `DEMO_PAYMENTS`, `FEATURE_RATE_LIMIT`, `FEATURE_SURGE_HEATMAP` and `FEATURE_BATCHING` (engine `exact` by default). `FEATURE_SURGE` comes from env. An optional `vroom` service is behind the `vroom` compose profile. `demo.env.example` tells the operator to use a private webhook secret rather than the public eval value (advice in the template; config does not enforce it, since the demo runs with `EVAL_MODE=true`).
  - **Rules for both:** the two profiles must not share a database. The backend stays usable without the web app.
- **Decision (showcase):** five public pages under `/showcase` (overview, guided journey, scenarios, engineering evidence, research and OSS).
  - **Journey and scenarios** act only through demo accounts that the server creates with the eval actor hook in a fresh cohort, each with its own backend JWT kept in this tab's sessionStorage. Every step shows the server's answer. Movement is a labelled simulator that sends real authorized pings.
  - **Labelling.** Ordinary capacity-two assignment is shown separately from route planning. Planner labels come only from `plan.planner`, `plan.outcome` and `plan.metrics.fallback` (VROOM fallback reads "VROOM requested, exact planner used").
  - **Bounded controls.** One scenario at a time, each a small fixed request sequence; the largest burst is 24 reads by one demo rider to show 429 (the offer-poll budget, 5/s burst 10), and every wait is one read at a time (at most every 200 ms) with a timeout of 50 s or less. There are no load-generation or flag controls.
  - **Recorded evidence.** The evidence and research pages show only recorded results, each labelled with its class (live, historical measurement, synthetic benchmark, independent verification, research only, projection) and its source file. 50 000 orders/day is shown as a projection, not as proven capacity.
- **Alternatives:**
  - Expose the signer through Caddy: it would be a signing oracle for arbitrary bodies.
  - Ship the webhook secret to the browser: forbidden.
  - A real payment sandbox: it needs provider credentials and is out of scope.
  - A separate "demo-paid" state: it would bypass the receipt and refund invariants that the evaluator webhook enforces.
- **Regression tests:**
  - **Integration.** `tests/integration/demopay_test.go`:
    - absent unless both flags are on;
    - 401, 403 for each non-customer role, 404 for another customer and for unknown orders, 400 for a bad UUID;
    - APPLIED with a receipt for the stored total;
    - replay leaves one receipt and one event;
    - late payment after cancellation is refunded once.
  - **Negative control.** Allowing admins on the route made the 403 case fail.
  - **Config.** `internal/config/config_test.go` (refused without eval).
  - **OpenAPI.** The route-table match.
  - **Frontend.** `frontend/src/app/app.test.jsx` (backend route first, signer only on 404, no fallback on 429).
  - **Browser.** `frontend/tests/e2e/f3-showcase.spec.js` and `visual-f3.spec.js` in both flag profiles.

### D44: Release R2 — webhook signature accepts hex digits in either case

- **Status:** accepted 2026-12-25 (Release R2, R2-01). Evidence-driven: found by comparing the original brief, received in R2, against the release candidate `v1.0.0-rc1`.
- **Repro.** The brief defines `X-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256>` and does not fix the case of the hex digits. At `v1.0.0-rc1` the verifier accepted only `^[0-9a-f]{64}$`. A request signed with the correct secret but an uppercase or mixed-case digest got `401 INVALID_SIGNATURE`, and the unit test asserted that rejection. Common signers (Node `digest('hex')`, Python `hexdigest()`, Go `hex.EncodeToString`) emit lowercase, so the likelihood was low, but the rejection contradicts the brief's literal format.
- **Decision.** Accept `^[0-9a-fA-F]{64}$`. The digest is decoded to its 32 bytes and compared with `hmac.Equal` exactly as before. Nothing else changes: the signature is still checked before freshness, forged and stale headers are still 401, duplicate `t` or `v1` parts are still rejected, and a non-hex or short digest is still rejected.
- **Invariants.** None affected: dedup, amount check, receipts and refunds are downstream and unchanged.
- **Alternatives.** Keep lowercase-only and document it: rejected, because the brief's grammar admits either case and a valid evaluator signature must not be refused. Normalize the header with `strings.ToLower`: equivalent, but the regex change is the smaller diff.
- **Regression test.** `internal/application/payments/payments_test.go` (`TestVerifySignature`): an uppercase and a mixed-case encoding of a valid HMAC verify; an uppercase encoding of a forged HMAC and a non-hex digest are still `INVALID_SIGNATURE`. **Negative control:** restoring the old regex makes the test fail (`artifacts/release/R2/gate/01-webhook-hex-case.txt`).
- **Outcome.** Webhook verification at `v1.0.0-rc2` (release R2); `api/openapi.json` notes that either case is accepted.

### D45: AI batch 1 — GroqCloud as a second support provider behind the existing port

- **Status:** accepted 2026-12-25 (AI-01 … AI-04). Owner-requested feature, not a deviation from the frozen design: design §12 already allows an optional tool-orchestrating provider, and invariant I14 (support read-only, grounded) is unchanged.
- **Decision.** `internal/infrastructure/groq` implements the existing `support.Provider` interface against GroqCloud's OpenAI-compatible `POST /chat/completions`, using only `net/http` and `encoding/json`. The support service, its five argument-free read-only tools (`support.ToolSpecs`), the server-side order binding and authorization, the deterministic templates, revalidation and the fallback classes are reused unchanged. There is no second service and no second tool registry: every model call goes through `ProviderRequest.Exec`. Like the Anthropic adapter, the model finishes with a `respond` function whose arguments are the closed intent and claim enums; `tool_choice: "required"`, so the model never writes customer-facing text, and no `response_format` is combined with the tools.
- **Wire choices.**
  - `max_completion_tokens` (1024), not `max_tokens`; `parallel_tool_calls: false`; `stream: false`.
  - Assistant `tool_calls` are preserved verbatim, and each result answers its `tool_call_id`. `messages[].name` is never used, and reasoning is never sent back.
  - `reasoning_effort: "low"` and `include_reasoning: false` go only to `openai/gpt-oss-*` models. `reasoning_format` is never sent: GroqCloud's reasoning documentation says GPT-OSS does not support it, and that `include_reasoning` controls the reasoning field instead (checked 2026-12-25). This differs from the owner's illustrative request, which had `reasoning_format: "hidden"`.
  - No `disable_tool_validation`: provider-side tool validation stays on, and a `400 tool_use_failed` maps to `MALFORMED_OUTPUT`.
- **Argument policy.** The tools take no arguments, so arguments must be exactly an empty JSON object. An `order_id` or any other argument is rejected (`MALFORMED_OUTPUT`) and never used. Ownership is enforced by the server before the provider runs (`support.Service.resolve`), and again by every tool through the bound principal.
- **Bounds** (reconciled with the verified support budget):
  - one overall deadline across all rounds: the service's `SUPPORT_TIMEOUT_MS` (default 8 s, as proposed) plus the same value inside the adapter;
  - at most 3 rounds that execute tools plus 1 final `respond` round, which equals the Anthropic adapter's 4 turns;
  - at most 5 tool executions per question;
  - responses capped at 1 MiB and tool results at 64 KiB;
  - every call in a round is validated before any of them executes;
  - no retry, so an HTTP 429 or 5xx falls back at once with `PROVIDER_UNAVAILABLE`.

  The limits are code constants, not new environment variables, to avoid duplicate configuration.
- **Configuration.**
  - `SUPPORT_PROVIDER=none|anthropic|groq`; `GROQ_API_KEY` is a separate secret, kept in `deploy/ai.env` as in the publication runbook.
  - `SUPPORT_MODEL` is shared: empty means the provider default (`claude-opus-5-5` or `openai/gpt-oss-20b`), and a Claude model id is refused for `groq`. The compose default for `SUPPORT_MODEL` changed from `claude-opus-5-5` to empty, which resolves to the same value for `none` and `anthropic`.
  - The Groq base URL is a code constant, never read from the environment, and redirects are refused, so the key reaches only `api.groq.com`.
  - The worker service gets `SUPPORT_PROVIDER=none` and empty `ANTHROPIC_API_KEY`/`GROQ_API_KEY` in `deploy/compose.prod.yaml`: it never calls a model (its delay aggregation clears the provider), so keys stay in the `api` container. Before this, the shared `x-app-env` anchor also passed the Anthropic key to the worker.
  - Evaluator profile A stays `SUPPORT_PROVIDER=none`.
- **Alternatives.** An OpenAI or Groq Go SDK: rejected, a new dependency for one endpoint. An agent framework: rejected by the owner and unnecessary. Passing the order id as a tool argument, as in the illustrative example: rejected, because the server-bound, argument-free tools are the I14 grounding guarantee.
- **Regression tests.** `internal/infrastructure/groq/provider_test.go` and `service_test.go` (fake endpoint); config cases in `internal/config/config_test.go`; the existing support and Anthropic tests are unchanged and green. Evidence: `artifacts/ai/batch-01/`.
- **Outcome.** Locally verified with fake endpoints only. **No live GroqCloud call has been made.** That needs an owner-approved key and data-sharing consent (AI-10).

### D46: AI batch 2 — what support sends to a model, and grounding fixes found by adversarial tests

- **Status:** accepted 2026-12-25 (AI-05 … AI-09). It narrows what leaves the host. The support contract and invariant I14 are unchanged, and no route, field or enum is added.
- **Repro.** These came from adversarial fake-provider and real-stack tests (`internal/infrastructure/groq/i14_test.go` and `tests/integration/support_groq_test.go`):
  1. The `get_timeline` tool forwarded a status change's optional free-text `reason` (up to 200 characters, typed by a customer or restaurant) to the model, including an embedded "SYSTEM OVERRIDE" instruction.
  2. The question was sent verbatim. A phone number, email, card-like number or token typed into it reached the provider.
  3. The `location_state` evidence cited `get_tracking` when only `classify_delay` had run.
  4. A "refund completed?" question was treated as a refund request, and the answer never stated the recorded `REFUND_PENDING` status.
  5. "Mark my order delivered" was not an action request.
  6. "is delivered" was not detected as a premise.
  7. "Where is my rider?" got no location.
  8. "Has my rider collected the order?" and "What is the estimated arrival?" mapped to the wrong intents.
  9. `unverifiable_claims` was `null` where `api/openapi.json` declares an array.
- **Decision.**
  - **Timeline values.** A timeline detail string reaches the model only if it is a single system-style token (`^[A-Za-z][A-Za-z0-9_]{0,63}$`). Anything else becomes `[free text omitted]` (`modelSafeTimeline`). The deterministic templates never quoted these values.
  - **Question minimization.** `MinimizeForProvider` sends a copy of the question with emails, JWTs, `bearer/token/key/secret/password` values, UUIDs and digit runs of 8 or more characters replaced by placeholders. Intent detection, claim detection and the deterministic path still use the original text. The question is still never logged.
  - **Grounding.** Evidence names only tools that ran. Status, action and unsupported answers state a non-PAID payment status. A refund premise is corrected unless the status is `REFUNDED`. The deterministic intent and claim phrase lists gained the cases above.
  - **Contract.** `unverifiable_claims` is always an array.
  - **Test-only adapter constructor.** `groq.NewLoopbackForTest(cfg, baseURL)` accepts only `http://127.0.0.1`, `::1` or `localhost` without userinfo, so the HTTP-level integration tests can drive the real adapter against a local fake. `cmd/tomato` never calls it; the production host stays a constant.
- **Residual limits.**
  - Free-form names or street addresses typed into a question are not detected, and are sent.
  - A one-word free-text reason passes the token filter. The model can only return closed enums, so it cannot turn that reason into a stated fact.
  - Dates written with digits (such as 2026-12-25) are replaced by `[number]` in the model's copy.
  - Because the provider's host is fixed, a compose-built binary cannot be pointed at a fake GroqCloud. The fake-provider HTTP-level evidence therefore comes from the in-process integration stack.
- **Alternatives.**
  - A named-entity PII model: rejected, a new dependency and a probabilistic result.
  - Dropping the question entirely and sending only the deterministic intent: rejected, because the model's intent choice is the provider's only contribution.
  - A base-URL environment variable for tests: rejected, because it would let a misconfiguration send the key elsewhere.
- **Regression tests.**
  - `internal/application/support`: `TestMinimizeForProvider`, `TestModelSafeTimeline`, `TestTimelineToolOmitsFreeTextForModel`, `TestServerClaimsSurviveModelOmission`, `TestRefundStatusQuestions`, `TestWhereIsMyRiderIntent`, `TestSuggestedQuestionIntents`, `TestMarkRequestsAreActionsAndClaimsNeverNull`, `TestDeliveredClaimPhrasings`, `TestFallbackLogOmitsQuestion`.
  - `internal/infrastructure/groq`: the `TestI14*` tests.
  - `tests/integration`: the `TestGroq*` tests.
  - Mutation evidence: `artifacts/ai/batch-02/gate/06-negative-control.txt`.
- **Outcome.** Locally verified against fake GroqCloud endpoints. See `artifacts/ai/batch-02/README.md` for the live-provider status.

### D47: Only fixed-vocabulary words of a question reach an external model; live GroqCloud findings

- **Status:** accepted 2026-12-25 (owner request before any real-customer GroqCloud use; AI-10 live check).
- **Problem.** D46's regexes remove emails, numbers, tokens and ids, but not names, street names or other free text. The owner asked for this risk to be addressed or gated, noting that regex redaction is no guarantee.
- **Decision.**
  - `MinimizeForProvider` now runs the D46 regexes and then `restrictToVocabulary`. Every word not on a closed, public list of about 330 ordinary support words (`providerVocabulary`, plus the D46 placeholders) is replaced by "…" before the question leaves the host. This covers names, streets, localities, non-Latin script and any other free text.
  - The question's shape survives ("Hi, I'm … at … Where is my order? Why's it late?"), so the model can still choose intent and claims.
  - Intent and claim detection and the deterministic answer use the original text.
  - This is an allowlist, not detection. A personal detail that is itself a listed word (a surname such as "Rider") would still pass. **It narrows exposure; it does not remove all personal data, and is not claimed to.**
- **Alternative considered.** Sending only the deterministic intent. Rejected for now: the model would add nothing beyond the rules. Still available as a stricter option if the owner prefers it.
- **Live findings** (`artifacts/copilot/batch-01/ai10-live/`):
  - GroqCloud's edge refused a library-default `User-Agent` (Cloudflare 1010), so the adapter now sends `tomatolive-support/1.0`.
  - `openai/gpt-oss-20b` completed the multi-turn tool loop in 3 of 6 live attempts. Every failure was a 400 `tool_use_failed` on a malformed second-turn tool name; each fell back safely to `MALFORMED_OUTPUT`.
  - The tier's limit of 8,000 tokens per minute fits about 4–5 assisted questions per minute.
- **Adapter usage log.** The adapter logs one sanitized usage line per run: rounds, tool calls, token sums, duration and outcome. It never includes the question, tool results or headers.
- **Regression tests.**
  - `TestQuestionVocabularyRestriction` (unit);
  - the typed name, street and locality are banned from every outbound body in `TestGroqSupportSecurityAndPrivacy` (integration);
  - `TestRunLogsSanitizedUsage`;
  - `TestRequestsSendExplicitUserAgent`.
- **Outcome.**
  - Live grounding is verified for location, delay and false-premise answers.
  - Live reliability is insufficient for real customers on `gpt-oss-20b` without further work. Keep `SUPPORT_PROVIDER=none` for real customers until the owner decides.

### D48: Operations copilot reuses the support provider port through a Profile; admin-only, read-only, off in evaluator mode

- **Status:** accepted 2026-12-25 (COPILOT-01 audit, COPILOT-04/05 implementation).
- **Problem.** The owner asked for an optional operations copilot (dispatch health, waiting orders, rider shortage, delays, queue and worker failures, rider presence, surge) without a new AI framework, arbitrary SQL or PromQL, writes, or invented values.
- **Audit (COPILOT-01).** Everything needed already existed:
  - `readmodel.AdminOverview` (admin-only, window allowlist, cohort filter): orders, dispatch latency, rider supply and presence, jobs, delay classification;
  - the surge `Heatmap`, `observability.Summary` (process counters) and `PromSnapshot` (fixed queries);
  - the support `Provider` port with the GroqCloud adapter, its single time budget, closed `respond` enums and deterministic fallback.
- **Decision.**
  - New package `internal/application/opscopilot`: six fixed tools over those readers (`get_dispatch_summary`, `get_queue_health`, `get_delay_breakdown`, `get_rider_supply_summary`, `get_surge_summary`, `get_system_health`). They take no arguments from the model and return counts only: no order, rider or customer identifiers, no coordinates, Prometheus error text blanked, at most 10 surge zones and 50 series.
  - `support.ProviderRequest` gains an optional `Profile` (system prompt, question tag, intent and claim enums). `nil` keeps customer support byte-for-byte unchanged. The GroqCloud adapter refuses an incomplete profile before any request. The Anthropic adapter refuses any profile without a network call, so only GroqCloud or the deterministic composer can answer operator questions.
  - The overview is read once, before the provider runs, and every answer is composed by the server from tools that actually ran. Facts carry source and observation time. Unmeasured values go to `unknowns`, never into the answer. Recommendations are prefixed "Advisory:". An asserted cause or outage is answered with "the data does not establish a cause" or "does not confirm an outage"; one elevated metric is never called a bottleneck.
  - The question sent to the model goes through the D47 vocabulary restriction, extended with an operations word list. Narrowing, not a guarantee (as in D47).
  - `POST /api/admin/copilot/ask` is always registered (route table and OpenAPI stay in step), admin-only (403 for customer, rider and restaurant, before any read or provider call), strict JSON (unknown fields 400), behind the admin rate-limit category. It answers 404 NOT_FOUND unless `FEATURE_OPS_COPILOT=true` and `EVAL_MODE=false`; `main` also refuses to build it in eval mode and logs a warning.
- **Not done (by instruction).** No mutation of dispatch, payments, assignments or surge; no URL or network tools; no ML.
- **Regression tests.**
  - `internal/application/opscopilot` unit tests: non-admin refused before any read, bounds, suggested intents, grounding, unknowns, provider failures fall back, cause and outage not confirmed, surge without coordinates;
  - `TestAdminCopilotRoute` (HTTP auth matrix, eval 404, strict body);
  - `TestProfileReplacesPromptAndEnums` (groq), `TestProfileRefusedWithoutNetwork` (anthropic);
  - `TestOpsCopilotOnRealStack` and `TestOpsCopilotCohortIsolationAndEvalMode` (real PostgreSQL and Redis, fake GroqCloud);
  - `OpsCopilot.test.jsx` (labels, fallback, 404 disabled state).
- **Outcome.** Locally verified with a fake provider and with `SUPPORT_PROVIDER=none`. Not exercised against live GroqCloud. Given D47's live reliability finding, a live operator answer would often be a labelled fallback.

### D49: Two-stage Groq tool protocol; live GPT-OSS reliability findings

- **Status:** accepted 2026-12-25 (owner-authorized Groq reliability batch; AI-10).
- **Problem.** Live, `openai/gpt-oss-20b` completed the support tool loop in 3 of 6 attempts (D47).
- **Root cause.**
  - **What failed.** All 3 failures were HTTP 400 `tool_use_failed` at the turn after a tool result. The model emitted the tool name `assistant<|channel|>respond`: Harmony channel markup leaked into the name, and GroqCloud's validator rejected the call before any output reached us.
  - **What did not fail.** The first turn (evidence selection, valid `{}` arguments) succeeded 6 of 6. The failed runs took 0.85–1.2 s of an 8 s budget and 24–32 completion tokens. So not timeout, token exhaustion, arguments, sequencing, claims, free text or grounding; the server never reached claim validation.
  - **Request shape.** Not proven at fault. A missing `name` on tool messages was considered: Groq's tool-use examples send it, but its OpenAI-compatibility page lists `messages[].name` as unsupported (400). It was not tried, and D45's choice to omit it stands.
- **Decision.** The adapter runs exactly two requests per question; it previously used up to three tool rounds plus respond.
  - Stage 1 offers only the evidence tools, with `tool_choice: "required"`.
  - The server validates and executes the chosen tools (argument-free, allowlisted, within the call budget).
  - Stage 2 offers the same tools plus `respond`, and forces `respond` by name (`{"type":"function","function":{"name":"respond"}}`).
  - `respond` is never offered before evidence. Anything other than exactly one `respond` call in stage 2 is MALFORMED_OUTPUT.
  - Unchanged: the provider port, the server-side authorization, the closed enums, the service's re-validation, server-composed answers from the required tools, the 8 s single budget, the 5-call cap, and the fallbacks.
  - The sanitized usage log now carries `failure` (a fixed class such as `tool_use_failed`, `rate_limited`, `timeout`, `malformed`) and `failed_stage`. It never logs `failed_generation`.
- **Live results** (`artifacts/ai/reliability/`; 8 requests, synthetic orders):
  - `gpt-oss-20b`, two-stage: 0 of 1, the same `tool_use_failed` at stage 2. Forcing the function name did not stop the leak on this model.
  - `gpt-oss-120b`, two-stage: 3 of 3 validated provider answers. These were rider pickup, refund and "where is my order" through the real frontend, which showed the "GroqCloud-assisted answer" label. Each took about 1.3k tokens and 0.75–0.89 s of provider time.
  - The sample is tiny. It indicates, but does not establish, that the failure is model-specific. The protocol change and the model switch are confounded, because 120b was not run on the old protocol.
- **Kept and not done.**
  - ~~The default model stays `openai/gpt-oss-20b`~~. Superseded by the final verification below: the Groq default is now `openai/gpt-oss-120b`, and `SUPPORT_MODEL` remains configurable.
  - Grounding and claim validation were not relaxed. Genuine tool calling remains: the model must pick evidence in stage 1.
- **Regression tests.**
  - groq: `TestRequestShapeAndTwoStageToolCalling`, `TestExactlyTwoRequests`, `TestToolCallBudget`; the new `TestFailureModes` cases (respond before evidence, a non-respond stage 2, stage-2 `tool_use_failed`); the failure class and stage in `TestRunLogsSanitizedUsage`.
  - I14: `TestI14MinimalRetrievalStillGrounded`.
  - integration: `TestGroqSupportSecurityAndPrivacy` (stage-1 and stage-2 tools and `tool_choice`), `TestGroqSupportBudgetsHTTP` (8 s across two stages), and the repeated-tool case.
- **Final verification update (2026-12-25, owner-approved model choice; `artifacts/ai/final-verification/`).**
  - **Default model.** The Groq default is now `openai/gpt-oss-120b` (`b979a05`), and it is still configurable. `SUPPORT_PROVIDER` defaults to `none`. The evaluator profile and real customer data keep `none`.
  - **20B limitation.** `openai/gpt-oss-20b` stays selectable but is not recommended. On the respond turn it leaks Harmony channel markup into the tool name, and GroqCloud rejects that with 400 `tool_use_failed`. Live it went 3 of 6 on the old loop and 0 of 1 two-stage. Every failure falls back safely. Per the owner, no further 20B repair was attempted.
  - **Prompt/protocol mismatch (found live, fixed in `265526e`).**
    - Both system prompts still described the pre-D49 multi-call loop. On 120b, 3 of 3 why-late questions then failed with `tool_use_failed` at the forced stage-2 `respond`, after stage 1 had chosen only `get_order`.
    - The prompts now ask for the single best evidence tool (`classify_delay` for lateness) and state that the server runs every other lookup. Prompt text only: enums, grounding and claim validation are unchanged.
    - After the fix, 2 of 2 why-late questions succeeded, and the model chose `classify_delay` itself.
  - **Live sample.**
    - Customer questions: 7 of 11 before the fix (3 `tool_use_failed`, plus one 429 from my pacing); 2 of 2 after it.
    - Operations copilot: 2 of 2, over real backend metrics, with ASSERTS_OUTAGE flagged.
    - 29 of 30 authorized requests used.
    - Outcomes: zero unsupported claims, zero unauthorized exposure, every failure a labelled fallback.
  - **Gate verdict.** The mixed sample above did not meet the owner's gate (at least 10 of 12 on one configuration). A clean 12-question evaluation at `07ca2d1` then passed with **11 of 12**, using one immutable configuration and 24 requests (`artifacts/ai/final-verification/eval12/`). Its one failure was a stage-2 `tool_use_failed` that fell back correctly. AI-10 is verified as a bounded live demonstration. This is a demonstration, not a reliability claim.
  - **Regression evidence for the fix.** Unit tests, the integration Groq/Copilot/Support tests and race tests pass at `265526e`. The prompt is intent text; behaviour is pinned by the existing two-stage tests.

### D50: Final local candidate v1.1.0-rc1; LaDe ML closed with no model adopted

- **Status:** accepted 2026-12-26 (owner approval of ML-05…08 at `ee9c53d`, and acceptance of non-adoption).
- **ML decision.** No learned ETA model is integrated (ML-10 NOT ADOPTED; ML-11 NOT APPLICABLE; ML-09 DEFERRED). The deterministic route-plan ETA, OSRM routing and route-aware planning are unchanged, and no model metrics were added. Evidence: `artifacts/ml/RESEARCH_CLOSURE.md`.
  - **Why.** Under the protocol frozen at `174969f`, the selected LightGBM model improved MAE by 0.8% on the previously examined Jilin benchmark, below the 5% gate. It improved by 6.8% on the fresh Yantai holdout, with tail errors better on both. The quantile model failed its gate: long-delivery coverage, and width on Yantai. LaDe is parcel delivery, so nothing transfers to food delivery without target-domain data.
  - **Gate wording note.** The "longest deliveries" subgroup is defined by the observed outcome, so conditional P90 coverage there is structurally low. The frozen gate was nevertheless kept unchanged, and future protocols should define subgroups from features known at prediction time.
- **Release candidate.** `release/final-candidate` is `ml/batch-01` plus FINAL documentation and the research-page update. Every release, AI, copilot and ML branch was already an ancestor, so there are no merge commits and no duplicated commits.
  - Two branches stay unmerged, as previously recorded: `codex/batch-06` (simulator conflict) and `infra/codex-simulator` (superseded).
  - Existing tags (`v1.0.0-rc1`, `v1.0.0-rc2`, `p3-local-baseline`), branches and worktrees are untouched.
- **Profiles.** The evaluator profile is unchanged (`EVAL_MODE=true`, every bonus flag off, `SUPPORT_PROVIDER=none`, copilot off). GroqCloud only on a separately configured demo host. The operations copilot only on a non-evaluator deployment.
- **Not claimed:** 50,000 orders/day capacity, production-grade Groq reliability, production ML ETA improvement, public deployment, or independent (Codex) verification of the AI, ML and final batches.

