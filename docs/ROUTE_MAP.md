# Route map and contract coverage (P0-01)

**Sources:** docs/EVAL_COMPATIBILITY.md §1 and design §3. The original challenge brief is **not present in this workspace**. The fixed routes, actor hook, offers shape and webhook below are copied from the frozen docs, which restate the brief. No evaluator clarifications have been received, so none are recorded.

The machine-readable contract is `api/openapi.json`, served at `/openapi.json` and `/docs`. `internal/transport/http/openapi_test.go` fails the build if the route table and the spec drift apart (in either direction) or if a brief route is missing.

| Method | Path | Fixed by brief? | Auth | Status | Ticket |
|---|---|---|---|---|---|
| POST | /api/orders | yes (Idempotency-Key) | customer | 501 FEATURE_NOT_READY after auth | P0-11 |
| POST | /api/orders/{id}/status | yes | role + ownership | 501 after auth | P0-11 |
| POST | /api/riders/{id}/location | yes | same rider | 501 after auth + ownership | P1-05 |
| POST | /api/riders/{id}/offers/{offerId}/accept | yes | same rider | 501 after auth + ownership | P1-11 |
| GET | /api/riders/{id}/offers | yes, exact `{"offers":[{"offer_id","order_id"}]}` | same rider | 501 after auth + ownership | P1-09 |
| GET | /api/orders/{id} | yes, id/status/total | owner/restaurant/rider/admin | 501 after auth | P0-11 |
| GET | /api/orders/{id}/track | yes (SSE is our choice) | customer/admin | 501 after auth | P2-04 |
| POST | /api/payments/webhook | yes, exact body + X-Signature | HMAC (no JWT) | 501 | P0-12 |
| POST | /api/support/ask | yes | customer/admin | 501 after auth | P2-07 |
| POST | /api/eval/actors | yes, exact request/response | none; only registered when EVAL_MODE=true | **implemented** | P0-07 |
| GET | /docs, /openapi.json | yes (/docs) | public | **implemented** | P0-04 |
| POST | /api/auth/login | optional | public (provisioned actors) | **implemented** | P0-06 |
| GET | /health/live, /health/ready | optional | public | **implemented** | P0-03 |

Unimplemented contract routes never report success. They authenticate, check role and (for rider routes) ownership, then return `501 FEATURE_NOT_READY` with `details.roadmap_ticket`.

## Implementation notes on unspecified details (consistent with the frozen design)

- **Actor hook counts:** an absent `riders`/`restaurants`/`customers` count means 0. `rider_capacity` is required when `riders > 0` and must be 1–10. A single call is capped at 2000/500/5000 actors. `near` is required and limited to the Redis GEO range only, with no geofence.
- **Actor hook atomicity:** PostgreSQL rows are created in one transaction with the cohort in `SEEDING`. Redis seed presence (`real_ping=0`) is written next. Only then does the cohort become `READY` and tokens are returned. On any failure, Redis entries are removed, the cohort is deleted, and the call returns `503 SEED_FAILED`. Actors in a non-READY cohort cannot authenticate, even with a validly signed token.
- **Redis key layout:** `geo:{scope}:riders`, `presence:{scope}:last_seen` and `loc:<rider_id>` (24 h retention). `scope` is `c:<cohort_uuid>` for eval cohorts.
- **Order totals in normal mode:** no trusted catalogue exists in scope, so the total must equal the sum of priced items. In eval mode, a valid supplied total is authoritative (A08).
- **OpenAPI file:** the spec is kept as `api/openapi.json` rather than the `api/openapi.yaml` named in the design layout. It is served byte-for-byte without a YAML dependency.
