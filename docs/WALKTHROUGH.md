# Walkthrough: ten questions an evaluator is likely to ask

Each answer says how the system behaves, where that is enforced, and what proves it. Paths are relative to the repository root. "SQL invariant Ixx" refers to `tests/sql/p0_invariants.sql`, `p1_invariants.sql` and the independent checker `cmd/invariantcheck`. Every violation count there was 0 at the release candidates (`artifacts/release/R1/gate/08-…`, `16-…`; R2: `artifacts/release/R2/gate/13-…`, `15-…` on a restored backup, `23-…`).

**The brief's three walkthrough questions** are answered in §1 ("How do you prevent double assignment?"), §3 ("What happens when a rider accepts after timeout?": a late accept commits the expiry and redispatch, then answers `409 OFFER_EXPIRED`) and §4 ("How do location writes scale?"). The other seven anticipate follow-up questions.

To watch the whole flow once:

```sh
WEBHOOK_SECRET=<secret> bash scripts/smoke.sh http://localhost:8080
```

It runs 122 checks, including one real 30-second offer expiry.

---

## 1. How is double assignment prevented?

**Short answer: the database makes it impossible, and the code never relies on luck.**

- An order is offered to a rider by **reserving a claim** on one of that rider's capacity slots, inside one transaction that also creates the offer.
- Partial unique indexes in `migrations/0004_dispatch.sql` give the hard guarantee:
  - `uq_live_order_claim` allows at most one RESERVED/ASSIGNED claim per order;
  - `uq_pending_order_offer` allows at most one PENDING offer per order;
  - `uq_claim_offer` allows exactly one claim per offer.
- Assignment happens when the rider accepts the exact offer id. The accept takes the locks, revalidates the offer, the claim and the order, and moves claim RESERVED → ASSIGNED and offer PENDING → ACCEPTED together. A second rider's accept for the same order finds no PENDING offer of theirs (404/409).
- Every path takes locks in one order: **orders (sorted) → riders (sorted) → slots (sorted) → offer/claim → route plan**. No other order is locked after a rider row. So there are no deadlock cycles, and every check runs on locked rows. No network call is made under business locks.
- Dispatch never runs inside the HTTP READY request. READY commits a durable job, and the worker dispatches with leased, fenced jobs (generation numbers), so a duplicate or retried job cannot create a second offer.

**Proof:**
- `tests/integration/dispatch_concurrency_test.go`: `TestConcurrentDispatchJobsSameOrder`, `TestOrdersCompeteForRiderCapacity`, `TestWorkerCrash*`.
- `assignment_concurrency_test.go`: 100 concurrent accepts of one offer; old offer versus new offer.
- These run under `-race`, ×5 for the critical set.
- SQL invariants I03, I05, I06 = 0.
- Simulator runs: 0 double assignments.

## 2. How is rider capacity enforced?

- Each rider has **explicit slot rows** `rider_slots(rider_id, slot_no)`, exactly 1..capacity (SQL invariant I04). A claim names a specific slot (`slot_claims.rider_id, slot_no`, with a foreign key to `rider_slots`).
- `uq_live_slot_claim` allows at most one live claim per physical slot. So a rider can never hold more live claims than slots. There is no `assigned_count` column that could drift.
- **Pickup keeps the slot.** Only delivery, or a release before pickup (cancel, expiry, decline, revoke), frees it. Each release frees that exact claim and commits a durable wake event in the same transaction, which lets the oldest waiting order nearby take the slot.

**Proof:**
- `TestConcurrentReservationsLastFreeSlot`, `TestPickupKeepsCapacityUntilDelivery`, `TestBatchingThirdOrderCannotExceedCapacity`.
- Saturation scenario C: 300 orders on 100 riders × 2 slots gave 198–200 live claims, 0 over capacity, and the rest queued (`docs/P3_RESULTS.md`).

## 3. How do offers expire, and what happens when a rider accepts after the timeout?

- An offer lives **30 s** (`OFFER_TTL_SECONDS`, fixed by contract; startup rejects other values).
- **Accept** reads the database clock (`clock_timestamp()`) once all locks are held. It succeeds only if that time is **strictly before** `expires_at`; at equality the offer is expired. A DB `CHECK (accepted_at < expires_at)` backs this up.
- A **late accept** does not just fail. It commits the expiry (offer EXPIRED, claim released, new dispatch generation, durable job), then answers `409 OFFER_EXPIRED`. An old offer can never come back to life.
- Expiry does not depend on anyone calling accept. A durable `EXPIRE_OFFER` job fires at the deadline, and a reconciler every 10 s expires any overdue offer it finds. The order is redispatched, and riders who already had a chance are tried after untried ones.

**Proof:**
- `TestAcceptAfterDeadlineExpiresAndRedispatches`, `TestAcceptVersusExpiry*`, `TestOfferExpiryRedispatches`.
- The smoke waits out one real 30 s deadline.
- SQL I07 (no offer accepted at or after its deadline) = 0.

## 4. How do location writes scale?

- **A ping writes only to Redis:** a GEO position, a heartbeat and the freshness of the position fix. **No ping writes to PostgreSQL** (`TestStationaryPingsKeepOnlineWithoutSQLWrites`).
- The API is stateless, so it scales horizontally. Redis runs with `noeviction`, so presence data is never silently dropped.
- Dispatch queries Redis GEO by radius (2 → 5 → 10 km), scoped to the cohort, then reserves in PostgreSQL.
- **Measured** on one workstation: **250 pings/s sustained**, p95 134 ms, p99 377 ms, 0 errors (`docs/P3_RESULTS.md`). 1k/s was **not** reached in that shared environment and is not claimed. The next step would be more API replicas and a Redis sized for the fleet.

## 5. How are offline riders handled?

- **Online** means a heartbeat under **60 s** old. **Dispatchable** means online *and* a trustworthy position fix under 55 s old. A rider with no Redis data is **UNKNOWN**: never treated as offline, and not offered orders.
- **Before pickup,** a rider who is *known* to be offline for longer than the grace period (default **600 s**) loses the assignment. The exact claim is released and the order is redispatched to someone else, never back to the same rider for that order.
- Missing data (`UNKNOWN`, for example after a Redis flush) **never** triggers a revoke. **After pickup nothing is revoked:** the food is with the rider.
- After a Redis flush, strict-session pings must rotate their session (`401 SESSION_RECOVERY_REQUIRED`). An old sequence can never be replayed, and an old JWT never seeds new state.

**Proof:**
- `TestOfflineRevokeBeforePickup`, `TestOfflineRevokeNeverWithoutKnownStaleEvidence`, `TestRedisFlushAndRecovery`, `TestRotateHydrateInterleaving`.
- SQL I15 (no revoke at or after pickup; no reoffer to a revoked rider) = 0.

## 6. How do live ETA and SSE recovery work?

- `GET /api/orders/{id}/track` is Server-Sent Events, authorized from the bearer header. A token in the URL is refused.
- **Frames:**
  1. The first frame is the canonical `order_status` snapshot. Its `id` is the order's public version, and versions have no gaps (I11).
  2. Then `rider_location` and `eta_update` (no id; sent only when they change, coalesced to 1 s), `tracking_stale`, and a keepalive every 15 s.
- **ETA** is deterministic. It walks every remaining stop of the rider's route plan: distance × road factor at the configured speed, or optional self-hosted OSRM legs, plus service times. With no reliable recent position the ETA is `null` with a reason. It is never guessed.
- **Recovery:** the client reconnects with `Last-Event-ID`. The server replays exactly the visible events after that id, up to the current version, then sends a fresh canonical snapshot. Missed status changes are never lost, and a stale view is corrected by the snapshot.
- **Privacy:** a rider position is sent only for the order's *current* assignment. It is rechecked on every update, so a replaced or revoked rider's position never leaks.

**Proof:**
- `TestTrack*` (lifecycle, replay, authorization, revoked rider, Redis outage, bounds and token expiry).
- R1 reconnect through Caddy: disconnect at version 3, three changes, reconnect. The replay was `4 5 6`, then the snapshot at 6. 401 without a token, 404 for a foreign customer (`artifacts/release/R1/gate/09-sse-reconnect-profile-A.txt`).

## 7. How are payment replays prevented?

- `POST /api/payments/webhook` first verifies `X-Signature: t=<unix>,v1=<hex HMAC-SHA256(secret, "<t>.<raw body>")>` over the **raw bytes**, then freshness: at most 300 s old and 30 s in the future. Forged or stale requests get `401` before anything else happens.
- Each event id is processed once:
  - a fresh duplicate gets `200 "duplicate":true` with no effect;
  - the same id with different content gets `409`;
  - a wrong amount is rejected and audited, and does not consume the id.
- **Money cannot double-count:** at most one applied receipt per order (`uq_applied_receipt`). Every other valid payment is an extra receipt that the worker refunds exactly once, through a durable job (mock ledger; no real money). A payment arriving after cancellation is refunded, and the order stays cancelled.
- **The demo payment route** (profile B only) signs a fixed event id `evt_demo_<order>` for the caller's own order at the stored total, inside the server. A repeat is a duplicate. It is not a signing oracle (`artifacts/release/R1/demo-payment-review.md`).

**Proof:**
- `TestWebhookSignatureAndFreshness`, `TestWebhookDedupConflictAndAmountCorrection`, `TestConcurrentDuplicateWebhooks`, `TestDistinctPaymentsAndRefunds`.
- SQL I09 and I18 = 0.

## 8. How is the AI support grounded?

- The server **resolves and authorizes the order first**, from the caller's identity. The read-only tools are bound to that order and cannot reach another (cross-order request: `404`).
- **Tools** read real state: the order, its events, dispatch attempts and skip reasons, the assignment and the ETA. The answer is built from tool results by fixed templates, and states what is known **as of** a timestamp. The response includes `evidence` and `tool_calls`.
- **False premises** are rejected ("I have no information about any accident and cannot confirm one."). Traffic, weather or accidents are never invented. Ambiguous requests get a clarifying answer.
- **Delay classification for operations.** Every reason is a typed code (`NO_ELIGIBLE_RIDER`, `OFFER_TIMEOUT`, `RIDER_OFFLINE`, `PAYMENT_PENDING`, …) emitted only when a recorded fact supports it, with that fact and its time (`delay.reasons[].evidence`, `observed_at`). Admins see the counts per reason in `GET /api/admin/overview` (`delay.counts`).
- **Optional model provider.** `SUPPORT_PROVIDER=anthropic` (model `SUPPORT_MODEL`, default `claude-opus-5-5`) may only choose read-only tools and a closed-enum *intent*; it never writes customer text, and the facts still come from the tools. Any provider failure falls back to the deterministic path, and `mode` reports which path answered (`deterministic_fallback` with `fallback_reason`). `SUPPORT_PROVIDER=groq` (default model `openai/gpt-oss-120b`) works the same way. A bounded live GroqCloud demonstration on synthetic orders is recorded in `artifacts/ai/final-verification/`: a clean 12-question evaluation gave 11 of 12 provider-assisted answers, and the operations copilot 2 of 2, and every failure was a labelled fallback. It is a demonstration, not a reliability claim; the evaluator profile keeps `SUPPORT_PROVIDER=none`. No experimental ML prediction is ever presented as an order fact: support and the copilot read only the deterministic ETA and recorded evidence.
- **Operations copilot** (`FEATURE_OPS_COPILOT`, admin only, off and 404 in evaluator mode): six fixed read-only tools over real metrics (dispatch, rider supply, delays, queue, surge, system health), audit-logged, no mutations (D48). The restaurant and rider copilots are optional and **deferred** (not implemented).

**Proof:**
- `TestSupportAskGroundedDeterministic`, `TestSupportWhyLateUsesRecordedDispatchEvidence`, `TestSupportProviderModeAndFallback`.
- Smoke support checks: grounded ETA, false premise, cross-order denial.
- R2 live suite through Caddy (`artifacts/release/R2/gate/support_live.sh`): current status, late explanation from a recorded no-rider dispatch attempt, four false premises, missing order, cross-customer isolation, prompt injection, read-only refusal, ambiguity. 51/51 deterministic (`09-…`), 52/52 with the provider unreachable (`12-…`, every answer `deterministic_fallback` / `PROVIDER_UNAVAILABLE`).

## 9. How are batching and surge decisions made?

Both are **off** in the evaluator profile. With them off, dispatch is strict nearest-eligible, identical to the baseline.

- **Surge-aware assignment** (`FEATURE_SURGE`):
  - A worker aggregates waiting READY orders and the free slots of dispatchable riders into H3 cells every 10 s, separately per cohort.
  - When an order is dispatched, eligible riders **within 1500 m of the nearest one** are reordered by a bounded score: distance, plus 400 m per occupied slot, plus a penalty for pulling a rider out of a surging zone, minus an idle bonus.
  - Untried riders always come first. Orders older than 90 s go strictly to the nearest rider. Prices are never touched.
  - The reservation path and every invariant are unchanged.
  - Measured locally in a simulator A/B: 261 reorders, invariants intact (`artifacts/P4/batch-08/ab/`, ADR D36).
- **Route-aware two-order batching** (`FEATURE_BATCHING`):
  - For riders within 2000 m, the worker plans the new order into the rider's current route using an exact planner over every pickup/drop-off order, or optional VROOM.
  - It prefers the smallest added route time plus half the new order's delivery time.
  - No existing order may be delayed by more than min(180 s, 20% of its remaining time) or pushed past its promise. The 90 s age guard also applies.
  - The plan is a **proposal fenced by `route_version`**. If the route changed before accept, the stops are appended in FIFO order instead.
  - Each proposal records the engine that produced it. On a timeout or error, VROOM falls back to the exact planner (seen live in R1: `fallback=timeout`).
  - Gains were measured **offline on synthetic workloads only** (ADR D38). No live improvement is claimed.

## 10. Why is there no ML ETA?

An offline residual-ETA experiment on the public LaDe parcel dataset (`artifacts/P5/batch-09/ml/README.md`) found:

- **Mean and median error improved, the tail did not.** Residual models cut MAE by 5–11% and median error by 18–26%. But p90/p95 error got **worse** and the bias grew. A customer-facing promise cares most about the tail.
- **The task does not transfer.** LaDe is parcel delivery: dozens of packages per courier, horizons of about 2–3 h. Food delivery here means capacity 2 and 10–40 min horizons. The dominant parcel signal (queue position) does not exist.
- **No in-domain training data exists.** Training on simulator deliveries would only learn the simulator.
- **Licensing:** the LaDe code repository has no licence, so none of its code was used. Only aggregate metrics are committed.

So the service keeps the **deterministic, explainable route-plan ETA** and records predicted versus actual (`eta_predictions`).

**Follow-up research, closed with no model adopted** (`artifacts/ml/RESEARCH_CLOSURE.md`, `artifacts/ml/batch-02/BENCHMARK.md`):

- **Setup.**
  - Batch 9 was reproduced exactly.
  - Leakage-free accept-time snapshots were built, along with matched deterministic baselines (historical SPEED, distance-linear, route-aware).
  - LightGBM direct, residual and P50/P90 quantile models were trained.
  - The selection rules and gates were committed **before** any result.
- **Two evaluation sets.**
  - The 7,309 Jilin test rows had been **examined before**, so their results are exploratory.
  - A fresh **Yantai** holdout (63,924 rows, a different city) was scored once.
- **Results for the selected model (LightGBM, Huber loss), versus SPEED.**
  - MAE: **0.8%** better on Jilin (95% CI of the difference −3.5 … +1.7 min; the frozen gate needs 5%), and **6.8%** better on Yantai (CI −9.9 … −7.4 min).
  - p90 and p95 error improve on both sets.
  - Calibrated P90 coverage is 0.90 and 0.89 overall. It is only 0.33 and 0.53 on the longest deliveries; that subgroup is defined by the observed outcome, which limits what it says about conditional calibration.
  - Single-task orders, the most food-like case, are the weakest subgroup. A Jilin October shift is not explained by the features.
- **Decision:** not adopted. It fails the frozen Jilin gate and the quantile gate, and parcel results do not transfer to food delivery. Future work needs real food-delivery outcomes and a new untouched holdout.
