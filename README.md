# Tomato Live

Tomato Live is a food-delivery dispatch and live-tracking backend: a Go modular monolith with **PostgreSQL as the transactional authority** and Redis for live location and presence. It implements the challenge API: authentication, the order state machine, idempotent ordering, the signed payment webhook, asynchronous rider dispatch with 30-second offers, offline detection, live SSE tracking with ETA, and grounded AI support. It also includes three optional bonuses (rate limiting, surge-aware assignment, route-aware two-order batching), a moving rider/order simulator and an optional web app.

> **Status: release `v1.1.0`, published at [github.com/kumarabhik/tomato-live](https://github.com/kumarabhik/tomato-live) and deployed (see [Live deployment](#live-deployment)).** The application is identical to the locally verified final candidate `v1.1.0-rc1`; `v1.1.0` adds the MIT licence, the public smoke harness and publication hygiene (`artifacts/release/FINAL-09/README.md`). CI runs on GitHub Actions for every push. It adds GroqCloud-assisted support, the operations copilot and the closed LaDe ML research to R2 (`artifacts/release/final-candidate/README.md`). Every mandatory requirement (M1–M7), both good-to-haves (G1, G2) and the three bonuses are implemented and verified on one workstation (`artifacts/release/R1/`, `artifacts/release/R2/`). The release was audited against the original challenge brief, with literal brief payloads checked live (`artifacts/release/R2/compliance.md`). That audit found and fixed one incompatibility: webhook signature hex case (D44). The public deployment passed a bounded check on 2026-12-27, with one recorded failure (`artifacts/release/PUBLIC/README.md`); no public load test was run.

**Contents:** [Architecture](#architecture) · [Quick start](#quick-start) · [Test logins](#test-logins) · [Feature status](#feature-status) · [API](#api-documentation) · [Auth](#authentication-and-roles) · [Evaluator hook](#evaluator-actor-hook-eval_modetrue-only) · [Payment webhook](#orders-and-the-signed-payment-webhook) · [Order lifecycle](#order-lifecycle) · [Dispatch](#dispatch-and-concurrency) · [Offline detection](#location-and-offline-detection) · [SSE and ETA](#live-tracking-sse-eta-and-ai-support) · [Bonuses](#optional-bonus-features-all-off-by-default) · [Simulator and performance](#simulator-and-measured-performance) · [Web app](#web-app-and-screenshots) · [Demo](#demo-instructions) · [OSS](#open-source-components-and-acknowledgements) · [AI usage log](#ai-usage-log) · [Limitations](#known-limitations) · [Walkthrough](docs/WALKTHROUGH.md)

## Architecture

```
                 HTTPS (80/443, the only published ports)
 evaluator / browser ──► Caddy ──┬─► /api/*, /health/*, /docs, /openapi.json, /track*  ──► api (tomato api, stateless, N replicas)
                                 └─► everything else: optional web app (static files, SPA fallback)
                                                                   │            │
                         internal network only (no route to the internet)       │
                                                                   ▼            ▼
   worker (tomato worker) ◄── durable leased jobs ──►  PostgreSQL 17   ◄───►  Redis 7 (noeviction)
   dispatch, 30 s expiry, wakes, refunds,               authority: orders,      live GEO positions, presence,
   outbox relay, reconciler, surge aggregation           capacity slots, claims, sessions' sequence state,
                                                         offers, receipts, jobs, rate-limit buckets, surge snapshot
   optional (profile B only): VROOM solver · OSRM routing · Prometheus      events/outbox
```

- **One binary, three roles:** `tomato api`, `tomato worker`, `tomato migrate`. Handlers stay thin; the application layer owns each transaction; the domain is pure; adapters talk to infrastructure.
- **Correctness lives in PostgreSQL:**
  - explicit per-rider capacity **slots**, with partial unique indexes (one live claim per order, one per physical slot);
  - one universal lock order;
  - offer deadlines checked against the DB clock;
  - durable jobs with lease tokens and generation fences.
- **Redis only holds what can be rebuilt.** If it is lost, locations become UNKNOWN; nothing is treated as offline because data is missing.
- **Two release profiles:** A, the mandatory evaluator profile with every bonus off; B, the full demo. Details: [docs/RELEASE_PROFILES.md](docs/RELEASE_PROFILES.md). Module boundaries: [SYSTEM.md](SYSTEM.md). Design: [docs/design_doc_v1.1.md](docs/design_doc_v1.1.md).
- **Diagrams, data model and trade-offs:** [ARCHITECTURE.md](ARCHITECTURE.md).

## Live deployment

| What | URL |
|---|---|
| Web app | https://tomato-live-weld-ten.vercel.app |
| API base URL (use this for automated evaluation) | https://devoted-generosity-production-e9f378e2.up.railway.app |
| API docs | https://devoted-generosity-production-e9f378e2.up.railway.app/docs |
| OpenAPI | https://devoted-generosity-production-e9f378e2.up.railway.app/openapi.json |
| Evaluator actor hook | `POST https://devoted-generosity-production-e9f378e2.up.railway.app/api/eval/actors` |

The web app is on Vercel and forwards API paths to Railway (API, worker, Redis; PostgreSQL on Supabase). It runs the evaluator profile: every bonus, demo payments and the LLM provider are off, so the web app's **Pay** button cannot complete a payment there; pay through the signed webhook. Use synthetic data only. Evidence: `artifacts/release/PUBLIC/README.md`.

## Quick start

Requirements: Docker with Compose v2. Go 1.26.3 is needed only to run the tests.

```sh
cp deploy/.env.example deploy/.env      # then replace every value (set EVAL_MODE=true to use the evaluator hook)
docker compose -f deploy/compose.yaml --env-file deploy/.env up -d --build --wait
curl -s localhost:8080/health/ready     # {"status":"ok",...}
open http://localhost:8080/docs         # Swagger UI over /openapi.json
WEBHOOK_SECRET=<PAYMENT_WEBHOOK_SECRET from deploy/.env> bash scripts/smoke.sh http://localhost:8080   # M1–M7 end to end
```

Environment templates: `deploy/.env.example` (development), `deploy/prod.env.example` (evaluator profile A) and `deploy/demo.env.example` (demo profile B) for Compose. The root [`.env.example`](.env.example) lists every variable for running the binary directly or on a host that injects env vars. All of them contain placeholders only.

The development stack runs `postgres`, `redis`, a one-shot `migrate`, `api` and `worker`. The PostgreSQL and Redis ports bind to `127.0.0.1` only. The production-shaped stack (Caddy, TLS, the internal network) is `deploy/compose.prod.yaml`; see [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

## Test logins

There are **no shared passwords in this repository**, and none are needed to test it:

| Who | How to get a login | Where |
|---|---|---|
| Customer, restaurant, rider (evaluator) | `POST /api/eval/actors` returns real JWTs for a fresh, isolated cohort. Needs `EVAL_MODE=true`; no auth header. | [Evaluator hook](#evaluator-actor-hook-eval_modetrue-only) |
| Customer, kitchen, rider (web app) | `/demo` or `/showcase` → "Create demo city": the page calls the same hook and signs in with the tokens it returns. Each tab keeps its token in `sessionStorage` only. | [Web app](#web-app-and-screenshots) |
| Operator (admin) | Created out of band by whoever runs the deployment: `tomato provision-admin --username <name>` with `ADMIN_PASSWORD` (12+ chars). Sign in at `/login` or `POST /api/auth/login`. The hook never creates admins. | [Admin](#admin-operator-provisioned-never-via-http) |

On a hosted evaluator deployment, the operator account's credentials are given to reviewers privately, never committed. Every account is synthetic; use synthetic orders only.

## Feature status

Status means what was actually executed. **Verified locally** = automated tests and live runs on one workstation (evidence linked). Nothing is verified on public hosting yet.

| Area | Requirement | Status | Evidence |
|---|---|---|---|
| M1 | JWT auth for customer, restaurant, rider, admin; validation; one error format | Verified locally | `artifacts/release/R2/compliance.md` |
| M2 | Order lifecycle PLACED → … → DELIVERED, cancellation rules, idempotent create | Verified locally | `scripts/smoke.sh`, integration suite |
| M3 | High-frequency location pings; 60 s silence ⇒ offline | Verified locally | integration suite, [docs/RECOVERY_MATRIX.md](docs/RECOVERY_MATRIX.md) |
| M4 | Nearest rider within radius, 30 s offer, never two riders, never over capacity | Verified locally | race suite ×5, SQL invariants, simulator saturation |
| M5 | Live tracking over SSE: status, location, updating ETA | Verified locally | SSE tests, `scripts/smoke.sh` |
| M6 | Signed mock payment webhook, idempotent; accept only after payment | Verified locally | brief conformance 68/68, webhook tests |
| M7 | `POST /api/support/ask` grounded in tool calls; delay classification | Verified locally (deterministic + fallback paths) | `artifacts/release/R2/gate/`, support 51/51 |
| G1 | Integration tests for dispatch races | Verified locally; runs in GitHub Actions on every push | `.github/workflows/ci.yml` |
| G2 | Simulator: 100 moving riders, 200 orders | Verified locally (200/200 delivered) | [docs/P3_RESULTS.md](docs/P3_RESULTS.md) |
| Bonus | Rate limiting (`FEATURE_RATE_LIMIT`) | Implemented, off by default; verified locally | ADR D35, `artifacts/release/R1/gate/` |
| Bonus | Surge heatmap and surge-aware ordering (`FEATURE_SURGE*`) | Implemented, off by default; simulator A/B only | ADR D36 |
| Bonus | Route-aware two-order batching (`FEATURE_BATCHING`, optional VROOM) | Implemented, off by default; offline benchmark only, no live gain claimed | ADR D38 |
| Optional | Web app (customer, kitchen, rider, operations, showcase) | Implemented; vitest + Playwright (flags off and on) | [FRONTEND_COVERAGE.md](FRONTEND_COVERAGE.md) |
| Optional | LLM-assisted support (GroqCloud / Anthropic) | Implemented, off by default; bounded live demo (11/12) | `artifacts/ai/final-verification/` |
| Optional | Operations copilot | Implemented, admin-only, never on in `EVAL_MODE` | ADR D48 |
| Optional | Restaurant and rider copilots | **Not implemented** (deferred) | |
| Research | ML ETA (LaDe) | **Closed, no model adopted**; ETA is deterministic | `artifacts/ml/RESEARCH_CLOSURE.md` |
| Release | Public repository + CI | Done: GitHub Actions green on `main` | [Actions](https://github.com/kumarabhik/tomato-live/actions) |
| Release | Public deployment and public smoke | **Not done yet** | [docs/VERCEL_DEPLOYMENT.md](docs/VERCEL_DEPLOYMENT.md), [docs/DEPLOY_RUNBOOK.md](docs/DEPLOY_RUNBOOK.md) |

## API documentation

- **Interactive:** `/docs` (Swagger UI, pinned with Subresource Integrity; falls back to a same-origin listing). **Machine-readable:** `/openapi.json` (Redocly: valid, 0 errors). Route-by-route notes: [docs/ROUTE_MAP.md](docs/ROUTE_MAP.md).
- **Fixed evaluator contract** (exact paths, never renamed):

| Method and path | Who | Notes |
|---|---|---|
| `POST /api/orders` | customer | `Idempotency-Key` header required |
| `GET /api/orders/{id}` | parties to the order (ownership enforced) | always includes `id`, `status`, `total` |
| `POST /api/orders/{id}/status` | role-dependent | `{"status":"ACCEPTED"}` etc.; legal transitions only |
| `GET /api/orders/{id}/track` | owner, admin | Server-Sent Events; bearer header only |
| `POST /api/riders/{id}/location` | that rider | `{"lat":…,"lng":…}` |
| `GET /api/riders/{id}/offers` | that rider | exactly `{"offers":[{"offer_id","order_id"}]}` |
| `POST /api/riders/{id}/offers/{offerId}/accept` | that rider | no body |
| `POST /api/support/ask` | the order's customer | grounded answer with tool calls |
| `POST /api/payments/webhook` | payment provider | `X-Signature` HMAC; no bearer |
| `POST /api/eval/actors` | evaluator | only with `EVAL_MODE=true`; no auth header |
| `GET /docs`, `GET /openapi.json` | anyone | |

## Authentication and roles

- **Tokens.** `Authorization: Bearer <JWT>` (HS256). Algorithm, issuer, audience, expiry and role are verified, and every resource checks ownership: a foreign order looks the same as a missing one (404). The signing key is independent of the webhook secret.
- **Roles.** `customer`, `restaurant`, `rider` and `admin`. Evaluator actors get their tokens from the hook. Operators sign in at `POST /api/auth/login`.
- **Admin accounts** are provisioned only out of band (see [Admin](#admin-operator-provisioned-never-via-http)). The hook never creates admins.
- **The web app** never bypasses this. Its role screens call the same API with the same tokens, and tokens never appear in URLs.

## Evaluator actor hook (EVAL_MODE=true only)

```sh
curl -s -X POST localhost:8080/api/eval/actors -H 'Content-Type: application/json' \
  -d '{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}'
```

With `EVAL_MODE=false` (the default), this path returns `404 NOT_FOUND`. The evaluator webhook secret `whsec_aiopen_r2_test` is refused unless `EVAL_MODE=true`.

## Orders and the signed payment webhook

Use tokens returned by the hook (or `/api/auth/login`). Money is an exact decimal JSON number in one opaque unit (`499`, `499.0` and `499.00` are equal; at most 2 decimals; quoted numbers are rejected).

```sh
# create (Idempotency-Key required; same key + same canonical body replays the original 201)
curl -s -X POST localhost:8080/api/orders -H "Authorization: Bearer $CUSTOMER" -H 'Idempotency-Key: k-1' \
  -H 'Content-Type: application/json' \
  -d '{"restaurant_id":"'$RESTAURANT_ID'","total":499.00,"dropoff":{"lat":12.9761,"lng":77.6012},"items":[{"name":"Meal","quantity":1,"price":499.00}]}'

# signed mock payment: X-Signature t=<unix>,v1=hex(HMAC-SHA256(secret, "<t>.<raw body>")); hex digits in either case
BODY='{"id":"evt_1","type":"payment.succeeded","data":{"order_id":"'$ORDER_ID'","amount":499.00}}'
TS=$(date +%s); SIG=$(printf '%s.%s' "$TS" "$BODY" | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | sed 's/^.*= *//')
curl -s -X POST localhost:8080/api/payments/webhook -H "X-Signature: t=$TS,v1=$SIG" --data-binary "$BODY"

# restaurant accepts (409 PAYMENT_REQUIRED before payment); customer/restaurant/admin may cancel before pickup
curl -s -X POST localhost:8080/api/orders/$ORDER_ID/status -H "Authorization: Bearer $RESTAURANT" -d '{"status":"ACCEPTED"}'
curl -s localhost:8080/api/orders/$ORDER_ID -H "Authorization: Bearer $CUSTOMER"
```

A fresh redelivery of a processed event is `200` with `"duplicate":true` and no effect. Forged or stale signatures are `401`. The same id with different content is `409`. A wrong amount is `422`, audited, and does not consume the id. Each distinct valid event id is one mock receipt. Only one is applied per order; every other one (and the applied one, on a paid cancellation) is refunded once by the worker. Refunds go through a mock provider ledger: no real money moves.

## Order lifecycle

```
            pay (webhook)          restaurant           restaurant         assigned rider        assigned rider
 PLACED ──────────────────► PLACED ──────────► ACCEPTED ──────────► READY ──────────────► PICKED_UP ──────────────► DELIVERED
 payment PENDING            payment PAID                              │  (worker dispatches asynchronously;
                                                                      │   offer → accept = assignment)
   └─────────── cancel (customer / restaurant / admin), only before pickup ──────────► CANCELLED  (+ refund of every receipt)
```

- **Paid gate:** ACCEPTED needs an applied payment (`409 PAYMENT_REQUIRED` before it). Lifecycle `status` and `payment_status` are separate fields.
- **Who moves what:** only the restaurant marks ACCEPTED and READY. Only the currently assigned rider marks PICKED_UP and DELIVERED. Nothing is cancelled after pickup.
- **Replays:** every transition is idempotent for the same actor (a repeated terminal update returns 200 with no effect). Illegal transitions return 409.
- **Versions:** every visible change increments the order's public `version`. That is the SSE event id, with no gaps (SQL invariant I11).

## Dispatch and concurrency

Marking an order `READY` commits the status change and a durable dispatch job in one transaction. The request does no dispatch work. A worker then reserves one capacity slot of the nearest eligible rider and creates a 30-second offer. Radii grow 2 km → 5 km → 10 km. If the offer expires, the slot is released and the order is redispatched, trying other riders first. Every capacity release (delivery, cancellation, expiry, decline, revocation) commits a durable wake event; the worker uses it to schedule the oldest waiting order within that rider's radius and cohort right away, and a rider reconnecting with a free slot triggers one coalesced hint. A short polling retry (≤ 2 s) remains the backstop, and a reconciler every 10 s restores missing jobs, expiry, wakes and refunds and expires overdue offers. Pickup never frees a slot; only delivery (or a release before pickup) does.

```sh
# legacy ping (evaluator shape): lat/lng are bare JSON numbers; extra fields optional
curl -s -X POST localhost:8080/api/riders/$RIDER_ID/location -H "Authorization: Bearer $RIDER" \
  -H 'Content-Type: application/json' -d '{"lat":12.9611,"lng":77.6387}'
# -> {"accepted":true,"rider_id":"…","server_time":"…","position_quality":"good","session_aware":false}

# exact offers shape, pending and unexpired offers only
curl -s localhost:8080/api/riders/$RIDER_ID/offers -H "Authorization: Bearer $RIDER"
# -> {"offers":[{"offer_id":"…","order_id":"…"}]}

# optional strict session: rotate, then send pings with the new token and an increasing seq
curl -s -X POST localhost:8080/api/riders/$RIDER_ID/session -H "Authorization: Bearer $RIDER"
# -> {"token":"…","token_type":"Bearer","session_epoch":1,"expires_at":"…"}
curl -s -X POST localhost:8080/api/riders/$RIDER_ID/location -H "Authorization: Bearer $SESSION_TOKEN" \
  -d '{"lat":12.9611,"lng":77.6387,"seq":1,"accuracy":8}'

# accept the exact offer (no body needed); the response is the order with its assignment
curl -s -X POST localhost:8080/api/riders/$RIDER_ID/offers/$OFFER_ID/accept -H "Authorization: Bearer $RIDER"
# -> {"id":"…","status":"READY","total":"…",…,"assignment":{"assignment_id":"…","offer_id":"…","rider_id":"…","assigned_at":"…","active":true}}
# optional: decline instead (our addition; the brief does not define it)
curl -s -X POST localhost:8080/api/riders/$RIDER_ID/offers/$OFFER_ID/decline -H "Authorization: Bearer $RIDER"
# -> {"offer_id":"…","state":"DECLINED"}
# the assigned rider picks up and delivers
curl -s -X POST localhost:8080/api/orders/$ORDER_ID/status -H "Authorization: Bearer $RIDER" -d '{"status":"PICKED_UP"}'
curl -s -X POST localhost:8080/api/orders/$ORDER_ID/status -H "Authorization: Bearer $RIDER" -d '{"status":"DELIVERED"}'
```

- **Accept.** The DB clock is read once, after all row locks, and the offer must still be strictly before its deadline (equal counts as expired). A late accept commits the expiry and the redispatch, then answers `409 OFFER_EXPIRED`. Replays: the same rider on an active or delivered assignment gets `200`; on a cancelled or revoked one `409 ASSIGNMENT_ENDED`; a declined offer `409 OFFER_DECLINED`; another rider's offer `404 OFFER_NOT_FOUND`.
- **Pickup and delivery.** Only the currently assigned rider may move the order to `PICKED_UP` and `DELIVERED`. Delivery releases that exact capacity slot. A rider may send the optional fence `assignment_id` / `offer_id` in the status body; a stale one is `409 ASSIGNMENT_ENDED`.
- **Offline revoke.** Before pickup, a rider known to be offline for longer than `OFFLINE_REVOKE_GRACE` (default 600 s) loses the assignment and the order is redispatched to someone else. Missing Redis data (`UNKNOWN`) never revokes, and nothing is revoked after pickup.

**How double assignment and over-capacity are prevented.** The full argument is in [docs/WALKTHROUGH.md](docs/WALKTHROUGH.md).

- **Slots.** Each rider has `capacity` slot rows. A claim takes one specific slot.
- **Unique indexes.** Partial unique indexes allow at most one live claim per order and per physical slot. A count can never drift.
- **Lock order.** Locks are always taken as orders → riders → slots → offer/claim → route plan, in sorted order. Revalidation happens under the lock, and SQL uniqueness is the final guard.
- **Accept.** The DB clock is read after the locks and compared strictly with the deadline. A late accept commits the expiry and the redispatch, then answers 409. An old offer can never come back to life.
- **No network under locks.** No external call is made while business locks are held, and dispatch never runs inside the READY request.
- **Evidence:**
  - barrier-driven race tests on real PostgreSQL and Redis, run under `-race`, ×5 for the critical set;
  - an independent SQL invariant checker for I01–I18;
  - simulator saturation runs: 300 orders on 200 slots, 0 over capacity.

## Location and offline detection

- **Online and dispatchable.** A ping refreshes the rider's heartbeat even when the coordinates repeat. A rider is online while the last heartbeat is under 60 s old. A rider is offered new orders only if they are online *and* their last trustworthy fix is under 55 s old. A fix with `accuracy` above `LOCATION_MAX_ACCURACY_M` (default 100 m; `off` disables the filter) counts as a heartbeat only. Pings without `accuracy` (the evaluator's lat/lng) are always trusted. A rider with no Redis data is `UNKNOWN` (never treated as offline) and is not offered orders.
- **Strict sessions.** Once a rider has rotated a session, pings with an older session token are `401 SESSION_SUPERSEDED`. Pings with a pre-session token are `401 SESSION_REQUIRED`. If the server loses a session's sequence state (Redis flush or eviction), session-aware pings get `401 SESSION_RECOVERY_REQUIRED` until the rider rotates the session again; an old sequence never becomes valid again. A non-increasing `seq` is `409 STALE_LOCATION_SAMPLE`. If Redis is unavailable the ping is `503 LOCATION_UNAVAILABLE`.
- **Writes per ping.** Pings write only to Redis; no ping writes to PostgreSQL.

## Live tracking (SSE), ETA and AI support

```sh
# live tracking as the order's customer (Server-Sent Events; bearer header only, never a query token)
curl -N localhost:8080/api/orders/$ORDER_ID/track -H "Authorization: Bearer $CUSTOMER"
# id: 5
# event: order_status
# data: {"order_id":"…","status":"READY","version":5,"payment_status":"PAID","assignment":{"assignment_id":"…","assigned_rider_id":"…","active":true},"promised_at":"…","server_time":"…"}
#
# event: rider_location
# data: {"order_id":"…","assignment_id":"…","lat":12.96,"lng":77.63,"observed_at":"…","stale":false,"eta_seconds":339,"eta_method":"heuristic"}
#
# event: eta_update
# data: {"eta_seconds":339,"eta_range_seconds":[271,509],"estimated_delivery_at":"…","eta_method":"heuristic","confidence":"medium","stops_before":0,…}
#
# : keepalive
# reconnect after a drop: replays visible events after the last id, then a fresh snapshot
curl -N localhost:8080/api/orders/$ORDER_ID/track -H "Authorization: Bearer $CUSTOMER" -H 'Last-Event-ID: 5'

# grounded support (order_id optional for a customer with one active order)
curl -s -X POST localhost:8080/api/support/ask -H "Authorization: Bearer $CUSTOMER" \
  -d '{"order_id":"'$ORDER_ID'","question":"Why is my order late?"}'
# -> {"order_id":"…","resolution":"GIVEN","status":"READY","intent":"WHY_LATE","delay_reasons":["NO_ELIGIBLE_RIDER"],
#     "answer":"Your food is READY; we are waiting for an eligible rider to accept it (as of …). Your order is not past its promised delivery time. Our latest dispatch attempt found no eligible rider nearby; we keep retrying automatically. I don't have a reliable arrival estimate until a rider accepts the order.",
#     "evidence":[…],"tool_calls":[{"name":"get_order","caller":"server","outcome":"ok",…},…],"mode":"deterministic",…}
```

- **Stream frames.** The first frame is always the canonical `order_status`; its `id` is the public order version. `rider_location`, `eta_update` and `tracking_stale` have no id and are sent only when they change. A `: keepalive` comment arrives every 15 s. The stream ends after `DELIVERED`/`CANCELLED`, on token expiry, on server shutdown, or when the actor is disabled or its tokens are revoked (`stream_end` with reason `AUTHORIZATION_REVOKED`, detected within the 5 s reconcile interval). Limits: 20 streams per actor, 2000 per process (`429 TOO_MANY_STREAMS`).
- **Privacy.** A rider position is shown only for the order's *current* assignment, re-checked against the rider's live route plan on every update. A revoked or replaced rider's position is never sent.
- **ETA.** Deterministic: distance × road factor at the configured speed through every remaining stop of the rider's plan, plus pickup and dropoff service times. With no reliable recent position (older than 60 s, offline, or Redis unavailable) the ETA is `null` with a reason; it is never guessed. `promised_at` never changes. An optional self-hosted OSRM engine can supply road-aware legs (`ROUTING_PROVIDER=osrm`), with the heuristic as the fallback.
- **Support.** The server resolves and authorizes the order first; the read-only tools cannot select another order. Answers are built from tool results by fixed templates. They state what is known as of a timestamp, reject false premises ("I have no information about any accident and cannot confirm one."), and never invent traffic, weather or accidents. `mode` says whether an optional model provider (`SUPPORT_PROVIDER=anthropic` or `groq`) chose the intent, or the deterministic path answered (`deterministic`, or `deterministic_fallback` with `fallback_reason`).
- **Delay classification for operations.** Each reason is a typed code (`NO_ELIGIBLE_RIDER`, `OFFER_TIMEOUT`, `RIDER_OFFLINE`, `PAYMENT_PENDING`, …) emitted only from a recorded fact, which comes with it (`delay.reasons[].evidence`, `observed_at`). Admins get the counts per reason in `GET /api/admin/overview` (`delay.counts`).
- **Optional model provider.** Off by default. Settings: `SUPPORT_PROVIDER=anthropic` with `ANTHROPIC_API_KEY`, or `SUPPORT_PROVIDER=groq` (GroqCloud, OpenAI-compatible function calling over `net/http`) with `GROQ_API_KEY` (keys in env or secret store only), `SUPPORT_MODEL` (empty = provider default: `claude-opus-5-5` / `openai/gpt-oss-120b`, D49; `openai/gpt-oss-20b` is selectable but intermittently fails provider-side and falls back), `SUPPORT_TIMEOUT_MS` (default 8000). The model picks only read-only tools and a closed-enum intent; it never writes the answer. R2 tested the outage path live (`artifacts/release/R2/gate/12-…`). A bounded live GroqCloud demonstration on synthetic orders (`artifacts/ai/final-verification/eval12/`: a clean 12-question evaluation on `openai/gpt-oss-120b` gave 11 of 12 provider-assisted answers, and the ops copilot 2 of 2; every failure was a labelled fallback, with no unsupported claims) is a demonstration, not a reliability claim. Keep `SUPPORT_PROVIDER=none` for the evaluator profile and real customers.

### Order tracker page (optional)

Open `http://127.0.0.1:8080/track`, or `/track#order=<order-id>` to prefill the order. Paste the order ID and the bearer token of the order's customer or an admin; operators can also sign in on the page.

- **What it shows:** the order's progress, total, payment status and promised time. While a rider is assigned it adds the rider's latest position (marked stale when old), and the ETA with its range, method and confidence. When there is no reliable estimate, it shows the server's reason instead of guessing.
- **Data source:** only the real API. It reads `GET /api/orders/{id}` once, then follows the SSE stream `GET /api/orders/{id}/track`. It reconnects with backoff and `Last-Event-ID` (missed versions are replayed), and stops after DELIVERED/CANCELLED or when the token expires or is revoked.
- **Token handling:** the token is kept in the tab's memory and sent only in the `Authorization` header. It is never put in the URL, storage or cookies. The page uses `fetch` streaming because `EventSource` cannot send that header.
- **Implementation:** plain HTML/CSS/JS modules embedded in the binary (`internal/transport/http/web/`), served same-origin with a strict CSP (no inline code, no third-party origins). The position view is schematic, straight-line coordinates and not a road map.
- **Tests:** `node --test tests/web/tracker.test.mjs` (parser and state rules). `WEBHOOK_SECRET=… node tests/web/e2e_tracker.mjs http://127.0.0.1:8080` drives a real order end to end with the page's modules (`make web-test` / `make web-e2e`).

### Admin (operator-provisioned, never via HTTP)

```sh
docker compose -f deploy/compose.yaml --env-file deploy/.env run --rm \
  -e ADMIN_PASSWORD='<12+ chars>' migrate provision-admin --username ops-admin
curl -s -X POST localhost:8080/api/auth/login -d '{"username":"ops-admin","password":"<...>"}'
```

## Optional bonus features (all off by default)

Nothing below is enabled in the evaluator configuration. With every flag off, routes, responses, dispatch order and offer evidence are identical to the P3 baseline. Tests cover each flag in both states.

- **Rate limiting (`FEATURE_RATE_LIMIT=true`).** Distributed GCRA ([go-redis/redis_rate](https://github.com/go-redis/redis_rate)), keyed by authenticated actor per endpoint category. Only login, the eval actor hook and the payment webhook are keyed by client IP (the TCP peer; `X-Forwarded-For` is not trusted). Defaults are generous (offer polls 5/s burst 10, pings 2/s burst 10, webhook 200/s burst 400 per IP); override them with `RATE_LIMIT_BUDGETS="offer_poll=10/1s:20,..."`. A denial returns `429 RATE_LIMITED` with `Retry-After` in seconds. If Redis is unreachable, each process falls back to a bounded local limiter (`RATE_LIMIT_FALLBACK_MAX_KEYS`, idle keys swept after 10 min). That fallback is **per process, not global**.
- **Surge heatmap (`FEATURE_SURGE_HEATMAP=true`).** Every `SURGE_INTERVAL_SECONDS` (10), one worker aggregates waiting READY orders (no live claim) and the free slots of dispatchable riders (online, position under 55 s old) into H3 cells (`SURGE_H3_RESOLUTION`, default 8), separated by cohort. The snapshot is kept in Redis.

  ```sh
  curl -s localhost:8080/api/admin/surge -H "Authorization: Bearer $ADMIN"
  # -> {"enabled":true,"assignment_policy":"nearest","resolution":8,"fresh":true,"as_of":"…","age_seconds":3.2,"demand_orders_counted":3,"free_slots_counted":5,"skipped":{…},"zones":[{"scope":"default","cell":"88…","center":{…},"demand":2,"free_slots":1,"ratio":2,"smoothed_ratio":1.5,"level":2,"zero_supply":false}],…}
  ```
- **Surge-aware ordering (`FEATURE_SURGE=true`, implies the heatmap).** Re-orders eligible candidates within `SURGE_WINDOW_M` (1500 m) of the nearest one by a bounded score: pickup distance, plus 400 m per occupied slot, plus a penalty for pulling a rider out of a surging zone, minus an idle bonus. Untried riders always come before tried ones. Orders older than `SURGE_AGE_GUARD_SECONDS` (90) go strictly to the nearest rider. Prices and payments are never touched. The PostgreSQL reservation path and every invariant are unchanged. The measured on/off comparison is in [docs/DECISIONS.md](docs/DECISIONS.md) D36 and `artifacts/P4/batch-08/ab/`.
- **Route-aware batching (`FEATURE_BATCHING=true`, P5).** For the nearest riders (within `BATCHING_WINDOW_M`, 2000 m), the worker plans the new order into each rider's current route and prefers the rider with the smallest added route time plus half the new order's planned delivery time.
  - **Planner:** an exact planner over every pickup/drop-off order (capacity counted while loaded, completed stops fixed).
  - **Bounds:** an existing order can be delayed by at most min(180 s, 20% of its remaining time) and is never pushed past its promise. Riders whose route cannot absorb the order are skipped.
  - **Age guard:** orders older than `BATCHING_AGE_GUARD_SECONDS` (90) go strictly to the nearest rider.
  - **Optional VROOM engine:** `BATCHING_ENGINE=vroom` with `VROOM_URL` uses VROOM v1.15.0 (overlay `deploy/compose.vroom.yaml`). Any engine or OSRM failure falls back to the exact planner.
  - **Proposals only:** the planned sequence is a proposal fenced by the rider's `route_version`. Reservation refuses a stale one, and acceptance applies it only if the route is unchanged (otherwise the stops are appended in FIFO order).
  - **What was measured:** offline, synthetic results show gains with spare riders and none under saturation ([docs/DECISIONS.md](docs/DECISIONS.md) D38, `artifacts/P5/batch-09/benchmark/`). No live improvement is claimed.
- **Server-signed mock payment for isolated demos (`DEMO_PAYMENTS=true`, F3).**
  - **Availability.** The route is registered only together with `EVAL_MODE=true`; startup refuses `DEMO_PAYMENTS` without it. It is never part of the evaluator profile.
  - **Behaviour.** The owning customer calls it with no body. The server builds its own payment event from the order's stored total, with the fixed id `evt_demo_<order id>`, signs it internally and passes it through the unchanged webhook path. A second call is a duplicate, and nothing is signed for the caller ([docs/DECISIONS.md](docs/DECISIONS.md) D43).

  ```sh
  curl -s -X POST localhost:8080/api/demo/orders/$ORDER_ID/pay -H "Authorization: Bearer $CUSTOMER"
  # -> {"received":true,"event_id":"evt_demo_…","outcome":"APPLIED","duplicate":false,"mock":true}
  ```

- **Seeing them live:** the full-demo profile turns all of them on ([docs/RELEASE_PROFILES.md](docs/RELEASE_PROFILES.md)). R1 and R2 rehearsals: 429 with `Retry-After` on a burst, a VROOM route proposal applied, the surge policy evaluating every offer, and the demo payment (`artifacts/release/R1/gate/`, `artifacts/release/R2/gate/17-…` to `23-…`).

## Simulator and measured performance

**Everything below was measured on one Windows 11 workstation** (Docker Desktop, a 6-CPU VM shared with other stacks; API limited to 2 CPU / 512 MiB, worker to 1 CPU / 256 MiB). Read each number as "achieved here, at this rate". None is a production capacity claim, and **no 50,000 orders/day claim is made**: no day-scale workload was run. Full tables and caveats: [docs/P3_RESULTS.md](docs/P3_RESULTS.md).

**Moving simulator** (`cmd/simulator`, G2). Riders move and ping every 5 s; they accept 75%, decline 10%, ignore 10% (the offer expires) and go offline 5%. Capacity 2. Two seeds per scenario:

| Scenario | Delivered / created | Over capacity | Invariant violations | READY→first offer p50 / p95 (ms) |
|---|---|---|---|---|
| A: 100 riders, 200 orders in 120 s | 200 / 200 (both runs) | 0 | 0 | 138–248 / 257–2990 |
| B: 100 riders, 300 orders in 120 s | 300 / 300 (both runs) | 0 | 0 | 138–204 / 255–571 |
| C: saturation, 300 orders on 200 slots, no deliveries | 0 / 300 by design; 198–200 live claims, 100–102 queued | 0 | 0 | 147–149 / 250–391 |

**Open-loop HTTP load** (k6, 60 s per step, load generator on the same VM). Every step hit its target with 0 dropped iterations and 0 failed checks:

| Operation | Rate held | p95 / p99 (ms) |
|---|---|---|
| order create + signed webhook | 25/s | 161 / 319 |
| GPS ping | 250/s | 134 / 377 |
| offer poll | 500/s | 441 / 856 |
| order read | 100/s | 23 / 61 |
| support (deterministic) | 10/s | 35 / 65 |
| concurrent SSE streams | 250 held 60 s | first frame p95 318 |

**Not achieved here, and not claimed:** 1k GPS writes/s, 1k SSE streams, 5k offer reads/s. The shared engine degraded above 500/s. The API's PostgreSQL pool (20) is the identified next tuning item.

**Recovery.** In the P3 chaos run, worker SIGKILL ×2 left 0 invariant violations. Recovery from a Redis flush or outage is covered by integration tests ([docs/RECOVERY_MATRIX.md](docs/RECOVERY_MATRIX.md)).

**Running it:**

```sh
bash scripts/p3/run_scenario.sh a artifacts/P3/<run>/a --seed 20261226 --riders 100 --orders 200 \
  --duration 120s --delivery-duration 30s --drain-timeout 180s
bash scripts/p3/run_scenario.sh c artifacts/P3/<run>/c --seed 20261228 --riders 100 --orders 300 \
  --duration 120s --no-delivery --accept-rate 1 --decline-rate 0 --timeout-rate 0
```

Each scenario runs on a fresh, isolated compose project. Afterwards it records DB accounting, invariants, resources and a metrics scrape, then removes only that project. Simulator flags: `go run ./cmd/simulator -h`. HTTP load: `scripts/p3/run_perf.sh <outdir>` (stepped and conservative by default).

## Web app and screenshots

`frontend/` is an optional React client that uses only the public API.

- **Workspaces:** customer, kitchen, rider and operations.
- **`/showcase`:** a guided journey, live feature scenarios and clearly labelled recorded evidence.
- **Independence:** the backend does not depend on it, and the evaluator profile does not need it.
- **Docs:** [FRONTEND_README.md](FRONTEND_README.md), [FRONTEND_COVERAGE.md](FRONTEND_COVERAGE.md).
- **Tests:** 104 vitest tests, Playwright suites with flags off and on, and a production-style Caddy check.

| Customer: live order (SSE + ETA) | Rider: offer | Rider: route plan |
|---|---|---|
| ![Live order](artifacts/frontend/F2/screens/customer/08-order-live-1440-light.png) | ![Rider offer](artifacts/frontend/F2/screens/workspaces-flags-off/14-rider-offer-1440-light.png) | ![Rider route](artifacts/frontend/F2/screens/workspaces-flags-off/15-rider-route-1440-light.png) |
| **Kitchen queue** | **Grounded support** | **Showcase: guided journey** |
| ![Kitchen](artifacts/frontend/F2/screens/workspaces-flags-off/11-kitchen-queue-1440-light.png) | ![Support](artifacts/frontend/F2/screens/workspaces-flags-off/16-order-support-1440-light.png) | ![Journey](artifacts/frontend/F3/screens/journey-finished-1440-light.jpg) |

These are screenshots of the real app against a local stack, taken by the Playwright suites. More are in `artifacts/frontend/F2/screens/` and `artifacts/frontend/F3/screens/`.

## Demo instructions

**Evaluator-style walkthrough (API only):** start the quick-start stack with `EVAL_MODE=true`, then follow [docs/WALKTHROUGH.md](docs/WALKTHROUGH.md). It maps each requirement to one curl sequence and to the test that proves it. `scripts/smoke.sh` runs the same flow automatically (122 checks, including one real 30-second offer expiry).

**Brief conformance in one command:** `WEBHOOK_SECRET=<secret> bash artifacts/release/R2/gate/brief_conformance.sh <base url>` replays the brief's literal payloads: the actor hook, offers shape, webhook signature in both hex cases, `id`/`status`/`total` on every order response, the two support questions, and the roles. Add `ADMIN_USER`/`ADMIN_PASSWORD` to include the admin checks.

**Full demo with the web app and every bonus (profile B, local):**

```sh
(cd frontend && npm ci && npm run build)
cp deploy/demo.env.example deploy/demo.env     # replace every value; PRIVATE webhook secret
docker compose -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file deploy/demo.env \
  --profile vroom --profile metrics up -d --build --wait
```

Open `https://<DOMAIN>/showcase`. "Start the journey" creates demo accounts through the hook in their own cohort, then walks one order: pay (server-signed mock payment), kitchen, dispatch, rider, live tracking and support. `/showcase/scenarios` runs the bonus scenarios (the two-order route plan and rate-limit responses). `/ops/surge` shows the surge heatmap. Everything shown comes from the live API; recorded evidence is labelled as recorded.

## Development

| Command | What it does |
|---|---|
| `make deps` | start PostgreSQL + Redis only |
| `make test` | unit tests |
| `make integration` | real PostgreSQL + Redis suite (`-tags integration`; fails if `TEST_DATABASE_URL`/`TEST_REDIS_URL` are missing) |
| `make race` | integration suite under the Go race detector |
| `make concurrency` | barrier-synchronized race suites ×5 under the race detector |
| `make smoke` | end-to-end smoke against the local stack |
| `make invariants` | independent P0 and P1 invariant SQL against the local stack database |
| `make lint` | gofmt check + go vet |
| `make up` / `make down` | full local stack |

`TEST_DATABASE_URL` must point at a server where the test user can `CREATE DATABASE`. Each test gets a fresh database, migrated from scratch.

## Observability, scenarios and operations (P3)

- **Metrics and traces.** Each process serves `/metrics` on the internal `METRICS_ADDR` (never the public port). An optional local Prometheus and OTel collector overlay is in `deploy/compose.observability.yaml`. The metric catalogue, label policy and PromQL are in [docs/OBSERVABILITY.md](docs/OBSERVABILITY.md).
- **Recovery.** [docs/RECOVERY_MATRIX.md](docs/RECOVERY_MATRIX.md) lists the deterministic test and process-level evidence for each failure mode.
- **Operations.** [docs/RUNBOOK.md](docs/RUNBOOK.md) covers alerts, recovery procedures and safe restarts. [docs/INVARIANT_MAP.md](docs/INVARIANT_MAP.md) maps I01–I18 to SQL, API and behavioural checks.

## Configuration

All configuration is validated at startup, and invalid values stop the process. The main variables are `DATABASE_URL`, `REDIS_URL`, `JWT_SIGNING_KEY` (≥32 bytes, independent of the webhook secret), `PAYMENT_WEBHOOK_SECRET`, `EVAL_MODE` (default `false`), `DEMO_PAYMENTS` (default `false`; only with `EVAL_MODE=true`), `OFFER_TTL_SECONDS` and `RIDER_OFFLINE_SECONDS` (contract-fixed: any value other than 30 and 60 is rejected), `DISPATCH_RADII_KM=2,5,10` (strictly ascending), `OFFLINE_REVOKE_GRACE_SECONDS=600`, `AUTO_CANCEL_UNPAID`/`AUTO_CANCEL_UNACCEPTED` (default on in normal mode, off in eval) with `AUTO_CANCEL_UNPAID_SECONDS=900`/`AUTO_CANCEL_UNACCEPTED_SECONDS=600`, `CORS_ALLOWED_ORIGINS` (exact origins, comma-separated; wildcards rejected; empty disables CORS), `WORKER_CONCURRENCY=8`, `WEBHOOK_MAX_AGE_SECONDS=300`/`WEBHOOK_FUTURE_SKEW_SECONDS=30`, `DROPOFF_DWELL_SECONDS=60`, `ETA_PREDICTIONS=true`, `ROUTING_PROVIDER=none|osrm` with `OSRM_URL` (self-hosted only; public demo hosts are rejected) and `OSRM_TIMEOUT_MS=300`, and `SUPPORT_PROVIDER=none|anthropic|groq` with `ANTHROPIC_API_KEY` or `GROQ_API_KEY` (secrets), `SUPPORT_MODEL` (empty = provider default) and `SUPPORT_TIMEOUT_MS=8000`, `METRICS_ADDR=:9090` (internal Prometheus listener, `off` to disable; must differ from `HTTP_ADDR`), and the standard `OTEL_EXPORTER_OTLP_ENDPOINT` (tracing is off unless set). `DATABASE_URL` may set `pool_max_conns` (default 20 per process; keep the sum over all API and worker processes below PostgreSQL `max_connections`). See `internal/config/config.go`.

`/docs` loads a pinned Swagger UI from unpkg with Subresource Integrity. If the CDN is unreachable, the page falls back to a plain same-origin listing of `/openapi.json`.

## Open-source components and acknowledgements

Tomato Live implements the challenge API, the order state machine, transactional rider reservation and expiry, payment idempotency, and authorization logic itself. Generic infrastructure comes from established open-source Go modules, used unmodified at pinned versions:

| Component | Pinned version | Usage | License |
|---|---|---|---|
| [jackc/pgx](https://github.com/jackc/pgx) | v5.7.2 | imported module: PostgreSQL driver and pool | MIT |
| [redis/go-redis](https://github.com/redis/go-redis) | v9.7.0 | imported module: Redis client (GEO, Lua) | BSD-2-Clause |
| [golang-jwt/jwt](https://github.com/golang-jwt/jwt) | v5.2.1 | imported module: JWT HS256 | MIT |
| [google/uuid](https://github.com/google/uuid) | v1.6.0 | imported module: UUIDs | BSD-3-Clause |
| [golang.org/x/crypto](https://cs.opensource.google/go/x/crypto) | v0.40.0 | imported module: bcrypt | BSD-3-Clause |
| [anthropics/anthropic-sdk-go](https://github.com/anthropics/anthropic-sdk-go) | v2.26.0 | imported module: optional support provider (Messages API tool use) | Apache-2.0 |
| [prometheus/client_golang](https://github.com/prometheus/client_golang) | v1.20.5 | imported module: metrics registry and exposition | Apache-2.0 |
| [OpenTelemetry Go](https://github.com/open-telemetry/opentelemetry-go) (`otel`, `sdk`, `otlptracehttp`) | v1.34.0 | imported module: opt-in OTLP/HTTP tracing | Apache-2.0 |
| [go-redis/redis_rate](https://github.com/go-redis/redis_rate) | v10.0.1 | imported module: optional distributed GCRA rate limiting (`FEATURE_RATE_LIMIT`) | BSD-2-Clause |
| [golang.org/x/time](https://cs.opensource.google/go/x/time) | v0.10.0 | imported module: per-process fallback limiter | BSD-3-Clause |
| [uber/h3-go](https://github.com/uber/h3-go) | v4.6.0 | imported module: optional surge zone cells (`FEATURE_SURGE_HEATMAP`) | Apache-2.0 |
| [VROOM](https://github.com/VROOM-Project/vroom) engine (+ vroom-express) | v1.15.0 image, digest-pinned | optional route-plan solver over HTTP (not linked), `FEATURE_BATCHING` + `BATCHING_ENGINE=vroom` | BSD-2-Clause |
| [OSRM](https://github.com/Project-OSRM/osrm-backend) engine | v6.0.0 image, digest-pinned | optional self-hosted routing service over HTTP (not linked); verified on a synthetic grid only | BSD-2-Clause |
| PostgreSQL 17.2, Redis 7.4.2 | digest-pinned images | unchanged services | PostgreSQL License; RSALv2/SSPLv1 |

No third-party upstream source code has been copied or adapted into this repository (the Codex spike code reused in P4 was written in this repository). Indirect modules, upstream copyright lines and full license texts are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and [LICENSES/third-party/](LICENSES/third-party/).

Architectural references (not integrated source): [Traccar](https://github.com/traccar/traccar), for separating heartbeat freshness from position freshness (ADR D29); [Fleetbase Fleet-Ops](https://github.com/fleetbase/fleetops) (AGPL-3.0, no code used), for recording per-reason skip counts on each dispatch decision. The OSRM client follows Codex's `spikes/osrm` proof of concept, and SSE tests use Codex's independent parser (`internal/verification/sse.go`). Prometheus metrics and OpenTelemetry tracing are integrated (P3-07, [docs/OBSERVABILITY.md](docs/OBSERVABILITY.md)); Codex's `spikes/observability` supplied the metric vocabulary, and its `otelhttp` wrapper was not adopted because it records raw paths, client addresses and user agents (ADR D34). redis_rate (with `x/time/rate` fallback) and H3 are integrated behind off-by-default bonus flags (P4, ADRs D35/D36). The rate-limit adapter and the H3 aggregation were moved from Codex's `spikes/rate` and `spikes/h3` (changes listed in THIRD_PARTY_NOTICES.md). VROOM v1.15.0 is integrated as an optional, unmodified engine behind `FEATURE_BATCHING` (P5, ADR D38). Per-component decisions, pins and inspected source files are in [docs/OSS_INTEGRATION_MATRIX.md](docs/OSS_INTEGRATION_MATRIX.md). The P5 research audit (FoodMatch, OR-Tools, MDRP, jsprit, vrp, Traccar, Fleet-Ops, LaDe), with licenses and verdicts, is in [docs/RESEARCH_REFERENCES.md](docs/RESEARCH_REFERENCES.md).

**Research references** (studied, not integrated): FoodMatch, OR-Tools, MDRP, jsprit, vrp, LaDe. They are listed with licences and verdicts in [docs/RESEARCH_REFERENCES.md](docs/RESEARCH_REFERENCES.md). The R1 FoodMatch review (`artifacts/release/R1/foodmatch-review.md`) adopts nothing, because no advantage was demonstrated over the verified dispatch.

## AI usage log

AI tools were used to build this project. This log says which, for what, and how their output was checked. It does not claim any AI output was correct without the evidence linked here.

**Development assistants**

| Tool | Used for | How the output was checked |
|---|---|---|
| Claude Code (Anthropic; Claude Opus models) | Most of the implementation, tests, migrations, docs and evidence collection, worked in owner-approved batches (P0 → P5, F1–F3, R1–R2, AI, ML, FINAL). Commits it wrote carry a `Co-Authored-By: Claude` trailer. | Every batch closed on executed commands with recorded exit codes: unit, integration on real PostgreSQL/Redis, race (×5 for the critical set), SQL invariant checker, smoke, brief conformance, Playwright. Evidence: `artifacts/<phase>/`. The owner approved each batch before the next. |
| OpenAI Codex | A separate agent with non-overlapping ownership: the independent public-API simulator, the SSE parser used by tests, OSRM/rate-limit/H3/observability spikes, and independent verification runs of integrated builds. | Its evidence is kept separately (`artifacts/codex/`, [docs/CODEX_STATUS.md](docs/CODEX_STATUS.md)). Code moved from its spikes is listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). The final release candidate was **not** independently verified by Codex. |

The owner set the requirements, approved the design baseline and each batch, chose the licence and made every publication decision. Claude Code created and pushed this public GitHub repository on the owner's explicit authorization; no AI agent bought services, changed paid plans or deployed hosting.

**AI inside the product (runtime)**

| Feature | Provider | Default | What was actually run |
|---|---|---|---|
| Customer support (`POST /api/support/ask`) | none (deterministic) / GroqCloud / Anthropic | `SUPPORT_PROVIDER=none`, also in the evaluator profile | Bounded live GroqCloud runs on **synthetic orders only**, within owner-authorized request budgets (for example 29 of 30 requests in AI-10). Clean 12-question evaluation on `openai/gpt-oss-120b`: 11/12 provider-assisted, 1 labelled fallback, 0 unsupported claims (`artifacts/ai/final-verification/eval12/`). No live Anthropic call was made. |
| Operations copilot | Same provider port, admin-only | Off; never active with `EVAL_MODE=true` | 2/2 provider-assisted in the same evaluation |

Guardrails: the model can only pick read-only tools bound to the server-authorized order and a closed-enum intent. Answers are built from tool results by templates, and only fixed-vocabulary words of a question reach the model (ADR D47). API keys stay server-side in env or a secret store, never in the frontend or the repository. These results are a demonstration, not a reliability claim (n = 12).

## Known limitations

- **Bounded public verification.** The live deployment was checked with two orders, not under load, and the SQL invariants were not run on the live database (`artifacts/release/PUBLIC/README.md`).
- **Live updates through Vercel can lag.** Vercel's proxy sometimes holds the last events of a burst until the next write, up to about 15 s. No event was lost, and the Railway URL is not affected.
- **No abuse protection on the evaluator deployment.** The actor hook is public by design and rate limiting is off, so anyone can create test data.
- **Where the brief is silent.** The create-order body, several status codes, money units, the webhook freshness window, SSE frame names and who sends `ACCEPTED` are our documented choices, not evaluator facts (`artifacts/release/R2/compliance.md`, "Interpretations").
- **AI assistance is a bounded demonstration, not a reliability claim.** Support runs deterministically by default (`SUPPORT_PROVIDER=none`, also in the evaluator profile).
  - With GroqCloud on synthetic orders, a clean 12-question live evaluation on `openai/gpt-oss-120b` gave 11 of 12 provider-assisted answers, and the operations copilot 2 of 2. The one failure fell back to the deterministic answer, and no answer made an unsupported claim (`artifacts/ai/final-verification/`).
  - n = 12 is a demonstration only.
  - The restaurant and rider copilots (COPILOT-02, -03) are optional and **not implemented** (deferred).
- **Single-workstation performance.** No horizontal scaling was tested. The upper P3 targets were not reached, and no day-scale capacity is claimed.
- **Bonuses.** Batching gains were measured offline on synthetic workloads only; no live improvement is claimed. Not every batched route comes from VROOM: each proposal records its engine, and a timeout or error falls back to the exact planner. The surge A/B ran on the simulator, locally.
- **Rate-limit fallback.** When Redis is down, the rate limit is per process, not global.
- **No ML model is used; ETA is deterministic.** The LaDe research (LightGBM direct, residual and P50/P90 quantile models, with a protocol frozen before results) was closed with **no model adopted** (`artifacts/ml/RESEARCH_CLOSURE.md`).
  - On the untouched Yantai holdout, the selected model improved MAE by 6.8% over the SPEED baseline. On the previously examined Jilin benchmark it improved by only 0.8%, below the frozen 5% gate.
  - The quantile model failed its calibration gate.
  - Parcel results do not transfer to food delivery, so no production ML improvement is claimed ([docs/WALKTHROUGH.md](docs/WALKTHROUGH.md) Q10).
- **Rollback and restore.** Both were rehearsed locally in R2:
  - backup → restore into a new database → 0 invariant violations;
  - image rollback r2 → r1 → r2 at the same migration level.

  Not rehearsed: a production-sized restore, off-host backup storage, or a binary rollback across a migration ([docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) §6).
- **Licence.** Tomato Live is released under the MIT License, copyright (c) 2026 Abhishek Kumar ([LICENSE](LICENSE)). The scope note in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) excludes separately licensed material: the food photos (`frontend/public/photos/*.webp`, Unsplash License, credited in `CREDITS.md`), the third-party licence texts in `LICENSES/third-party/`, and installed dependencies, fonts (SIL OFL 1.1) and container images, which keep their own licences ([THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)).

## Errors

Every error uses one envelope:

```json
{"error":{"code":"UNAUTHENTICATED","message":"A valid bearer token is required.","request_id":"<uuid>","details":{}}}
```

## Documents

[ARCHITECTURE.md](ARCHITECTURE.md) · [AGENTS.md](AGENTS.md) · [SYSTEM.md](SYSTEM.md) · [ROADMAP.md](ROADMAP.md) · [docs/design_doc_v1.1.md](docs/design_doc_v1.1.md) · [docs/DECISIONS.md](docs/DECISIONS.md) · [docs/EVAL_COMPATIBILITY.md](docs/EVAL_COMPATIBILITY.md) · [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) · [docs/DEPLOY_RUNBOOK.md](docs/DEPLOY_RUNBOOK.md) · [docs/OBSERVABILITY.md](docs/OBSERVABILITY.md) · [docs/RUNBOOK.md](docs/RUNBOOK.md) · [docs/INVARIANT_MAP.md](docs/INVARIANT_MAP.md) · [docs/P3_RESULTS.md](docs/P3_RESULTS.md) · [docs/RESEARCH_REFERENCES.md](docs/RESEARCH_REFERENCES.md) · [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) · [FRONTEND_README.md](FRONTEND_README.md) · [FRONTEND_COVERAGE.md](FRONTEND_COVERAGE.md) · [docs/SUBMISSION_CHECKLIST.md](docs/SUBMISSION_CHECKLIST.md) · [docs/RELEASE_PROFILES.md](docs/RELEASE_PROFILES.md) · [docs/WALKTHROUGH.md](docs/WALKTHROUGH.md)
