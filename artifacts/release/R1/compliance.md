# R1-02 Challenge compliance record

**Release candidate:** `release/r1` (Go tree at `26b06a3`; the RC SHA is recorded in `artifacts/release/R1/README.md`).
**Date:** 2026-12-24.

## Source limitation (read first)

**The original challenge brief is not in this workspace.** A search of the repository and the Downloads folder found no copy.

This record checks the implementation against two sources, and nothing else:

1. `docs/EVAL_COMPATIBILITY.md` §1, which restates the brief as captured in the frozen design.
2. The requirement list in the R1 instructions: M1–M7, G1, G2 and three bonuses.

No evaluator requirement has been invented to fill the gap. Three wire details may be fixed by the brief but are not fixed in §1: the replayed-create status, the webhook acknowledgement body, and the unknown-restaurant status. These are our documented choices (EVAL_COMPATIBILITY §5), not evaluator facts.

**Request to the owner:** supply the original brief, or the relevant excerpt (routes, hook shapes, payment hook, scoring), before the public evaluator deployment. Until then, checklist item A1 stays OPEN.

## Fixed evaluator contract: verified at this RC

All 11 routes are registered in `internal/transport/http/server.go` (lines 129–173). Each was exercised over HTTPS through Caddy in both profiles (`gate/07-smoke-profile-A.txt`, `gate/12-smoke-profile-B.txt`).

| Contract item (EVAL_COMPATIBILITY §1) | Observed at this RC | Evidence |
|---|---|---|
| `POST /api/orders` with `Idempotency-Key` | 201. A replay returns the stored body. A conflicting payload with the same key is rejected | smoke M2 checks; `TestCreateIdempotency`, `TestConcurrentSameKeyCreates` |
| `POST /api/orders/:id/status` | Legal transitions only, with role and ownership checks | `TestStatusTransitionsAndPaidGate`; smoke |
| `POST /api/riders/:id/location` (lat/lng only) | 200 `accepted:true`. 400 for invalid or quoted coordinates. 403 when another rider's token is used | smoke "rider location ping (legacy lat/lng)" |
| `GET /api/riders/:id/offers`, exact `{"offers":[{"offer_id","order_id"}]}` or `{"offers":[]}` | Exact keys asserted | smoke; `TestOffersPollUsesPendingIndex` |
| `POST /api/riders/:id/offers/:offerId/accept` | 200. An expired offer gets 409 `OFFER_EXPIRED` (at the deadline it is already expired). An active replay gets 200 | smoke; `TestAcceptAfterDeadlineExpiresAndRedispatches` |
| `GET /api/orders/:id` with `id`, `status`, `total` | Present. `total` is exact decimal on the wire (`150.00`, not a float) | smoke; `gate/15-bonus-live-profile-B.txt` |
| `GET /api/orders/:id/track` (SSE) | Snapshot first, strictly increasing ids, live rider locations and ETA. Last-Event-ID replay is exactly (last, version], followed by the canonical snapshot. 401 without a token, 404 for another customer, 401 for a token in the query string | smoke; `gate/09-sse-reconnect-profile-A.txt` (15/15) |
| `/docs`, `/openapi.json` | 200. Redocly: valid, 0 errors, 6 warnings (unchanged since batch 9) | smoke; `gate/04-openapi-redocly.txt` |
| `POST /api/support/ask` | Grounded answer with the recorded tool calls. False premise rejected; cross-order request 404 | smoke "support …" (8 checks) |
| `POST /api/eval/actors`: exact request; response `riders[{id,token,capacity}]`, `restaurants[{id,token}]`, `customers[{id,token}]` | 201 at 100/10/200. Exact key sets asserted. No auth header. Returns 404 unless `EVAL_MODE=true` | smoke "actor hook exact shape and counts 100/10/200" |
| `POST /api/payments/webhook`: body `{"id","type":"payment.succeeded","data":{order_id,amount}}`; header `X-Signature: t=<unix>,v1=<hex HMAC-SHA256(secret,"<t>.<raw body>")>` | Forged or stale 401. Fresh duplicate 200 with no effect. Same id with different content 409. A wrong amount is rejected without consuming the id. The evaluator profile uses the published test secret; the demo uses a private one | smoke M6 checks; `TestWebhookSignatureAndFreshness`, `TestWebhookDedupConflictAndAmountCorrection` |

**One smoke check differs behind Caddy, as designed.** `scripts/smoke.sh` expects `GET /definitely/not/here` to return the API's 404 envelope. Behind Caddy, a path outside the backend prefixes is served the web app (SPA fallback, ADR D42), so it returns 200 HTML. The API's own 404 envelope through Caddy was confirmed for unknown paths under `/api/`, `/health/` and `/track/` (`gate/07-smoke-profile-A.txt`, tail). No evaluator route is outside the backend prefixes. In batch 9 the smoke ran against the API origin, where this check passed.

## Mandatory requirements

| Req | What is implemented | Strongest evidence (this RC unless dated) | Status |
|---|---|---|---|
| **M1** Auth and roles | Bearer JWT: algorithm, issuer, audience and expiry checked. Roles customer, restaurant, rider and admin, plus per-resource ownership. Admin provisioned out of band (`migrate provision-admin`), never over HTTP | smoke (no token, forged token, wrong role, foreign customer); `TestAdminProvisionAndLogin`, `TestEvalTokensRoleAndOwnership`, `TestGetOrderAuthorization` | VERIFIED locally |
| **M2** Order state machine and idempotency | Server-side FSM with a paid gate. Idempotency keyed per customer with a canonical semantic hash. Replays return the stored response | `TestStatusTransitionsAndPaidGate`, `TestConcurrentSameKeyCreates` (100-way); SQL I01/I02 = 0 | VERIFIED locally |
| **M3** Location ingestion and offline detection | Redis GEO with no PostgreSQL write per ping. Known stale after 60 s. Missing Redis data means UNKNOWN, never offline. Automatic revoke only for a known-offline rider after the 600 s grace, before pickup | `TestStationaryPingsKeepOnlineWithoutSQLWrites`, `TestRedisFlushAndRecovery`, `TestOfflineRevokeBeforePickup`, `TestOfflineRevokeNeverWithoutKnownStaleEvidence`; I15 = 0 | VERIFIED locally |
| **M4** Safe asynchronous dispatch | READY commits a durable job; the worker dispatches. Explicit capacity slots, partial unique indexes and the universal lock order. 30 s offers with expiry checked by the DB clock | Critical concurrency set ×5 (batch 9, `artifacts/P5/batch-09/gate/05-concurrency-x5.txt`); this RC: host integration plus an isolated rerun, full race (`gate/17-race-full.txt`); SQL I03–I08 = 0 in both profiles | VERIFIED locally |
| **M5** Live tracking and ETA | Authenticated SSE with a canonical snapshot, Last-Event-ID replay, rider locations only for the current assignment, stop-aware ETA, explicit unknown/stale states | smoke SSE checks; `gate/09-sse-reconnect-profile-A.txt`; `TestTrack*` | VERIFIED locally |
| **M6** Signed payment webhook | Raw-body HMAC and freshness checked first. Dedup by event id. One applied receipt per order; extra and late payments refunded (mocked) | smoke M6; `TestDistinctPaymentsAndRefunds`, `TestConcurrentDuplicateWebhooks`; SQL I09/I18 = 0 | VERIFIED locally |
| **M7** Grounded AI support | Read-only tools bound to the caller and the order. Answers built from recorded evidence, with as-of times and the tool-call list. False premise and ambiguity handled. Deterministic mode by default; an optional provider (`SUPPORT_PROVIDER`) falls back to it | smoke support checks; `TestSupportAskGroundedDeterministic`, `TestSupportWhyLateUsesRecordedDispatchEvidence`, `TestSupportProviderModeAndFallback`. **No live model call has been made** (no key provisioned) | VERIFIED locally (deterministic mode) |

## Good-to-have

| Req | Evidence | Status |
|---|---|---|
| **G1** Dispatch race integration tests | Real PostgreSQL and Redis, barrier-driven races (`TestConcurrentReservationsLastFreeSlot`, `TestOrdersCompeteForRiderCapacity`, `TestConcurrentOldAndNewOfferAccepts`, `TestWorkerCrash*`, …). Run with `-race -count=5` (batch 9). This RC: full race in a container (`gate/17-race-full.txt`). Mutation and negative controls: `artifacts/P5/batch-09/gate/06-negative-control.txt` | VERIFIED locally |
| **G2** Rider and order simulator | `cmd/simulator` with moving riders pinging every 5 s; accept, decline, ignore and offline behaviour. Measured (batch 7, one workstation): A 200/200 delivered; B 300/300 delivered in 120 s; C saturation 300 orders on 200 slots with 0 over capacity and 0 invariant violations (`docs/P3_RESULTS.md`) | VERIFIED locally. Not run against a public URL |

## Bonuses

All bonuses are off in profile A. In profile B they were exercised live through Caddy on 2026-12-24.

| Bonus | Profile B evidence (this RC) | Earlier measurement |
|---|---|---|
| Rate limiting (Redis GCRA, per actor, per category) | Burst of 60 offer polls → 22 × 200, 38 × 429. Every 429 has `Retry-After` and the `RATE_LIMITED` envelope. The bucket refills. The evaluator hook is unaffected (`gate/15-bonus-live-profile-B.txt`). Demo payments ride the `order_status` budget | `TestRateLimit*`, `TestSharedEvaluatorIPIsNotRateLimited`; P4 A/B (batch 8) |
| Surge-aware assignment | The policy ran on every offer with fresh zones; results `unchanged` or `single_candidate` in these small scenarios. The worker's surge aggregation is running (`gate/14-bonus-evidence-profile-B.txt`). **No reordering was triggered in the R1 rehearsal** | `TestSurgeOnPrefersIdleRiderAndKeepsInvariants`; batch-8 A/B: 261 reorders measured (`artifacts/P4/batch-08/ab/`) |
| Route-aware two-order batching | `batching_demo.sh` passes 18/18 twice. Route proposals: one with `exact` (VROOM exceeded the 250 ms budget on this loaded host, so the exact planner answered and the fallback is recorded), and one with `vroom` and no fallback after `BATCHING_SOLVER_TIMEOUT_MS=1500` (`gate/13`, `gate/14`) | `TestBatching*`; offline benchmark (batch 9). Not every batched route is VROOM-generated: the planner records which engine produced each one |

## Gaps and disclosures

- No public deployment exists, so no public smoke, public simulator run or public bonus demonstration has been done.
- The original brief is absent (see the top of this record).
- The support provider path has no live model call.
- `cmd/invariantcheck` leaves I12, I14 and I16 PENDING (Redis/stream or API-only); they are covered by integration tests.
- The full-suite host integration run had four timing-sensitive failures on a loaded host. All four use 700 ms test-only offer TTLs or hit a statement timeout. An isolated ×3 rerun passed 12/12 (`gate/05-…`, `gate/05b-…`). The deployed TTLs are 30 s and 60 s; short test TTLs are never deployed.
