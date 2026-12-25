# Tomato Live — Evaluator Compatibility Contract and Assumptions

**Baseline:** design_doc_v1.1.md, frozen.  
**Source:** supplied problem statement only. No complete hidden evaluator schema, fixture or deployment instructions beyond the brief were available. Distinguish fixed requirements from our compatibility assumptions. Resolve actual mismatches using official fixtures or evaluator responses and a narrow documented adapter + regression test.

## 1. Fixed external contract (do not rename)

- POST /api/orders with Idempotency-Key.
- POST /api/orders/:id/status.
- POST /api/riders/:id/location.
- POST /api/riders/:id/offers/:offerId/accept.
- GET /api/riders/:id/offers returns exact {"offers":[{"offer_id":"uuid","order_id":"uuid"}]} when pending, {"offers":[]} when none.
- GET /api/orders/:id returns JSON with id, status, total.
- GET /api/orders/:id/track SSE (our choice authorized by brief); /docs OpenAPI.
- POST /api/support/ask.
- POST /api/eval/actors exact request/response, env-gated.
- POST /api/payments/webhook exact signed body/header. Eval deployment secret whsec_aiopen_r2_test.
- Roles customer/restaurant/rider/admin JWT, legal order state transitions, 60s offline, 30s offer, async dispatch driven by durable queue, nearest eligible free rider, zero double assignment / capacity violation. Public GitHub repo created after brief unlock. No real payment transactions.

Exact actor hook:
```json
{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}
```
```json
{
  "riders":[{"id":"uuid","token":"jwt","capacity":2}],
  "restaurants":[{"id":"uuid","token":"jwt"}],
  "customers":[{"id":"uuid","token":"jwt"}]
}
```
Exact payment:
```json
{"id":"evt_123","type":"payment.succeeded","data":{"order_id":"uuid","amount":499.00}}
```
Header X-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256(secret, "<t>.<raw body>")>. HMAC over bytes exactly as transmitted; no reserialization. Signed timestamp max 300s past/30s future proposed. Forged/stale 401; fresh duplicate 200 no side effect (idempotent acknowledgment, replay rejected at effects level). Processed same ID/different content 409. Invalid amount rejection does not consume successful ID. Distinct successful mock event IDs treated as distinct receipts because no charge ID supplied.

## 2. Assumptions and compatibility policy

| # | Unspecified area | Frozen implementation assumption | Test / risk |
|---|---|---|---|
| A01 | JWT transport | Authorization: Bearer <token>; no extra header required on protected routes | Hook token works each role |
| A02 | Actor hook auth | Public only isolated EVAL_MODE=true, disabled 404 normal; no admin tokens | Exact shape/status, shared IP |
| A03 | Actor grouping | cohort_id internal per invocation, restaurant's cohort dispatch; fallback only no rider rows, genuinely pinging online across eval | Two ghost cohorts and separate provisioning |
| A04 | Actor positions | restaurant exactly near, rider deterministic 300–1500m offset, customer seeded dropoff | nearest fixture, no random restaurant bias |
| A05 | Geographic range | valid Redis GEO lat ±85.05112878, lng ±180, no eval city geofence | Delhi London negative longitude |
| A06 | Initial presence | seed online with server timestamp ages normally; real_ping separate; 60s logical offline | no ping beyond 60s excluded |
| A07 | Order fields | restaurant_id or restaurantId; total optional if derivable priced items; pickup optional hint; dropoff canonical object, aliases only documented | no evaluator body provided |
| A08 | Items / total | eval valid supplied total authoritative (could include tax/fee), log discrepancy; missing derive exact known prices, no invention | item + fee/missing total tests |
| A09 | Money units | same exact decimal unit across create total/webhook amount; numeric 499==499.00; up to 2 decimals; no heuristic rupee/paise conversion | compare amount and serialization |
| A10 | Pickup/dropoff | pickup authoritative restaurant; dropoff from valid request or seeded customer fallback; no arbitrary real-user location guessed | ETA input |
| A11 | Status body | {"status":"ACCEPTED"} canonical; eval optional new_status/newStatus aliases, normalize allowed casing, contradictory invalid | all transitions and ownership |
| A12 | Pickup/delivery fence | strict normal clients assignment_id/offer_id, eval status-only accepted for current rider; revoked rider not reoffered same order | stale pickup after revoke |
| A13 | Location body | only lat/lng necessary; optional speed/heading/sequence; legacy arrival order ignores sequence, strict epoch session optional | restart/flush |
| A14 | Accept body | empty allowed, URL exact offer ID; 200 active/delivered replay; ended 409; >=deadline 409 | deadline race |
| A15 | Webhook freshness/replay | tolerance above, fresh duplicate 2xx no effect; stale/forged 401 | if evaluator explicitly wants in-window 4xx clarify rather than break idempotency |
| A16 | Payment identity/refund | separate receipt per distinct valid event ID, one applied/order, extra/late refunds mocked; no real charge ID | net payment test |
| A17 | Cancellation/timeout | before pickup only; unpaid 15m and paid unaccepted 10m normal policies off eval by default; offline revoke known stale 600s grace | no premature test cancellation |
| A18 | Tracking payload | SSE bearer, snapshot, order_status public version, rider_location, eta_update, stale; no specified type fields beyond realtime behavior | stream smoke with curl -N |
| A19 | Support body | order_id optional, question string, unique/latest active or clarify ambiguity, answer + factual status/ETA/reasons/as_of/evidence/tool_calls | false premises and ownership |
| A20 | Offer polling & rate | exact offers list, only unexpired pending RESERVED, same rider; actor budgets accommodate 1s polls and 5s pings, shared IP generous | 100/300 simulator |
| A21 | Cancellation/idempotent HTTP | create same canonical key returns stored 201 body, status repeated returns 200 if authorized, same key diff payload 409 | evaluator may check ID not code; document |
| A22 | Capacity/load | 100*2=200 simultaneously occupied slots, 300 orders need releases/backlog | with and without delivery runs |
| A23 | Promise/ETA | configurable heuristic, stable promised_at, stop-aware second order, nullable unknown | no external routing dependency |
| A24 | Bonus flags | baseline nearest / no bonuses forced in eval; expose working bonus separately; no C# etc dependency. Batch 9: `FEATURE_BATCHING` (route-aware batching, ADR D38) defaults to `false` and must stay off for the evaluator; with it off no batching code runs and no VROOM/OSRM-table call is made | rerun flags-off M suite |
| A25 | Deployment | repo after unlock, public TLS endpoint and docs, credentials separate, isolated eval DB/Redis; verify actual URL | P0 smoke |
| A26 | Admin login | provision controlled admin via login/setup, no admin from hook; credentials not published in repo | walkthrough role |

### 2.1 Normalization details

Canonical create:
```json
{"restaurant_id":"uuid","total":499.00,"dropoff":{"lat":12.9761,"lng":77.6012},"items":[{"name":"Meal","quantity":1,"price":449.00}]}
```
Suggested eval aliases restaurantId, delivery_location/deliveryLocation for dropoff object (only if equivalent supported lat/lng; add more only when fixture needs); pickup optional object. Contradictory values reject 400. Unknown benign fields can be ignored in eval, but body length and recognized fields bounded; not carte blanche to accept malformed coordinates/missing identity or unsafe user IDs. Positive integer quantities, valid exact prices when present; compute missing total from quantity*known price + known/explicit validated fees only, never default unknown price. If total present in eval, validate positive bounded exact amount; items price difference logged as possible fees, not 422. Normal mode trusted catalogue/fees. If no amount/prices/customer dropoff available, consistent semantic error. Canonical payload hash includes normalized restaurant, authoritative pickup/dropoff, total, relevant items/contract version; equivalent alias/integer/decimal representations same semantics. Store response; do not rehash a changed server default on replay (resolve immutable seeded context or original normalized request appropriately).

Status canonical:
```json
{"status":"READY"}
```
Location canonical:
```json
{"lat":12.9718,"lng":77.5949}
```
Support canonical:
```json
{"order_id":"uuid","question":"Where is my order?"}
```
All IDs UUID strings, error one format. Restaurant ownership via token, customer ID never from untrusted body. No evaluator-required assignment token for status-only legacy; use current assignment and revoked rider exclusion. In strict normal mode fence.

## 3. Evaluator deployment checklist

- [ ] Actual public URL and /docs respond; repo creation date after unlock verified, no private creds.
- [ ] EVAL_MODE=true in isolated test environment, exact known PAYMENT_WEBHOOK_SECRET, independent secure JWT signing key.
- [ ] OFFER_TTL_SECONDS=30, RIDER_OFFLINE_SECONDS=60, OFFLINE_REVOKE_GRACE_SECONDS=600; default eval auto-cancel off.
- [ ] Redis noeviction, persistent PG volume and migrated schema; no exposed DB/Redis.
- [ ] Actor payload/response and offers JSON literal contract tested, no hidden fields required.
- [ ] 100 actors/300 orders in 120 seconds without shared-IP rate limit; capacity test with delivery releases and saturation.
- [ ] Webhook valid, fresh duplicate, stale, forged, amount mismatch/corrected; signed exact raw body.
- [ ] Order create idempotency header, state transition role/paid gate, read order id/status/total.
- [ ] SSE curl -N authorized, status and genuine location updates + ETA, reconnect.
- [ ] Support real read-only tools with evidence and delay reasons.
- [ ] Bonus flags off preserve baseline, only enable demonstrated bonuses deliberately.

## 4. Minimal smoke sequence (use actual IDs and tokens)

1. POST actor hook with 2 riders, 1 restaurant, 1 customer, near, capacity=2. Verify exact arrays.
2. Rider location pings using returned token/ID; choose distances to test nearest.
3. Customer create order with Idempotency-Key; repeat same normalized body, same order ID.
4. Restaurant ACCEPTED before payment -> conflict. Sign webhook with raw JSON timestamp, send header; resend same fresh event -> no new payment.
5. Restaurant ACCEPTED then READY. Response commits job, worker independently dispatches. Poll correct rider offers, accept exact offer. GET order READY with assignment.
6. SSE authorized customer receives snapshot and subsequent actual GPS/status. Rider PICKED_UP then DELIVERED. Repeated terminal update idempotent, slot released.
7. Create next order; expire offer using real deployed 30s, old accept 409, next candidate. Do not shorten deployed timers for smoke.
8. Support ask with order ID and no ID, false premise, result includes actual tools and evidence.
9. Run independent SQL checker and record results, not just successful HTTP.

Any mismatch: capture sanitized request/response, expected brief behavior, classify fixed vs assumption, reproduce in integration, minimally adjust adapter/config, document DECISIONS entry and test. Never remove validation/invariants merely to turn 4xx into 2xx.

## 5. Source availability and P0 implementation notes (batch 2)

- **The original challenge brief is not in this workspace.** Everything here restates the brief as captured in the frozen design. No evaluator fixtures or clarifications have been received. Exact wire details the brief may fix but this document does not (HTTP status for a replayed create, webhook acknowledgement body, unknown-restaurant status) are our documented choices below, not evaluator facts. **Request:** please supply the original brief, or the relevant excerpt, before the public evaluator deployment so these can be checked; no requirement has been invented to fill the gap.
- Replayed create: the stored `201` body byte-for-byte plus `Idempotent-Replayed: true` (A21).
- Webhook acknowledgement: `200 {"received":true,"event_id","outcome","duplicate"}`; outcomes `APPLIED`, `EXTRA_PAYMENT`, `LATE_PAYMENT_CANCELLED` (A15/A16).
- Unknown restaurant on create: `422 UNKNOWN_RESTAURANT`. Unknown order on webhook: `404 ORDER_NOT_FOUND`, audited, id not consumed.
- READY before P1: `501 DISPATCH_NOT_READY`, order unchanged, no job written. **Superseded in Batch 3 (P1-04):** READY is `200`, commits a durable `dispatch:<order>:<generation>` job in the same transaction, and dispatch runs asynchronously in the worker.
- Status aliases `new_status`/`newStatus` are accepted only in EVAL_MODE (A11). Outside EVAL_MODE unknown status-body fields are rejected.

## 6. P1 implementation notes (batch 3)

All of these are our documented choices, not evaluator facts.

- **Legacy ping preserved.** `{"lat":…,"lng":…}` with the hook's rider token is accepted in server arrival order. `lat`/`lng` must be bare JSON numbers. Optional fields: `seq` (alias `sequence`, must agree if both are given), `accuracy` (m, 0–100000), `speed_mps` (0–100), `heading` (0–360). Unknown fields are ignored.
- **Location response:** `200 {"accepted":true,"rider_id","server_time","position_quality","session_aware"}`.
- **Strict sessions are opt-in.** Strict mode starts at `POST /api/riders/{id}/session`. Evaluator riders that never call it stay on the legacy path.
- **Offers list:** exactly `{"offers":[{"offer_id","order_id"}]}`. It lists pending offers whose DB deadline has not passed, with no extra keys.
- **Eligibility:** heartbeat < 60 s and a trustworthy fix < 55 s. Fixes with accuracy > 100 m count as a heartbeat only. A rider with no Redis data is UNKNOWN and is not offered work. Seeded hook riders are fresh for the first 60 s after the hook.
- **Radius ladder:** 2/5/10 km (configurable). Eval cohorts are searched in their own GEO scope with no geofence. The zero-rider fallback reaches only riders sending real pings.
- **Offer lifetime:** exactly 30 s from DB `clock_timestamp()` at reservation. Expiry releases the exact claim and redispatches with a new generation.

## 7. P1 implementation notes (batch 4)

All of these are our documented choices, not evaluator facts.

- **Accept body is ignored.** `POST /api/riders/{id}/offers/{offerId}/accept` needs no body. The `200` response is the order view (`id`, `status`, `total`, … plus `assignment`), and the order stays `READY` until pickup.
- **Accept replays.** Same rider, active or delivered assignment: `200` with the current order. Cancelled or revoked: `409 ASSIGNMENT_ENDED`. After the DB deadline: `409 OFFER_EXPIRED`, and the expiry plus redispatch are committed before the reply.
- **Decline is an addition.** `POST /api/riders/{id}/offers/{offerId}/decline` answers `200 {"offer_id","state"}`. The evaluator never needs it; an offer it ignores expires at 30 s.
- **Status-only rider updates still work.** `{"status":"PICKED_UP"}` and `{"status":"DELIVERED"}` from the assigned rider are enough. The fence fields `assignment_id` / `offer_id` are optional and checked only when present.
- **Offline revoke.** Before pickup only, after a known heartbeat older than 600 s (`OFFLINE_REVOKE_GRACE`), checked by a 15 s worker poll that re-reads Redis per rider just before revoking. The order is redispatched, never to the revoked rider. UNKNOWN (no Redis data, or Redis down) never revokes.

## 8. Location session notes (batch 5)

- **Evaluator pings unchanged.** `{"lat","lng"}` with the hook token is accepted in arrival order; no `seq`, no session and no accuracy are needed. Pings without `accuracy` are always trustworthy.
- **Accuracy filter is configurable.** `LOCATION_MAX_ACCURACY_M` (default `100`, `off` disables it). A worse fix is a heartbeat only.
- **Sequence state is never resurrected.** The last accepted `seq` lives in the same Redis hash as the session epoch. If that hash is lost, a strict session re-hydrated from PostgreSQL answers `401 SESSION_RECOVERY_REQUIRED` until `POST /api/riders/{id}/session` issues a new epoch. Legacy (epoch 0) riders recover silently because they have no sequence state.
- **Timings.** Offline at 60 s (contract, enforced at startup); new work needs a trustworthy fix under 55 s (DECISIONS D29 §1, D31 §2). Redis UNKNOWN never revokes or reassigns (D29, D30 §6).


## 9. Tracking and support notes (batch 6)

- **`GET /api/orders/:id/track` is Server-Sent Events** (`text/event-stream`). Auth is the bearer header only; query-string tokens are 401. The order's customer and admins may stream; anyone else gets the same 404 as a missing order, and riders and restaurants are 403.
- **Frame names are our design, not the brief's.** `order_status` (snapshot first; `id` = public version), `order_event` (replay after `Last-Event-ID`), `rider_location`, `eta_update`, `tracking_stale`, `stream_end`. An evaluator that only reads `data:` lines will see JSON objects carrying `order_id` and `status` or position fields. Unknown event names can be ignored safely.
- **Assumption.** The brief requires "live tracking" without naming the frame format, so this follows design §11. If an evaluator fixture names other event types, an alias adapter is added without changing semantics.
- **ETA can be `null`.** It is null before a rider accepts, with no reliable position in the last 60 s, or when Redis is unavailable, and comes with an explicit `reason`. It is never fabricated.
- **`POST /api/support/ask`:** `{"order_id":"uuid","question":"…"}`, with `orderId` accepted as an alias (contradictory aliases are 400) and the question limited to 2000 characters.
  - A customer may omit `order_id`. Their sole active order is used, several give `resolution: "AMBIGUOUS"` with redacted choices, none gives `NONE_ACTIVE`.
  - Admins must send `order_id`.
  - The response always carries `answer`, `as_of`, `status`, `eta` (nullable), `delay_reasons`, `evidence`, `tool_calls` and `mode`.
- **No model is required.** The default `SUPPORT_PROVIDER=none` answers deterministically from the same tools (`mode: "deterministic"`). With a provider configured, a failure is labelled `deterministic_fallback` with `fallback_reason`.

## 10. Original brief received (Release R2, 2026-12-25)

- The owner supplied the original brief in R2. It confirms §1 as written: the same routes, the exact actor-hook request and response, the exact offers shape, the webhook body, `X-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256>` over `"<t>.<raw body>"`, the secret `whsec_aiopen_r2_test`, and `id`/`status`/`total` on order JSON. The §5 source limitation is resolved.
- **One mismatch, fixed (D44):** the brief does not fix hex case, so the verifier now accepts uppercase and mixed-case digests as well as lowercase.
- Everything else in §2 remains our documented choice for what the brief leaves open: the create body, status codes, money units, freshness window, SSE frame names and who sends ACCEPTED. The full audit is in `artifacts/release/R2/compliance.md`.
