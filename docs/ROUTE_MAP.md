# Route map and contract coverage (P0-01, updated P0-11/P0-12, P1 Batches 3 and 4, P2 Batch 6)

**Sources:** docs/EVAL_COMPATIBILITY.md §1 and design §3. The original challenge brief is **not present in this workspace**. The fixed routes, actor hook, offers shape and webhook below are copied from the frozen docs, which restate the brief. No evaluator clarifications have been received, so none are recorded.

The machine-readable contract is `api/openapi.json`, served at `/openapi.json` and `/docs`. `internal/transport/http/openapi_test.go` fails the build if the route table and the spec drift apart (in either direction) or if a brief route is missing.

| Method | Path | Fixed by brief? | Auth | Status | Ticket |
|---|---|---|---|---|---|
| POST | /api/orders | yes (Idempotency-Key) | customer | **implemented**: transactional create, customer-scoped key, canonical-hash replay, 409 on conflict | P0-11 |
| POST | /api/orders/{id}/status | yes | role + ownership | **implemented** (ACCEPTED with paid gate, CANCELLED before pickup + refund and claim release; READY commits status + durable dispatch job atomically, dispatch runs in the worker) | P0-11 / P1-04 |
| POST | /api/riders/{id}/location | yes | same rider | **implemented**: legacy `{lat,lng}` plus optional `seq`/`accuracy`/`speed_mps`/`heading`; Redis only | P1-05/P1-06/P1-07 |
| POST | /api/riders/{id}/offers/{offerId}/accept | yes | same rider | **implemented**: guarded accept (DB clock after locks, strictly before deadline); 200 = order view with `assignment`; idempotent replays | P1-11 |
| POST | /api/riders/{id}/offers/{offerId}/decline | no (our addition) | same rider | **implemented**: releases the exact claim, new generation + dispatch job; 200 `{offer_id,state}` | P1-12 |
| GET | /api/riders/{id}/offers | yes, exact `{"offers":[{"offer_id","order_id"}]}` | same rider | **implemented**: pending, unexpired offers by DB clock | P1-09 |
| POST | /api/riders/{id}/session | no (our addition) | same rider | **implemented**: rotates the durable session epoch, returns a session token | P1-07 |
| GET | /api/orders/{id} | yes, id/status/total | owner/restaurant/assigned rider/admin; others 404 | **implemented** | P0-11 |
| GET | /api/orders/{id}/track | yes (SSE is our choice) | customer/admin (owner; others 404, riders/restaurants 403) | **implemented**: SSE snapshot, `Last-Event-ID` replay of public versions, live location/ETA for the current assignment only, heartbeats, `stream_end` at token expiry/shutdown/authorization revocation | P2-04 |
| POST | /api/payments/webhook | yes, exact body + X-Signature | HMAC (no JWT) | **implemented**: raw-body HMAC, freshness, durable dedup, receipts, mock refunds | P0-12 |
| POST | /api/support/ask | yes | customer/admin (owner; admin must give `order_id`) | **implemented**: read-only tools, grounded deterministic answer, optional model provider with fallback; `tool_calls` + `as_of` in the answer | P2-06/07/08 |
| POST | /api/eval/actors | yes, exact request/response | none; only registered when EVAL_MODE=true | **implemented** | P0-07 |
| GET | /docs, /openapi.json | yes (/docs) | public | **implemented** | P0-04 |
| POST | /api/auth/login | optional | public (provisioned actors) | **implemented** | P0-06 |
| GET | /health/live, /health/ready | optional | public | **implemented** | P0-03 |

Every contract route is implemented as of batch 6. The route table still supports a not-implemented route (it would authenticate, check role/ownership, then answer `501 FEATURE_NOT_READY`), but none uses it, so the spec no longer carries the `NotReady` response.

## Implementation notes on unspecified details (consistent with the frozen design)

- **Actor hook counts:** an absent `riders`/`restaurants`/`customers` count means 0. `rider_capacity` is required when `riders > 0` and must be 1–10. A single call is capped at 2000/500/5000 actors. `near` is required and limited to the Redis GEO range only, with no geofence.
- **Actor hook atomicity:** PostgreSQL rows are created in one transaction with the cohort in `SEEDING`. Redis seed presence (`real_ping=0`) is written next. Only then does the cohort become `READY` and tokens are returned. On any failure, Redis entries are removed, the cohort is deleted, and the call returns `503 SEED_FAILED`. Actors in a non-READY cohort cannot authenticate, even with a validly signed token.
- **Redis key layout:** `geo:{scope}:riders`, `presence:{scope}:last_seen` and `loc:<rider_id>` (24 h retention). `scope` is `c:<cohort_uuid>` for eval cohorts.
- **Order totals in normal mode:** no trusted catalogue exists in scope, so the total must equal the sum of priced items. In eval mode, a valid supplied total is authoritative (A08).
- **OpenAPI file:** the spec is kept as `api/openapi.json` rather than the `api/openapi.yaml` named in the design layout. It is served byte-for-byte without a YAML dependency.
- **Order status codes (P0-11):** `PAYMENT_REQUIRED` 409 (accept before payment), `ORDER_TERMINAL` 409, `CANCEL_AFTER_PICKUP` 409, `ILLEGAL_TRANSITION` 409, `NO_ACTIVE_ASSIGNMENT` 409, `FORBIDDEN` 403 (role may not request that target), `NOT_FOUND` 404 (not visible), `INVALID_STATUS` 400, `DISPATCH_NOT_READY` 501 (removed in P1-04: READY is 200 and enqueues dispatch). A same-state retry by an authorized actor is 200 with no effects.
- **Unknown restaurant on create:** `422 UNKNOWN_RESTAURANT` (a body field that references nothing is a semantic error, not a missing route resource).
- **Webhook codes (P0-12):** 200 `{received,event_id,outcome,duplicate}`; 401 `INVALID_SIGNATURE` / `STALE_SIGNATURE` (checked before anything else, never audited); 409 `EVENT_ID_CONFLICT`; 404 `ORDER_NOT_FOUND`, 422 `AMOUNT_MISMATCH` / `INVALID_AMOUNT` / `UNSUPPORTED_EVENT_TYPE`, 400 malformed body — these authenticated rejections are written to `payment_rejections` and do not consume the event id; 413 above 64 KiB.
- **Create replay:** a replayed create returns the stored 201 body byte-for-byte with header `Idempotent-Replayed: true`.
- **Rider location codes (P1-05..P1-07):** 200 `{accepted,rider_id,server_time,position_quality:"good"|"poor",session_aware}`; 400 invalid body (quoted or out-of-range coordinates, `seq`/`sequence` disagreeing, bad accuracy/speed/heading); 401 `SESSION_SUPERSEDED` (older session token) / `SESSION_RECOVERY_REQUIRED` (sequence state lost with the cache; rotate) / `SESSION_REQUIRED` (pre-session token after rotation); 403 another rider; 409 `STALE_LOCATION_SAMPLE` (non-increasing `seq` in a strict session); 503 `LOCATION_UNAVAILABLE` (Redis down; fail closed).
- **Accept / decline codes (P1-11/P1-12):** accept 200 returns the order view (`id`, `status`, `total`, …, `assignment`). `404 OFFER_NOT_FOUND` (unknown or another rider's offer), `409 OFFER_EXPIRED` (DB clock at or after the deadline; the expiry and redispatch are committed first), `409 OFFER_DECLINED`, `409 ASSIGNMENT_ENDED` (accept replay after cancel/revoke, or a stale `assignment_id`/`offer_id` fence on a rider status update), `409 PAYMENT_REQUIRED`/`ILLEGAL_TRANSITION` when the order is no longer READY and paid. Decline: 200 `{"offer_id","state":"DECLINED"|"EXPIRED"}` (`EXPIRED` when it arrives at or after the deadline); decline of an accepted offer is `409 OFFER_ALREADY_ACCEPTED`.
- **Rider order visibility:** a rider sees an order only through its current assignment, or a delivered one. A revoked or cancelled rider gets `404` on GET and on status updates, with no existence leak.
- **Dispatch radius:** 2 → 5 → 10 km (`DISPATCH_RADII_KM`). The brief fixes "nearest eligible rider" but no radius; the ladder is our choice and is configurable.
