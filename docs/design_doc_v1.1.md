# Tomato Live — Final End-to-End System Design v1.1

**Status:** FROZEN for implementation; supersedes v1.0 and the subsequent review proposals.  
**Project:** Software Engineer (Backend) Build challenge.  
**Date:** 22 December 2026.  
**Scope:** Design only. No application code, repository, deployment, test run or measured SLO is claimed by this document.  
**Authority:** The supplied challenge brief is the external contract; this design defines internal behavior. DECISIONS.md and EVAL_COMPATIBILITY.md clarify decisions and assumptions, SYSTEM.md translates the design into implementation boundaries, ROADMAP.md defines gated delivery, and AGENTS.md governs coding agents. If a conflict exists, preserve the brief and this design; record a targeted evidence-driven correction in DECISIONS.md.

## 0. Executive summary

Tomato Live processes orders, authenticates customers/restaurants/riders/admins, verifies mock payments, asynchronously offers a READY order to the nearest eligible rider, and provides live customer location, ETA and grounded support. The core solution is a Go modular backend with separately runnable API, worker and relay components, PostgreSQL as durable authority, Redis for spatial indexing/presence/fan-out, SSE for tracking and a deterministic stop-aware ETA. H3 surge and route-aware batching are separately gated bonus features. A Go backlog matching optimizer is optional and last; Rust, C++, C#, ONNX and ML training are deferred unless evidence justifies their use. The mandatory AI support path remains.

**The centerpiece:** a PENDING offer owns one concrete capacity slot. An ASSIGNED claim reuses that slot. PostgreSQL enforces one live claim per order and one live claim per rider slot. DB locks and guarded wall-clock deadlines protect state transitions; Redis is never the assignment authority. Expiry, cancellation, delivery, and fenced pre-pickup revocation release the exact claim transactionally. READY changes enqueue durable dispatch jobs in the same transaction, never dispatch in HTTP handlers.

Frozen principles:

1. Safety > liveness > latency > optimization.
2. At-least-once execution, idempotent effects; no claim of globally exactly-once delivery.
3. Durable jobs and outbox; no external dependencies inside business transactions.
4. Explicit transaction boundaries, canonical DB time and lock ordering.
5. Exact evaluator routes, bodies explicitly specified by the brief, and compatibility adapters for unspecified fields.
6. Observable evidence, not fabricated benchmark or model performance.
7. Tests and live deployment from P0/P1; every bonus is optional.
8. No more paper review. Change only based on implementation evidence, evaluator clarification or a reproducible real defect; log the reason and test.

## 1. Requirements, capacity and SLOs

| ID | Required feature | Design |
|---|---|---|
| M1 | JWT customer/restaurant/rider/admin, validation, errors, docs | Auth middleware, resource policies, OpenAPI at /docs, login and gated actor hook |
| M2 | State machine + idempotent creation | Transactional transitions, customer-key scoped canonical request hash |
| M3 | 5s pings; offline at 60s | Redis GEO, presence, epoch/sequence, noeviction |
| M4 | READY async dispatch; nearest rider; 30s offer | Durable DB queue, physical slots, expiry, targeted wake events |
| M5 | Live tracking + ETA | Authorized SSE, canonical snapshot/status replay, stop-aware estimator |
| M6 | Signed idempotent payment; paid gate | Raw HMAC, timestamp, receipts, extra/cancelled payment refunds |
| M7 | AI support using real data/tools, ops delay reasons | Authorized typed read-only tools, evidence-backed responses, fallback |
| G1 | Dispatch race integration tests | Real PostgreSQL/Redis, barriers, independent invariant checks |
| G2 | 200 orders, 100 moving riders | Seeded Go simulator plus 300/120s evaluator scenario |
| B1 | Two-order route-aware batching | Feature-gated feasible stop permutations |
| B2 | Surge-aware assignment | H3 zone demand/free supply, bounded score |
| B3 | Rate limiting | Actor-scoped token bucket plus bounded fallback |
| B4 | Additional bonus | Durable recovery, audit timeline, chaos, fairness, optional backlog matching |

### 1.1 Workload assumptions

- 50,000 orders/day = about 0.579 orders/s average. Assume 10x peak ~5.8 orders/s only for preliminary sizing, not supplied peak evidence.
- Evaluation: 300 orders/120s = 2.5 new orders/s average; actual arrivals may burst.
- 100 riders * one ping/5s = 20 location writes/s; 5,000 riders = 1,000 writes/s. Do not write every ping to PostgreSQL.
- Offers polled once/second: 100 or 5,000 reads/s respectively. Index rider/state/expiry, return small response, use actor rate limits and optional push hints. Public evaluator may share one IP.
- 100 capacity-2 riders have only 200 simultaneous occupied slots (reservations plus assignments). 300 assignments require completed/cancelled/released slots or additional capacity. With no deliveries, up to 200 live claims and a READY backlog are correct.
- A 20-minute mean end-to-end in-flight time implies about 695 average in-flight orders at daily mean, or ~6,960 at the hypothetical peak (Little's Law). These are rough sizing assumptions, not rider fleet statistics.
- Benchmark 1,000 SSE clients and 1,000 pings/s separately where resources permit; bound buffers, pools and concurrency.

### 1.2 Proposed targets; no measured claims

| Metric | Target in documented healthy test environment |
|---|---|
| REST p95 / p99 | <150 ms / <350 ms, excluding external provider |
| READY-to-first valid offer | p95 <2s, p99 <5s when eligible capacity exists and load is within validated limits |
| Offer deadline | Strict DB decision before 30s; expiry cleanup within ~1s p95 after deadline |
| Location ingest p95 | <50ms at evaluator load; benchmark 1,000/s separately |
| Position-to-SSE p95 | <1s excluding ping cadence/client network |
| No live double assignment or capacity violation | Zero; hard invariant, not probabilistic SLO |
| Payment effects | At most one applied receipt/order; one processing result/valid event; refund each extra receipt once |
| ETA | Report MAE, median/p90 absolute error, coverage on labeled outcomes; no production accuracy claims |

Report both all-order wait and eligible-capacity cohort wait, resource configuration, queue depth, backlog, timeout and failed requests. Never exclude no-capacity orders silently. Distinguish first-offer latency, confirmed-assignment latency and delivery latency.

## 2. Architecture and technology

```mermaid
flowchart TB
  C[Customer] --> HTTP[Go HTTP API]
  R[Restaurant] --> HTTP
  D[Rider] --> HTTP
  P[Mock payment provider] --> HTTP
  A[Admin] --> HTTP
  C --> SSE[Go SSE gateway]
  HTTP --> OA[Order and payment use cases]
  HTTP --> LA[Location ingestion]
  HTTP --> SA[Support tools]
  OA --> PG[(PostgreSQL)]
  PG --> JOB[Durable dispatch and expiry queue]
  JOB --> W[Go dispatch workers]
  W --> PG
  W --> RED[(Redis GEO and presence)]
  LA --> RED
  PG --> REL[Outbox and wake relay]
  REL --> RED
  REL --> JOB
  RED --> SSE
  PG --> SSE
  SA --> PG
  SA --> RED
  SSE --> ETA[Deterministic ETA]
  SA --> ETA
  W -. optional .-> H3[H3 surge and route optimization]
  PG --> MET[Metrics and audit]
  W --> MET
```

Use a modular monolith and one Go binary with commands api, worker, relay, migrate (worker may run relay in small demo). Separate deployment processes share schema and domain, allow scaling without distributed business transactions. HTTP API and SSE gateway may share a process; configure separate connection budgets. PostgreSQL queue is the async broker for this scope. No Kafka/Kubernetes/independent routing or inference service by default. Docker Compose local; public host with persistent DB and Redis, TLS and bounded resources. No need for four backend languages merely to list them.

Proposed Go choices (pin compatible versions in actual go.mod): net/http + small router, pgx PostgreSQL driver, go-redis adapter, JWT library with fixed algorithms, exact decimal parsing to integer cents/NUMERIC, structured slog, Prometheus-compatible metrics. Generate/serve OpenAPI; compatibility verified by HTTP tests. No dependency requires a paid service in the mandatory happy path. Optional model provider called only by support orchestration with bounded timeouts.

```mermaid
flowchart LR
  T[HTTP SSE and worker entrypoints] --> U[Application use cases]
  U --> D[Domain policies and invariants]
  U --> I[Ports]
  P[SQL adapter] -. implements .-> I
  R[Redis adapter] -. implements .-> I
  M[Support model adapter] -. implements .-> I
  E[ETA and route estimator] -. implements .-> I
```

Domain is pure, transport thin, use cases own transactions, adapters implement persistence/cache, modules expose typed contracts; avoid generic repository abstractions or hidden global state. Ports only where useful (SQL unit-of-work, GEO/presence, clock, ETA, support provider). No remote call while holding business locks.

### 2.1 Repository shape

```text
AGENTS.md
SYSTEM.md
ROADMAP.md
docs/design_doc_v1.1.md
docs/DECISIONS.md
docs/EVAL_COMPATIBILITY.md
docs/RUNBOOK.md
docs/INVARIANTS.md
cmd/tomato/
cmd/simulator/
cmd/invariantcheck/
internal/
  domain/{order,offer,rider,payment,money,tracking,eta,support}/
  application/{orders,payments,dispatch,locations,tracking,support,auth}/
  infrastructure/{postgres,redis,jobs,outbox,model,metrics}/
  transport/{http,sse}/
  config/
api/openapi.yaml
migrations/
tests/{integration,e2e,properties}/
deploy/compose.yaml
web/                         # optional JS, HTML, CSS
artifacts/                    # test evidence, no secrets or personal data
README.md
```

## 3. External API and evaluator compatibility

The brief specifies paths and certain payloads exactly. Preserve those. All other bodies below are proposed, not known evaluator fixtures. See EVAL_COMPATIBILITY.md for adapter rules; do not change required routes or actor/offers shape to fit internal names.

| Route | Caller | Behavior |
|---|---|---|
| POST /api/auth/login | provisioned actors | Authenticate; JWT; no public admin creation |
| POST /api/orders | customer | Header Idempotency-Key required; 201 canonical order |
| POST /api/orders/:id/status | resource-authorized role | Legal transition; paid gate; same-state retry |
| POST /api/riders/:id/location | same rider | lat/lng + optional telemetry; current heartbeat |
| GET /api/riders/:id/offers | same rider | Exact offers array, live unexpired PENDING offers |
| POST /api/riders/:id/offers/:offerId/accept | same rider | Timely confirmation or conflict; body optional |
| GET /api/orders/:id | owner / restaurant / assigned rider / audited admin | id, status, total at minimum |
| GET /api/orders/:id/track | customer owner; authorized admin | SSE |
| POST /api/payments/webhook | signature | Exact supplied provider contract, no JWT |
| POST /api/support/ask | customer owner / authorized ops | Tool-grounded answer, evidence/as_of |
| POST /api/eval/actors | only isolated EVAL_MODE=true | Exact supplied actor hook |
| POST /api/riders/:id/location/session | authenticated rider | Optional production session rotation, issue epoch-bound token |
| POST /api/riders/:id/offers/:offerId/decline | same rider | Optional, release and requeue |
| GET /api/admin/dispatch/metrics | admin | Operational summary |
| GET /api/admin/orders/:id/timeline | admin | Redacted audit |
| GET /docs | public | Interactive OpenAPI |
| GET /openapi.json | public | Machine-readable specification |
| GET /health/live and /health/ready | public minimal metadata | Liveness/readiness; no secrets |

### 3.1 Example order creation (proposed)

```http
POST /api/orders
Authorization: Bearer <customer JWT>
Idempotency-Key: stable-client-key
Content-Type: application/json
```
```json
{
  "restaurant_id": "uuid",
  "total": 499.00,
  "dropoff": {"lat": 12.9761, "lng": 77.6012},
  "items": [{"name": "Meal", "quantity": 1, "price": 449.00}]
}
```

Canonical response:
```json
{
  "id": "uuid",
  "status": "PLACED",
  "total": 499.00,
  "payment_status": "PENDING",
  "assignment": null,
  "version": 1
}
```

Money contract: one exact decimal amount with up to 2 fractional digits; parse JSON numbers without float64 conversion, store NUMERIC(18,2) or exact scaled integer behind a domain type with overflow checks. External value is in the same documented opaque mock currency unit as webhook amount (499 and 499.00 equal); never infer rupees vs paise from integer vs decimal spelling, never multiply only one endpoint. Response JSON total numeric value matches the normalized supplied/derived value. Actual demo currency label if needed INR is an explicit configuration convention, not evaluator inference. Positive bounded amounts. In isolated eval, valid supplied total is authoritative (tax/fees may differ from items); log aggregate discrepancy without sensitive data; when missing derive from validated priced items or trusted seeded catalog, never guess price. Outside eval compute based on trusted catalogue/fees, reject conflicting supplied totals. Support controlled aliases, reject contradictory alias values, validate body/size and required fields; unknown fields ignored in eval if harmless, not interpreted.

Restaurant pickup is stored actor location, not arbitrary client spoofed value. In eval all restaurant pickup locations equal near (not random offset). Accept optional pickup only as a compatible validated hint; authoritative restaurant point remains. Dropoff provided or fallback to seeded customer delivery location when available; otherwise 422. In normal mode require valid delivery location. Canonical hash includes only normalized semantic values (restaurant, resolved location, amount, relevant items, contract version), not whitespace or JSON key order; alias variants equivalent. Store exact 201 response for create replay; GET returns current state.

POST status: canonical {"status":"ACCEPTED"}; optionally recognize documented alias new_status/newStatus in eval. Normalize allowed casing in adapter, reject invalid target and contradictions. Optional assignment_id/offer_id for pickup/delivery; normal session-aware clients must supply current assignment fence. Legacy eval body status only accepted with same current rider; automatic post-accept revoked rider is not reoffered the same order, preventing a late legacy pickup on re-assignment to that same rider. No required extra evaluator field.

POST location: {"lat":12.97,"lng":77.59,"sequence":123,"speed_mps":5.2,"heading":90}; only lat/lng required. Epoch from signed token in session-aware mode. Sequence optional in compatibility mode, ignored there. Validate finite supported coordinates and telemetry constraints. POST accept accepts empty body, route offer ID is the fence. Response includes order + offer_id + offer state, not a new public ASSIGNED order status.

GET offers exact shape:
```json
{"offers":[{"offer_id":"uuid","order_id":"uuid"}]}
```

Filter PENDING and expires_at > DB clock and matching RESERVED claim. Empty array, never null. Do not expose other riders' offers.

### 3.2 Exact evaluator actor hook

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

Each invocation creates a server-side cohort_id; not added to response. Actors are distinct UUIDs and scoped tokens. Restaurants at near, customers may have deterministic seeded dropoff nearby, riders seeded approximately 300–1500m around near with initial server-ingestion freshness. No eval geofence; only legal Redis GEO latitude +/-85.05112878 and longitude +/-180, validate generated offsets and longitude wrapping. Seed capacity slots in DB transaction then initialize Redis presence; fail/retry and clean failed unpublished actors if seeding fails, never report ready actors falsely. A seed ping is distinguished from real ping to avoid ghost global fallback. All seeds age normally (60s). Add no hidden header or required authentication on the gated eval hook; eval environment isolated, count limits accommodate workload. EVAL_MODE=false default and disabled route 404.

Dispatch uses restaurant's cohort riders if cohort has any rider rows, regardless of full/offline status; never fall through just because all are busy/offline. If restaurant cohort was created with zero riders, allow documented eval-only global fallback to genuinely pinging online riders, excluding seed-only ghosts; support evaluator that provisions roles separately. Customer may create order for authorized restaurant within test deployment regardless of actor cohort. In normal mode actors have no eval cohort; no cross-environment dispatch.

Eval deployment sets webhook secret exactly whsec_aiopen_r2_test, EVAL_MODE=true, 30s offer TTL, 60s logical offline. Auto-cancellation of unpaid/restaurant-unaccepted orders disabled in eval by default. No admin token from eval hook. Separate provisioned demo admin credentials delivered privately or documented controlled login setup. Public repo created after brief unlock and truthful history. No actual repository created here.

### 3.3 Errors and auth

```json
{"error":{"code":"OFFER_EXPIRED","message":"This offer is no longer available.","request_id":"uuid","details":{}}}
```

400 malformed/missing required fields, invalid header/conflicting aliases; 401 invalid JWT/signature/stale webhook; 403 forbidden role; 404 unknown/inaccessible resource (avoid existence leak); 409 illegal transition/payment required/conflict/expired offer/assignment ended; 422 semantic invalid amount/location; 429 Retry-After; 503 retryable dependency outage. Stable error codes, trace ID, no SQL or stack trace/secrets.

JWT fixed signing algorithm, issuer/audience, exp, subject, role, token version, optional rider epoch. Use separate strong JWT key independent of webhook secret; password hash for provisioned login; no public role elevation; TLS, bounded bodies, parameterized SQL, CORS allowlist, redaction. Resource ownership under transaction lock on mutations; SSE on connection/reconnect and ongoing authorization. Customer creates only own orders, reads/tracks own; restaurant accepts paid order and marks READY for own restaurant; rider same ID pings/offers, assigned current rider picks up/delivers; customer/restaurant/admin authorized cancellation before pickup; admin explicit audited recovery, not bypass. Same-state retries verify role and ownership, including delivered historical rider. Offer listing restricted same rider. Close SSE at authorization expiry/revocation. Use Authorization Bearer for fetch-based SSE; no long-lived JWT query string.

## 4. State machines, lifecycle and money

```mermaid
stateDiagram-v2
  [*] --> PLACED
  PLACED --> ACCEPTED: Restaurant and paid
  ACCEPTED --> READY: Restaurant
  READY --> PICKED_UP: Current assigned rider
  PICKED_UP --> DELIVERED: Current assigned rider
  PLACED --> CANCELLED
  ACCEPTED --> CANCELLED
  READY --> CANCELLED
  CANCELLED --> [*]
  DELIVERED --> [*]
```

Public order state never includes OFFERED or ASSIGNED. Offer state and payment state independent. Customer-visible assignment is nullable. State matrix:

| Transition | Preconditions | Side effects in same transaction |
|---|---|---|
| PLACED -> ACCEPTED | restaurant owner, applied receipt PAID | accepted_at, prep_due_at, public event |
| ACCEPTED -> READY | restaurant owner | ready_at, dispatch_generation initialize, durable DispatchOrder, public event |
| READY -> PICKED_UP | current active ASSIGNED claim, same rider, assignment fence where required | picked_up_at, stop update, version/event |
| PICKED_UP -> DELIVERED | same current rider/claim | delivered_at, release exact claim, rebuild stops, durable wake, version/event |
| PLACED/ACCEPTED/READY -> CANCELLED | allowed owner/admin, not picked up | release claim, cancel pending offer or historical assignment, remove stops, refund applied receipt if paid, wake if capacity freed, public event |
| same state | authorized ownership; no side effects | 200 current canonical state |
| other jump or terminal change | not legal | 409, no change |

No restaurant accepts before payment committed; concurrent payment/status serializes on order row. Offer accept does not change READY to ACCEPTED or PICKED_UP. No normal cancellation after pickup. Pre-pickup revocation keeps READY and increments generation (see §8). Food must not physically leave restaurant until the server confirms successful PICKED_UP. If network lost after pickup confirmation but before physical handover, retain assignment and alert ops; never automatically allocate another rider after confirmed pickup.

Set stable prep_estimate_seconds at create (default configurable 900 sec) and promised_at = created_at + prep estimate + dispatch allowance (120s assumed) + pickup dwell (60s) + estimated pickup-to-dropoff travel + promise buffer (e.g. 300s). All values configurable, stored baseline, not measured data. On ACCEPTED set prep_due_at = accepted_at + prep_estimate. Do not overwrite original promised_at on live ETA updates. Payment pending past the promise can be a delay reason if observed. Normal defaults: unpaid expires after 15 min, paid PLACED unaccepted after 10 min from paid_at; durable jobs guarded by actual state/deadline, cancellation/refund as applicable. Both auto-cancel policies disabled in isolated eval by default, configurable and documented; no timers that break test flows. Only enable when policy confirmed.

### 4.1 Idempotency

```mermaid
flowchart TD
  A[Create plus Idempotency Key] --> B[Auth and normalized validation]
  B --> C[Begin transaction and insert unique customer key]
  C --> D{Existing key}
  D -- yes --> E{Same semantic hash}
  E -- yes --> F[Return stored response]
  E -- no --> G[409 IDEMPOTENCY_CONFLICT]
  D -- no --> H[Create PLACED order]
  H --> I[Write event and finalize idempotency response]
  I --> J[Commit and return 201]
```

Use unique(customer_id,key). Insert ON CONFLICT DO NOTHING, then fresh READ COMMITTED read of existing record; conflicting insert waits for first commit. Generate order ID before insert; unfinalized idempotency row can exist only within transaction via nullable FK/deferred FK, finalize before commit. Same key different normalized payload conflict, same key identical response and status even later lifecycle. Limit header length, retain through challenge. Never rely on cache to dedup create.

## 5. Database model, invariants and ordering

```mermaid
erDiagram
  ACTORS ||--o{ ORDERS : customer
  RESTAURANTS ||--o{ ORDERS : prepares
  RIDERS ||--|{ RIDER_SLOTS : owns
  ORDERS ||--o{ OFFERS : receives
  RIDER_SLOTS ||--o{ SLOT_CLAIMS : history
  ORDERS ||--o{ SLOT_CLAIMS : history
  OFFERS ||--|| SLOT_CLAIMS : reserves
  ORDERS ||--o{ PAYMENT_EVENTS : notifications
  PAYMENT_EVENTS ||--o| PAYMENT_RECEIPTS : successful
  PAYMENT_RECEIPTS ||--o| REFUNDS : refund
  ORDERS ||--o{ ORDER_EVENTS : timeline
  ORDERS ||--o{ DISPATCH_JOBS : work
  RIDERS ||--o{ ROUTE_STOPS : plan
  RIDERS ||--o{ WAKE_EVENTS : capacity
```

| Table | Important fields and constraints |
|---|---|
| actors | id PK, role, enabled, token_version, password_hash nullable for seeded actors, cohort_id nullable |
| eval_cohorts | id PK, near_lat/lng, created_at |
| restaurants | actor_id unique, pickup lat/lng |
| riders | actor_id unique, capacity >0, service_enabled, session_epoch bigint monotone, route_version bigint |
| rider_slots | PK(rider_id,slot_no), exact configured slot count; immutable during demo |
| orders | id PK, customer_id, restaurant_id, status, payment_status, total NUMERIC(18,2), pickup/dropoff, version, event_seq, dispatch_generation, prep_estimate, promised_at, prep_due_at, created/accepted/ready/picked_up/delivered/cancelled timestamps |
| order_idempotency | PK(customer_id,key), semantic payload_hash, order_id FK, original response body/status |
| offers | id PK, order/rider/slot, state, attempt_no, created/expires/accepted_at; unique(order_id,attempt_no); one pending/order |
| slot_claims | id PK, matching order/rider/slot/offer, state, assigned/released_at, release_reason (DELIVERED/CANCELLED/EXPIRED/DECLINED/OFFLINE_REVOKED); FK exact offer ownership; live constraints |
| payment_events | provider_event_id PK, order_id, amount, canonical hash, outcome, processed_at; valid processed events only |
| payment_receipts | id PK, provider_event_id unique FK, order_id, amount, applied_to_order bool, paid_at; max one applied per order |
| refunds | id PK, receipt_id unique FK, amount, idempotency_key unique, state, attempts, completed_at; one per receipt |
| payment_rejections | audit request_id/reason/event_id if authenticated, redacted hash/time; not dedup authority |
| order_events | PK(order_id,event_seq), public_version nullable, type, metadata, occurred_at; unique non-null public version per order |
| dispatch_jobs | id PK, unique dedup_key, type, order_id, offer_id/receipt_id nullable, expected_generation, run_at, state, lease_until, lease_token, attempts, reason |
| outbox_events | event_id PK, aggregate id, event_seq/public_version, type, payload, created_at, lease_until/token, published_at |
| wake_events | event_id PK, rider_id, scope/cohort, release_reason, created_at, state, run_at, attempts, lease token/deadline; source unique dedup ID |
| route_stops | rider_id, stop_id PK, order_id, claim_id, type PICKUP/DROPOFF, position, active; unique active stop by order+type; route_version via rider row |

Index order/customer/created, order/restaurant/status, READY/ready_at, offer(rider,state,expires_at), pending offer expiry, live claim rider/order, jobs due/state and expired lease, wake due/state, outbox pending, event public version. Add FK on claim(offer_id,order_id,rider_id,slot_no) to unique composite offer identity. Add coordinate/currency/enum/check constraints and migration transaction tests. Avoid high-cardinality joins for offer polling; query indexed pending rows and current live claim.

### 5.1 Critical SQL constraints (illustrative DDL)

```sql
CREATE UNIQUE INDEX uq_live_order_claim ON slot_claims(order_id)
WHERE state IN ('RESERVED','ASSIGNED');
CREATE UNIQUE INDEX uq_live_slot_claim ON slot_claims(rider_id,slot_no)
WHERE state IN ('RESERVED','ASSIGNED');
CREATE UNIQUE INDEX uq_pending_order_offer ON offers(order_id)
WHERE state='PENDING';
CREATE UNIQUE INDEX uq_claim_offer ON slot_claims(offer_id);
CREATE UNIQUE INDEX uq_applied_receipt ON payment_receipts(order_id)
WHERE applied_to_order;
CREATE UNIQUE INDEX uq_public_order_event ON order_events(order_id,public_version)
WHERE public_version IS NOT NULL;
```

One physical slot row per capacity unit restricts live claims; no authoritative assigned_count. Claim is historical when RELEASED. Payment receipt applied flag is historical, remains true even after refund/cancellation; no second payment can apply. Cross-table relationships enforced by atomic write paths, FKs/constraints where expressible, independent checker. Do not claim partial indexes enforce cross-table state relationships entirely.

### 5.2 Hard invariants

| ID | Invariant |
|---|---|
| I01 | One canonical order per customer/idempotency key; conflicting hash no effects |
| I02 | Only legal public transitions; ACCEPTED requires applied paid receipt |
| I03 | At most one live claim and one pending offer per order |
| I04 | At most one live claim per physical rider slot; total <= configured slots |
| I05 | Each PENDING offer has exact RESERVED claim; matching order/rider/slot |
| I06 | Each active ASSIGNED claim has matching ACCEPTED offer; order READY/PICKED_UP |
| I07 | New accept only exact pending reservation with DB wall clock < deadline; no stale/ended assignment reactivation |
| I08 | Terminal DELIVERED/CANCELLED orders hold no live claim or active stops; exact release once |
| I09 | One applied payment receipt/order; each valid processed event unique; extra receipt never applies; refund once per receipt |
| I10 | READY/generation transition requiring dispatch writes durable job atomically; releases produce wake atomically |
| I11 | Timeline event_seq monotone, public version monotone; SSE canonical visible state does not regress/cross customer or assignment |
| I12 | New dispatch only known fresh location (<60s at observed snapshot, margin near cutoff); unknown data never proves offline |
| I13 | Expired leases and duplicate jobs cannot duplicate business effects; generation and offer fence protect stale actions |
| I14 | Support/ML read-only; status and factual claims from authorized tools |
| I15 | No physical handover until confirmed pickup; auto-revocation only READY with exact active claim; never after PICKED_UP |
| I16 | Session-aware pings accept current authenticated epoch and monotone sequence; Redis loss cannot authorize an old epoch from token alone |
| I17 | Every active assigned order has appropriate remaining stops, pickup before its dropoff; route version changes on mutations |
| I18 | Corrected rejected webhook may apply only if prior event ID never processed; no invalid signature/amount effect |

### 5.3 Lock discipline

All operations touching order and rider: lock order row(s) ascending IDs -> rider row(s) ascending IDs -> concrete slots ascending (rider,slot) -> offer/claim rows -> rider-owned route stops/other dependent rows. Any multi-order plan mutation requiring order locks takes all order rows first, never seek order B after locking rider for order A. Normal stop mutations use rider-owned plan state under rider lock, do not lock other orders or read unlocked state as authority; all changes to plan serialize on rider row. Multi-row payment and idempotency work lock order first except create key reservation (new order, no existing order lock inversion). Queue claim/ack/wake lease transactions are short and separate from business transactions; no queue row held while seeking order/rider locks. Business transaction may insert new generation/expiry/wake work with deterministic unique keys; avoid updating old leased jobs under business locks. Set lock/statement timeouts; retry transient deadlocks/serialization conflicts with jitter; detect and report unexpected ones. READ COMMITTED + locked revalidation + constraints appropriate for these defined invariants.

### 5.4 Event sequence and public version

Every recorded domain event increments orders.event_seq under order lock. Increment orders.version only for a customer-visible change (creation/state/payment display/assignment/revocation). Store public_version NULL for audit-only event. A customer-visible compound mutation emits one public event containing all visible changes; associated internal audit events can have other event_seq values. Order events PK(event_seq per order), partial unique public version; outbox unique event_id, optional exact event reference, never unique merely by repeated version/event type. Persist event and publish outbox in same transaction.

| Event | event_seq | public version |
|---|---:|---:|
| Order ready | 5 | 3 |
| Offer created | 6 | NULL |
| Offer expired | 7 | NULL |
| Offer created again | 8 | NULL |
| Assignment confirmed | 9 | 4 |
| Pickup | 10 | 5 |

SSE replays visible events by public_version only. Ops timeline orders by event_seq. GPS is best effort, independent of durable order versions.

## 6. Rider location, presence and session lifecycle

Redis keys scoped city/cohort as appropriate: geo:{city}:riders, presence:{city}:last_seen (sorted set timestamp), loc:{city}:rider_id (latest lat/lng, observed_at, sequence, session, quality, real_ping flag), session:{city}:rider_id (authoritative epoch cache with TTL/activation marker), tracking channels. Geo index and presence are ephemeral; actor/slot/session epoch PostgreSQL authority. Use noeviction, sufficient memory, bounded cleanup and errors instead of pretend-persisted locations. Do not persist every ping to SQL.

```mermaid
flowchart TD
  A[Authenticated location ping] --> B[Validate coordinates and telemetry]
  B --> C{Session aware token}
  C -- yes --> D[Check current epoch cache or hydrate from PostgreSQL]
  D --> E{Epoch current and sequence newer}
  E -- no --> F[Reject stale session or sample]
  E -- yes --> G[Atomic Redis GEO presence location update]
  C -- legacy eval --> H[Ignore sequence and use server arrival order]
  H --> G
  G --> I[Publish latest location and online transition hint]
  I --> J[SSE and targeted wake]
```

Session-aware normal clients: authenticated session rotation increments durable rider.session_epoch under rider lock; publish/activate cache monotonically via atomic max compare, issue epoch-bound JWT only after successful cache activation, retry/recover via durable activation work if cache unavailable. Old session pings must not turn cache back. Incoming JWT cannot initialize current epoch. On cache miss, load current epoch from PostgreSQL; verify before atomic initialization and never overwrite larger cached epoch; serialize rotation and cold bootstrap with a per-rider PostgreSQL advisory lock on a dedicated, bounded-time session-coordination connection (no order/rider business row lock held across Redis). Mark cache activation in progress before rotation where Redis is reachable, reject session-aware pings while activation is uncertain, and use durable retry/reconciliation plus TTL; cache fill reads SQL under that coordination lock and applies monotone compare. Always release advisory lock in finally/defer and return the connection only after unlock. If cache uncertain during rotation/recovery, fail closed on session-aware pings until current epoch hydrated. Enforce cache expiry and reconcile pending activations. Define new session active only after successful cache activation and token issuance; SQL/Redis not atomically coupled, no claim of instantaneous revocation during outage/failed session creation. After successful new session, reject prior epoch; test flush + old token, simultaneous cache fill/rotation. Store current epoch durable independently of GPS. No DB read on normal cache-hit pings.

Legacy evaluator rider tokens can send only lat/lng and no session: accept server arrival order, ignore client sequence; they cannot be treated as session-aware when a rider is switched to strict mode. No-session delayed packets indistinguishable, explicit limitation. Do not accept arbitrary lower sequence after timed silence. For strict epoch clients sequence monotonically increasing; duplicate/older sequence ignored/rejected without freshness refresh. Server ingestion time (Redis TIME) determines presence; device timestamp advisory/quality, not presence authority. Atomic Lua update validates epoch and sequence, updates GEO, presence and location together. Publish after successful update, best effort. Validate finite coordinates within supported GEO range, speed/heading/accuracy bounded; location sample server revision or (epoch,seq), Redis cache generation/reset snapshot after flush; no promise of monotonic Redis counter across flush.

### 6.1 Freshness and nearby discovery

- ONLINE: known accepted sample age <60s; OFFLINE: known sample age >=60s; UNKNOWN: missing/unavailable data, not evidence of offline. Remove stale GEO members with bounded sweeper every 5–10s using compare-last-seen-and-remove to avoid deleting fresh update. Keep last_seen and sample metadata beyond 10-minute revocation grace (e.g. 24h retention) independently of geo membership; cleanup only after retention. No TTL shorter than offline recovery window.
- Query GEOSEARCH by pickup radius ladder 2/5/10km (configurable), ascending approximate geo distance, deterministic exact-distance tie/ranking using latest coordinates where needed. No COUNT ANY. Batch freshness/locations and SQL availability for all bounded candidates; prefer untried riders, then previously expired/declined riders after short backoff if no alternatives, never indefinite cooldown for sole candidate. Expand candidate count/radius when nearest full; avoid silently dropping free candidates behind top-N. Known current capacity revalidated in transaction. Restrict cohort and service_enabled. Nearest means nearest eligible at snapshot subject to concurrent availability; not global atomic geographic truth.
- Recheck freshness immediately before short reservation transaction, conservative near-cutoff margin (e.g. <55s) and bounded lock wait. Redis and DB cannot atomically prove simultaneous freshness; document that marginal pings may race, but DB safety unaffected. Already-reserved accept does not require Redis/ping freshness (deadline and reservation determine correctness).
- On reconnect from known offline or unknown to fresh, emit bounded/coalesced durable wake hint when free slot exists. Ingestion does not synchronously dispatch or hold DB transaction for every ping; schedule async transition hint, periodic jobs cover missed hint. Lost Redis/eviction not interpreted as offline, blocks new candidate selection until fresh pings. Existing status/payment/accept work; tracking stale/unknown. Return 503 when new ping cannot persist.

## 7. Async job queue, candidate selection, and offers

### 7.1 Offer and claim lifecycle

```mermaid
stateDiagram-v2
  [*] --> PENDING: Reserve capacity slot
  PENDING --> ACCEPTED: Before DB deadline
  PENDING --> EXPIRED: At or after deadline
  PENDING --> DECLINED: Rider declines
  PENDING --> CANCELLED: Order cancelled
  ACCEPTED --> [*]
  EXPIRED --> [*]
  DECLINED --> [*]
  CANCELLED --> [*]
```

RESERVED claim -> ASSIGNED -> RELEASED, or RESERVED -> RELEASED. Historical ACCEPTED offer never changes to EXPIRED after assignment. Claim release_reason records cancellation, delivery or revocation. Offer creation only async worker. Pending offers consume capacity. Confirming reuses reserved slot.

### 7.2 Durable queue protocol

READY mutation inserts job with dedup_key dispatch:<order>:<generation>. Expiry job key expire:<offer>, refund key refund:<receipt>, optional lifecycle timers keyed by order. Job states QUEUED/RUNNING/DONE/DEAD. Workers claim due queued or expired lease with SELECT FOR UPDATE SKIP LOCKED and lease_token/lease_until, commit; then business processing separately. Ack or retry conditional on same lease_token. Lost lease cannot mutate newer generations; old workers may observe already handled predicate, harmless. Worker pool bounded, initial 8–16 configurable, poll 100–250ms with optional LISTEN/NOTIFY hint and fallback. No-candidate is normal backlog, not DLQ; retry same generation short jittered 0.5–2s, cap ~2s for healthy no-capacity path so wake loss never sleeps 10s. Dependency failures separately bounded exponential backoff. Poison malformed job -> DEAD, alert, reconcile safely. Expiry jobs independently enforce timing after crashes; accept endpoint enforces deadline regardless worker lag.

```mermaid
flowchart TD
  A[READY and dispatch job commit] --> B[HTTP returns]
  A --> C[Worker leases job]
  C --> D{READY with current generation and no live claim}
  D -- no --> E[Idempotent no-op]
  D -- yes --> F[Redis nearest fresh candidates]
  F --> G[Bulk SQL eligibility and free-slot filter]
  G --> H[Try candidate with short transaction]
  H --> I{Still eligible and free}
  I -- no --> J{More candidates}
  J -- yes --> H
  J -- no --> K[Requeue same generation with short backoff]
  K --> C
  I -- yes --> L[Create offer and reserved claim and expiry job]
  L --> M[Offer visible after commit]
  M --> N{Accepted before deadline}
  N -- yes --> O[Confirm same slot and plan stops]
  N -- no --> P[Release claim and new generation and wake]
  P --> C
```

### 7.3 Reservation transaction (pseudocode)

```text
candidate_search(order, generation):
  Redis GEO by pickup/radii, scope and fresh sample
  batch-read SQL free slots and enabled status for candidates
  prefer untried, then retry eligible previously expired/declined
  for candidate ranked nearest first:
    recheck presence outside transaction
    BEGIN
      lock order
      require READY, PAID, expected generation, no live claim
      lock candidate rider (short timeout)
      require enabled, correct cohort, not revoked for this order
      choose free concrete slot; lock slot
      verify free again
      now = clock_timestamp()
      insert PENDING offer expires_at = now + 30 seconds
      insert matching RESERVED claim
      append audit event with event_seq
      insert expire:<offer> job and outbox
    COMMIT
    return reserved
  retry same job if no candidate
```

Conflict rollback then classify obsolete order or contested slot, try next. DB constraints final safety barrier. No network call under locks. A timeout may make nearest candidate unavailable; next candidate selection deterministic. Attempt history prefer never tried, short retry delay when only one candidate; historical OFFLINE_REVOKED rider excluded from automatic redispatch of same order to fence legacy stale pickup. Optional admin reassignment only with strict fence and documented recovery.

### 7.4 Accept, expiry, decline, and races

```mermaid
sequenceDiagram
  participant R as Rider
  participant A as Accept API
  participant DB as PostgreSQL
  participant W as Expiry worker
  R->>A: POST exact offer accept
  A->>DB: Lock order rider slot offer
  W->>DB: Compete for same locks
  Note over A,DB: DB wall clock after locks
  alt Pending and now before expiry
    A->>DB: Accept offer and assign reserved claim and stops
    DB-->>A: Commit
    A-->>R: 200 current assignment
    DB-->>W: Already accepted; no-op
  else Expired or unavailable
    A->>DB: Expire due offer if still pending; enqueue generation
    DB-->>A: Commit or terminal result
    A-->>R: 409 conflict
  end
```

Accept uses untrusted offer lookup only to discover IDs; authenticate role/rider then lock order -> rider -> slot -> offer/claim and re-read canonical. If previously ACCEPTED with active matching ASSIGNED claim, return 200 current order. If delivered by that rider and matching historical claim released DELIVERED, acknowledge 200 historical delivered state. If cancelled or revoked, return 409 ASSIGNMENT_ENDED, never suggest rider can collect. If still pending require READY, paid, same RESERVED claim and at final DB guarded mutation clock_timestamp() < expires_at, not transaction-start now or app clock. At exactly deadline reject. HTTP starts earlier but locks acquired late -> expired; mutation before deadline that commits can succeed even if response later. Update offer ACCEPTED, claim ASSIGNED, create baseline stop plan, version/event/outbox in one transaction. Timely accept replay no new slot. If due PENDING offer, expire/release/advance/enqueue atomically and commit before returning 409. Expiry worker uses same helper, early job reschedules. Decline same helper guarded, before deadline DECLINED, otherwise EXPIRED. Release only matching live claim; generation increments once, enqueue next dispatch and wake if slot released. No stale job changes newer offer.

| Race | Outcome |
|---|---|
| 50 jobs same order | One live claim/offer, others no-op |
| 100 orders same capacity-2 rider | Two live slots, rest retry |
| Accept vs expiry | Same lock and DB time/state: one winner |
| Old expired offer vs new offer | 409 old, new unaffected |
| Accept vs cancellation | Winner under order lock; cancelled claim cannot reactivate |
| Accept replay after cancellation/revocation | 409 ASSIGNMENT_ENDED |
| Pickup vs pre-pickup revocation/cancel | One legal guarded transition; pickup winner prevents revoke |
| Duplicate delivery | Release same historical claim once |
| Worker crash after reservation commit before ACK | Retry sees current live claim or generation mismatch |
| Redis flush | No new location-based offers, DB assignments safe |

## 8. Capacity wake-up and offline recovery

### 8.1 Targeted durable wake events (no shared counter)

Every capacity release (expiry, decline, cancellation, delivery, revocation) transaction inserts one durable wake event per freed slot with unique source claim/release ID. A fresh reconnect emits bounded hint if rider has free slots; coalesce/dedup reconnect signals and never assume more than actual availability. Wake worker runs after commit, under separate lease; read rider current fresh location outside transaction, match scope and pickup within active radius ladder/eligible search policy, choose oldest suitable READY/unassigned order with unfinished dispatch job; no broad UPDATE all jobs. Candidate selection replayable, geometry computed on bounded snapshot (DB pickup + Redis rider point), revalidate transactional job state. No remote call under DB locks.

```mermaid
flowchart TD
  A[Slot release and durable wake event commit] --> B[Wake worker leases event]
  B --> C[Find fresh rider and radius-eligible waiting orders]
  C --> D[Lock one QUEUED dispatch job SKIP LOCKED]
  D --> E{Job scheduled earlier}
  E -- yes --> F[Mark wake consumed in same queue transaction]
  E -- no --> G{Any relevant unfinished job}
  G -- yes --> H[Keep event pending and retry capped backoff]
  H --> C
  G -- no --> I[Mark no eligible work]
  J[Periodic due-job polling] --> K[Guarantee eventual retry independently]
```

Use FOR UPDATE OF job SKIP LOCKED, update exactly one job's run_at=min(run_at,DB now), leave active running lease untouched. Mark consume in same transaction as successful job scheduling, with event lease token. If no queued job selected, a second query must inspect any relevant unfinished job (QUEUED or RUNNING incl. locked/transitioning), not only RUNNING. Never drop wake because a job changes state between two checks. If unfinished relevant work remains, keep/retry with capped backoff; if no relevant unfinished work, record NO_ELIGIBLE_WORK. If rider now full/offline, record obsolete hint or defer until fresh; no false scheduling guarantee; later release/reconnect and periodic polling cover liveness. If location unknown defer boundedly and let presence recovery/polling repair; archive reason after configured retention, never change assignment safety. Wake hint is not a reservation, so stale snapshots can waste a wake; poll ensures eventual availability. Bounded queue pool with no job->order lock inversion. Durable pending wake events are independently reconciled, not lost if publisher crashes before wake or ACK. No shared per-city counter hot row.

### 8.2 Offline after confirmed acceptance

60s silent = logically offline only when known last_seen; unknown (Redis outage/flush) never sufficient. Pre-pickup grace default 600s from max(assigned_at,last accepted heartbeat) to tolerate evaluator rider that accepts but stops pinging. A stale known record retained >grace is required; missing/stale-cache generation unknown -> no automatic revoke. Review configurable timeout tests with accelerated isolated config, deployed default 10 min. Offline scan identifies READY + ASSIGNED claims, reads Redis known stale evidence outside business transaction, rechecks just before attempt. Race with fresh heartbeat between Redis and DB is possible (separate systems); grace and fresh precheck minimize, assignment safety still fenced. No claim of atomic Redis presence + DB update.

```mermaid
flowchart TD
  A[Presence check on assigned rider] --> B{Known offline beyond grace}
  B -- no or unknown --> C[Keep assignment and mark tracking stale]
  B -- yes --> D[Lock order rider slot and claim]
  D --> E{Still READY and exact current claim}
  E -- no --> C
  E -- yes --> F[Revoke exact claim and remove route stops]
  F --> G[Increment generation and enqueue dispatch plus wake and public event]
  G --> H[Commit; old offer accept returns 409]
```

This policy assumes restaurant handover only after confirmed pickup (§4); if real custody uncertain or PICKED_UP, ops escalation rather than auto reassign. Concurrent pickup and revoke share locks, only valid winner succeeds. Old revoked rider prohibited from automatic reoffer of same order, preserving legacy evaluator pickup safety. Normal clients use assignment_id. No reassign solely due to Redis missing data.

## 9. Signed payments, receipts and refunds

Required exact webhook: POST /api/payments/webhook
```json
{"id":"evt_123","type":"payment.succeeded","data":{"order_id":"uuid","amount":499.00}}
```
Header X-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256(secret, "<t>.<raw body>")>. HMAC verification uses exact raw bytes before normalization; size bound, parse t/v1 strictly, fixed digest length, constant-time comparison, expected algorithm, reject malformed. Use server time tolerance 300s past and 30s future (document), monitor clock. Forged or stale -> 401 even if event ID was processed. No JWT; never log secret/digest/raw payload.

```mermaid
flowchart TD
  A[Raw webhook] --> B[Verify timestamp and HMAC]
  B --> C{Valid signature and freshness}
  C -- no --> D[401 no business effect]
  C -- yes --> E[Validate type order and exact decimal amount]
  E --> F{Existing processed event ID}
  F -- same hash --> G[200 duplicate no effect]
  F -- different hash --> H[409 conflict]
  F -- none --> I{Known order and amount matches total}
  I -- no --> J[Reject and audit separately; ID not consumed]
  I -- yes --> K[Lock order; insert processed event and receipt]
  K --> L{Order payable and no applied receipt}
  L -- yes --> M[Apply one receipt; payment PAID]
  L -- no --> N[Record extra or cancelled payment; unique refund]
  M --> O[Commit event and response]
  N --> O
```

Actual transaction acquires order lock before validating canonical amount and applying. Check existing processed event ID/hash under transaction; concurrent same event across different order IDs handled by PK conflict rollback and re-read. Canonical hash validated semantic type/order/decimal amount/event ID. Valid fresh exact duplicates -> 200 duplicate, no effect; old signed replay -> 401; same processed event ID with changed semantic payload -> 409. If wrong amount/unknown order/malformed body rejected before processing, audit rejection separately if authenticated, not successful dedup key. Corrected signed webhook using same unprocessed ID may succeed later. Unknown unsupported event type rejected or documented ignored without order effects. Payment ID assumption: brief omits true charge ID, so each distinct valid payment.succeeded event ID means one distinct mock payment receipt; real integration would use provider transaction ID separate from event ID.

- First matching payment on non-cancelled payable order: receipt.applied_to_order=true, order.payment_status=PAID, event, paid_at; order stays PLACED until restaurant ACCEPTED. Partial unique prevents second application.
- Distinct valid payment event on already-paid order: receipt not applied, outcome EXTRA_PAYMENT, create unique refund for that receipt; original order paid state unchanged.
- Late valid payment on CANCELLED: do not resurrect; record receipt not applied, create refund; original public order remains CANCELLED, display refund state as appropriate if no applied receipt ever existed.
- Cancel paid pre-pickup: refund original applied receipt exactly once. Extra receipts already have separate refund records. Refund unique(receipt_id), idempotency key e.g. refund:<receipt_id>, durable mock refund job and state PENDING/COMPLETED/FAILED_RETRY. No real money movement or external refund provider. Order payment_status reflects applied receipt lifecycle (PENDING/PAID/REFUND_PENDING/REFUNDED); extra refunds separate aggregate/admin info. If cancelled with only nonapplied late receipt, derive display refund information from receipt/refund records, no false paid gate. Retry mock refund transaction idempotently; record actual completion rather than pretend provider result.

For three valid 499 events on same order, one applied receipt, two refund records, after completed mock refunds net 499. If cancelled, third refund of original; net zero. A fresh duplicate of any of these events never creates new receipt/refund. Independent invariant checks payment ledger and receipt/refund sums.

## 10. Baseline stop plan and live ETA

Every confirmed assignment has a stop plan even if feature batching is disabled. Rider lock serializes plan mutations and route_version increment. For first order A append PA (pickup), DA (dropoff); second B append PB, DB in baseline. Existing actual legal transitions may happen out of plan order: process against exact current assignment, remove completed pickup or dropoff, rebuild remaining ordered stops atomically under rider lock, preserving pickup-before-dropoff for each order and no terminal/foreign claim stops. For every READY assigned order two stops, PICKED_UP one dropoff, terminal/revoked none. Plan advisory to ETA; dispatch/status contract does not require global stop adherence. Do not re-lock other orders after rider: rider-owned plan rows contain enough stop coordinates/claim identity, maintained transactionally by all assigned-order mutations. Optional batching uses joint plan constraints and sorted order locks for affected orders.

```mermaid
flowchart LR
  P[Latest rider position] --> PA[Pickup A]
  PA --> DA[Dropoff A]
  DA --> PB[Pickup B]
  PB --> DB[Dropoff B]
```

For B ETA include all remaining stops before B's delivery, not just direct distance. If actual pickup B occurs early, remove PB and retain/recompute remaining stops. If A cancels, remove PA/DA, version++, ETA B updates. Track plan route_version per rider; customer order snapshot includes only necessary ETA/assignment metadata, not other customers' addresses.

### 10.1 Heuristic estimator

Use Haversine direct distance and configurable road multiplier k (e.g. 1.3, assumption), recent reliable speed blended with city speed prior (e.g. 5 m/s, config), floor/cap, remaining pickup dwell and plan legs. Optional route provider is not required. travel_seconds = 1000 * distance_km * k / effective_speed_mps. Sum route legs from current rider point up to target customer's delivery stop plus dwell for preceding pickups. Example: 1km * 1.3 at 5m/s -> 260s. Record model/method "heuristic", observed_at, generated_at, ETA range and confidence; do not claim calibrated coverage without real labels. Smooth jitter using recent valid movements/median/EWMA, clamp implausible speed, avoid treating stationary as fast; reset smoothing when stage/route changes. Allow ETA to increase when delays occur; never force monotone downward. No fake map interpolation as evidence.

| Stage | ETA behavior |
|---|---|
| PLACED/ACCEPTED | Rough prep/dispatch + travel estimate based on baseline; label low confidence |
| READY unassigned | Waiting for rider, null or explicitly rough estimate, no rider position |
| READY assigned | From rider through actual remaining stop plan to order dropoff |
| PICKED_UP | From rider through remaining stops to target dropoff |
| DELIVERED/CANCELLED | Terminal actual time or no outstanding ETA |
| Offline/unknown/missing location | Mark stale; null remaining estimate or explicitly stale previous ETA with timestamp |

Persist stable promised_at separately from live ETA. Track predicted arrival and actual delivery error using prediction-time inputs and actual labels. No live DB updates for every GPS ping; prediction snapshots asynchronously sampled only if needed for evaluation, exact feature vectors logged separately from coalesced location history, data minimization/retention. Simulator tests pipeline behavior, not real-world accuracy.

## 11. SSE tracking and event recovery

GET /api/orders/:id/track accepts Bearer JWT (plain JS fetch streaming or curl -N). Content-Type text/event-stream, Cache-Control no-cache/no-transform, flush, proxy disable buffering, 15s keepalive comment, bounded lifetime/token expiry, reconnect backoff. Authorize customer ownership or audited admin. Initial snapshot always available from DB when order authorized; no location for unassigned or released claim.

```text
id: 42
event: order_status
data: {"order_id":"uuid","status":"READY","version":42,"assignment_id":"uuid","assigned_rider_id":"uuid","server_time":"..."}

event: rider_location
data: {"order_id":"uuid","assignment_id":"uuid","lat":12.97,"lng":77.59,"observed_at":"...","eta_seconds":540,"eta_method":"heuristic","stale":false}

event: eta_update
data: {"order_id":"uuid","eta_seconds":540,"eta_range_seconds":[360,780],"generated_at":"...","confidence":"low"}

event: tracking_stale
data: {"order_id":"uuid","reason":"RIDER_LOCATION_UNKNOWN","last_seen_at":null,"eta_seconds":null}
```

Public version is durable SSE event ID. Transient locations do not set Last-Event-ID. On connection subscribe/buffer relevant event bus before canonical snapshot; read authorized order, assignment and route version from DB; read latest Redis position only when assignment current; send snapshot/public version, replay bounded newer visible events, dedup. On reconnect with Last-Event-ID, replay visible order_events ordered by public_version where available, never internal audit-only sequence; then canonical snapshot. If retention gap/unknown ID, snapshot/reset. A snapshot may coalesce intermediate changes; not exactly-once realtime. Redis Pub/Sub lossy; SQL outbox relay at-least-once publication with event ID and public version, consumers dedup and reconcile canonical DB status periodically (~5s) and on gaps. No raw locations stored in status timeline.

```mermaid
sequenceDiagram
  participant C as Customer
  participant G as SSE gateway
  participant DB as PostgreSQL
  participant R as Redis
  participant D as Rider
  C->>G: Authenticated GET track
  G->>R: Subscribe and buffer
  G->>DB: Authorize and read canonical status and claim
  G->>R: Latest assigned rider location
  G-->>C: Snapshot and version
  D->>R: Via API ping
  R-->>G: Best-effort position
  G->>DB: Verify current claim before forwarding coalesced update
  G-->>C: Location and stop-aware ETA
  DB-->>R: Committed outbox public event
  R-->>G: Notify and reconcile version
  G-->>C: Current status
```

Assignment and privacy fencing: coalesce latest location, verify current canonical claim/ownership/version for delivery before forwarding; do not rely only on delayed Redis subscription map. At evaluator load direct indexed DB check per coalesced tracked update acceptable; measure production trade-off, if later cache authorization use explicit bounded staleness and revocation mechanism with review. No new event knowingly authorized against released claim; already in-flight events after concurrent revoke cannot be recalled, linearization at authorized DB snapshot. On assignment change discard prior buffered positions, switch mapping and refresh plan. Do not publish position from another claim or expose other customer stops. No DB available -> fail closed on new factual update, stale/close connection, not guessed status. Terminal event then close, new connection returns terminal snapshot.

Bound per-client memory (latest GPS replaceable, canonical status never silently regress); slow consumer close/reconnect rather than unbounded queues. Stream semaphore and per-actor limit, while permitting evaluator. SSE gateway subscribes only tracked rider channels where practical, fan-out local; no single goroutine per event unbounded. Location revision ordering within live Redis generation; after flush reconnect canonical snapshot, do not use location revision as order version.

## 12. Grounded AI support and delay classification

POST /api/support/ask canonical {"order_id":"uuid","question":"Why is my order late?"}; order_id optional. If absent, resolve customer's sole active order or latest active order under documented deterministic policy; if multiple ambiguous, ask clarification with redacted choices (preferred), never guess unrelated order; if no active order, state none, optionally offer explicit historical lookup. Ops must identify order when ambiguous. Request identity server-bound; reject unauthorized order even if prompt says override.

Tool orchestration is mandatory and observable:
- get_order: canonical state/payment/version/promise/prep.
- get_assignment: current committed claim/offer plus permitted rider info.
- get_tracking: fresh/known stale/unknown, permitted ETA and observed timestamp.
- get_timeline: committed milestones and dispatch attempt evidence.
- classify_delay: deterministic rules using typed bundle.

All tools read only. Select relevant tools via intent classifier or optional LLM function-calling provider; real model optional dependency (if configured test actual tool invocation). Server owns authorized principal/order ID, model cannot select another order, mutate, refund or dispatch. Compose answer from validated fields/typed templates; model may select intent and safe phrasing but cannot add factual claims to output. On unavailable provider, timeout, malformed output, unsupported tool or fact mismatch, deterministic tool-grounded response is required. Do not claim AI tool use if tools did not execute. Return evidence and sanitized tool names/outcomes (not JWT, PII, raw traces, prompts or internal chain of thought). Typed result includes status, nullable ETA, delay_reasons, as_of, answer, evidence, tool_calls (redacted). Snapshot SQL consistent (read-only transaction or version revalidation), Redis data timestamped; if concurrent status change, re-read or state as-of. Prompt injection is untrusted input.

```mermaid
flowchart TD
  Q[Question with customer JWT] --> AU[Authorize and resolve order]
  AU --> IN[Intent and false-premise check]
  IN --> O[Get order and assignment]
  IN --> T[Get tracking and ETA]
  IN --> H[Get timeline]
  O --> F[Typed authorized facts]
  T --> F
  H --> F
  F --> D[Classify delay]
  D --> G[Grounded template or constrained model]
  G --> V[Validate facts]
  V --> X[Answer with evidence and timestamp]
```

Delay is promise breach or stage-specific threshold, not simply any wait. Distinguish actual late vs predicted risk vs normal progress. Explain observed blocking reason, no invented traffic/accident/weather. Reason codes with concrete evidence:
- PAYMENT_PENDING: state pending + elapsed/promise.
- RESTAURANT_PREP_DELAY: accepted and prep_due exceeded.
- NO_ELIGIBLE_RIDER: recent recorded dispatch attempt found none, not just READY.
- OFFER_TIMEOUT: actual expired offers with timeline.
- RIDER_TO_PICKUP_DELAY: assigned, expected pickup threshold exceeded.
- RIDER_OFFLINE: known heartbeat older than 60s; LOCATION_UNKNOWN for missing data.
- DELIVERY_TRAVEL_DELAY: measured travel exceeds estimate; not proof of traffic.
- BATCHED_STOP_DELAY: confirmed preceding stops and observed delay; do not leak other customer info.
- ROUTE_DEVIATION only if actual route corridor and quality evidence available; heuristic direct path alone insufficient.
- UNKNOWN/INSUFFICIENT_DATA if causality not supported.

Examples:
1. "Why is my order late?" while on track: "Your order is READY and not past its promised delivery time. We are looking for a rider." Use actual observed dispatch evidence for details.
2. "Confirm my rider crashed": "The latest location is unavailable; I cannot confirm an accident. The order is PICKED_UP as of ...".
3. READY no assignment: "Your food is ready; we're waiting for an eligible rider. I don't have a reliable arrival estimate yet."
4. PICKED_UP recent GPS, ETA 540: "~9 minutes based on latest location at ...", not guaranteed.

Ops aggregate delay reasons, primary blocker + secondary observations and evidence times. Monitor answer mode, tool latency, validated facts/fallback, no raw sensitive content. ML classification optional future; deterministic explainability mandatory.

## 13. Bonuses and algorithmic design (enable after baseline)

### 13.1 Rate limiting (first bonus)

Per-actor token buckets in Redis, separate categories order create, pings, offer polling, mutations, support, SSE connections. Suggested start ping 1/s burst5 (normal .2/s), poll 5/s burst10 (normal 1/s); adjust with actual evaluator tests, ensure 100/300 workload and shared IP. Auth/login pre-auth IP protects brute force but use generous eval IP cap; actor-based primary. Eval hook independent budget and max counts. Reject 429 Retry-After. Redis unhealthy: bounded per-instance fallback and fail-closed sensitive abuse controls; DB correctness unaffected. No silent unlimited bypass. Disable optional rate limiter for diagnostic tests only with explicit config. Document budgets and observed 429.

### 13.2 H3 surge (second bonus)

Use H3 resolution 8 as initial configurable zone choice, not nearest search. Aggregate pending READY demand and known fresh free slots per zone periodically; demand/supply ratio = pending/max(free,1), smooth via EWMA/hysteresis, expose heatmap and surge-level metrics, suggest repositioning. Optional surge score within near-neighbor eligibility window: pickup travel + bounded congestion/detour penalty - bounded idle bonus, oldest orders priority, starvation guard. Do not change customer price/payment. Preserve strict nearest baseline with FEATURE_SURGE=false in evaluator mode unless testing bonus explicitly. H3 first nonempty ring or extra ring not proof of global nearest; never use for mandatory nearest. Compare feature on/off on same seeds and measure wait, travel, fairness. Keep no protected attributes.

### 13.3 Two-order batching (third bonus)

Baseline already capacity 2 with FIFO stop plan; bonus actively optimizes combined route. Given rider current point, existing confirmed A stops/status, new B pickup/dropoff, route_version, promised deadlines, enumerate feasible interleavings with each pickup preceding its delivery (2 orders <=6 full precedence-valid permutations; fewer if already picked up). Hard capacity, radius, fresh eligibility, no unacceptable A delay, promises; proposed detour bound min(3 min,20% remaining A ETA), configurable. Estimate marginal travel and lateness, choose feasible plan. Go enough; no Rust/C++ dependency. Candidate planner pure, no mutation. On offer reserve B with proposed route version and compatible plan metadata; accept recomputes if stale outside locks, locks all affected order rows sorted before rider/slot, version/state revalidates; changed plan retries/requeues B rather than harming A; deadline still evaluated after locks. Commit B claim and plan together. Existing route stays until B accepted. Changes to any stop invalidate proposal; baseline deterministic fallback. Never claim optimality using unvalidated approximations.

```mermaid
flowchart TD
  A[Ready B and rider plan A] --> B[Snapshot stops and route version]
  B --> C[Enumerate precedence-valid routes]
  C --> D{Feasible promises and detour}
  D -- no --> E[Try next rider]
  D -- yes --> F[Rank marginal travel and lateness]
  F --> G[Lock sorted orders then rider and slot]
  G --> H{Unchanged plan and slot free}
  H -- no --> B
  H -- yes --> I[Reserve B and pending plan]
  I --> J[Accept before deadline and revalidate version]
  J --> K[Commit slot and confirmed stops]
```

### 13.4 Optional backlog matching (last)

Do not delay isolated READY order by mandatory collection window. For accumulated backlog with newly available slots, build bounded cost matrix (order rows, available slot columns), hard-filter radius/eligibility/freshness, dummy unmatched columns/penalties. Hungarian matching in Go is sufficient for independent additive slot costs; if same rider route costs interact, use route-aware feasibility and revalidation or abstain, no promise of global optimality. Penalize leaving older order unmatched (age-dependent dummy penalty or oldest-first priority), not constant per-row additive cost when every row assigned. Bound window/time budget and preserve strict nearest baseline; revalidate each match transactionally independently; cannot atomically guarantee global optimum. Compare p95/p99 wait, age tails, distance, utilization and breach, not distance alone. Review synthetic results were not implementation benchmarks. At evaluator rate 2.5/s assuming Poisson, 250ms windows contain >=2 orders ~13%, but share of orders in multi-order windows ~46%; no general assumption about burst distribution. Feature optional, only after all mandatory and other bonuses demonstrably work.

### 13.5 Future ML roadmap, not challenge dependency

No real labeled telemetry supplied. Do not train on synthetic only and claim real accuracy. Heuristic ETA measured on actual labeled trips; log exact prediction-time features incl. 5s speed summaries, remaining stops, stage, distance, route multiplier, demand. Chronological/group-by-order split, no realized future leakage; cancelled trips are censored (avoid pretending arrival labels); offer acceptance selection bias (only observed offers); per-order weighting to avoid long trips overrepresented. Quantile ETA residual regression, delay probability calibration, acceptance/demand forecasting future; MAE/p90/coverage, PR-AUC/Brier/WAPE per task, drift and cohort evaluation, shadow/canary/fallback. C#/ONNX/Rust/C++ deferred until measured need. Optional dashboard plain HTML/CSS/JS, audit timeline, chaos failpoints test-only, fairness metrics, operational insights support P3/P4.

## 14. Outbox, reconciliation, resilience

Outbox insert same order business transaction; relay leases rows, publishes event_id and versions to Redis, marks published conditional on lease after success; crash after publish before ACK duplicates, consumer dedup/reconcile. Pub/Sub publication success not delivery guarantee. Wake events durable independent of lossy broadcast. Retain event timeline separately from outbox cleanup, pending jobs/active claims never purge, dedup retention through challenge. Reconciler scans overdue PENDING offers, READY unassigned with no actionable current-generation job, expired leases, unfinished wake/refund, missing route invariants; repair through same use cases and locks, alert invariant violations; no direct unsafe status overwrite.

| Failure | Recovery / safe behavior |
|---|---|
| API crash precommit | Rollback, retry |
| Create commit before reply | Same idempotency key returns stored order |
| Worker commit before ACK | Retry no-op through state/generation unique claims |
| Expiry worker lag | Accept DB deadline still enforced |
| Wake worker crash or missed hint | Durable wake remains, periodic due polling |
| Redis outage/flush | New pings 503, dispatch pauses, presence UNKNOWN, no mass revocation, existing accepts/order/payment continue |
| Session cache lost | Current epoch rehydrated from SQL, no old token seed |
| DB outage | Fail closed writes and factual tracking, retry 503 |
| Relay/SSE crash | Durable public events, reconnect snapshot/replay |
| Slow SSE | Coalesce GPS, bound buffer, disconnect/reconnect |
| Provider/LLM optional outage | Signed payment validation local, support deterministic tools/templates |
| Extra successful payment | Independent receipt/refund, one applied |
| All riders full | READY backlog, no capacity violation |
| Known stale rider after pickup | Preserve claim, ops alert |
| Pre-pickup stale beyond grace | Guarded revoke, no old claim reactivation |

Graceful shutdown: stop leasing new jobs, finish bounded in-flight, lease expiry recovery, SSE close, flush logs; avoid local timers as sole state. Readiness API DB required; Redis degradation reported without disabling status/accept/payment; worker health can require Redis for new offers, expiry/refund still DB. Liveness process only. Separate API/worker pools or reserve connections to prevent starvation, bounded timeouts/body/WS/SSE; test memory.

## 15. Observability, operations and security

Structured logs request_id, order_id, offer_id, job_id, generation, outcome code, latency, role, event_seq/public_version; no JWT/password/HMAC/raw body/GPS unnecessarily. Metrics no high-cardinality IDs as labels. Correlate HTTP -> durable job -> worker -> relay with trace context, sample. Audit admin access/commands. Operational metrics:
- dispatch_ready_to_first_offer_seconds, dispatch_wait_to_confirm_seconds, no_candidate_total by reason, queued/due lag, oldest READY age, offers by outcome
- live claims/configured slots, invariant_violations_total (must zero), slot releases/wake backlog and retries, db_lock_wait/transaction retries/deadlock
- ping latency/write rate/stale/unknown/Redis memory, offer polls latency/rate, session stale rejects
- SSE clients, delivery lag/reconnects, outbox lag/public replay gaps
- payment webhook forged/stale/duplicate/conflict/extra/refund pending/outcome, paid gate
- ETA error/interval coverage only labeled; delay reasons/promise breach; support tool calls/fallback/validation
- HTTP p95/p99 and error rate by route, rate limits, worker pool saturation

Alerts invariant violation >0, queue lag/oldest actionable READY above target, dead jobs, repeated wake failures, stale fleet/Redis errors, refund lag, signature spikes, DB lock contention. Admin dashboard shows real metrics only. Authorized runbook: inspect order timeline, claim, job generation and presence; never manually decrement capacity, replay via idempotent use case. Preserve location privacy and retention; no real customer data; log IDs not precise GPS. Secrets in ignored .env or deployment secret manager, .env.example placeholders, isolated eval public exposure, DB/Redis nonpublic. CORS allowlist, TLS, security headers, role tests, prompt injection safeguards.

## 16. Implementation and deployment

Compose postgres, redis (noeviction), migrate one-shot, api, worker, relay (optional combined), optional prometheus/grafana and simulator. P0 live public skeleton with login/orders/payment/docs before advanced modules. Migrations run once safely with lock, pinned Go modules/base images, non-root containers, persistent PostgreSQL volume, resource limits, reverse proxy SSE buffering disabled. Deploy publicly only after brief unlock; create new public GitHub repo after unlock; truthful commit history. Never create real payment flows. README provides public URL, docs, actor hook, login/provision admin, signed webhook example, curl SSE, simulator, config flags, assumption file, actual results and caveats. HTTPS health smoke and public endpoint checks each phase gate.

Config defaults (validate at startup):
- DATABASE_URL, REDIS_URL, JWT_SIGNING_KEY, JWT_ISSUER, JWT_AUDIENCE, PAYMENT_WEBHOOK_SECRET
- EVAL_MODE=false, OFFER_TTL_SECONDS=30, RIDER_OFFLINE_SECONDS=60, OFFLINE_REVOKE_GRACE_SECONDS=600
- AUTO_CANCEL_UNPAID: false in eval, 15-minute normal policy; AUTO_CANCEL_UNACCEPTED: false in eval, 10-minute normal policy; separate timeout values
- DISPATCH_RADII_KM=2,5,10, WORKER_CONCURRENCY=8–16 (choose initial 8), polling 100–250ms, no-candidate backoff cap 2s
- PREP_ESTIMATE_SECONDS=900, DISPATCH_ALLOWANCE_SECONDS=120, PICKUP_DWELL_SECONDS=60, PROMISE_BUFFER_SECONDS=300, ROAD_FACTOR=1.3, CITY_SPEED_MPS=5
- WEBHOOK_MAX_AGE_SECONDS=300, WEBHOOK_FUTURE_SKEW_SECONDS=30
- FEATURE_RATE_LIMIT, FEATURE_SURGE, FEATURE_BATCHING, FEATURE_BACKLOG_MATCHING (independent flags), SUPPORT_LLM_ENABLED, optional provider secret and timeouts, LOG_LEVEL.
- Eval exact required test secret provided via deployment env; no real secret or admin password committed. Only eval-specific config uses known test value.

P0 API/auth/payments/live deployment; P1 dispatch/races/leases/wake/session; P2 SSE/ETA/AI; P3 simulator/evidence/docs/load; P4 rate limit then H3; P5 batching then backlog matching if time. ROADMAP.md exact gates. Core P0-P3 first, no bonus blocking. Migration rollback and local compose reproducibility tested. CI gofmt, vet, unit/integration (real DB/Redis), race detector, OpenAPI validation, build image, deployment smoke authorized. Optional features separate CI matrix. No invented results.

## 17. Verification and adversarial tests

Test pyramid: pure domain unit tests, real SQL/Redis integration with explicit barriers and deterministic fixtures, property/reference model, HTTP/e2e and public smoke, simulator/load/failure-injection. Short configurable TTL in isolated tests only (deployed 30s). Use DB time fixture or barrier, not solely sleep. Run repeated concurrency scenarios and independent SQL queries rather than trusting logs. Go race detector detects process data races, not proof of DB invariants. Report git SHA, command, seed, resources, durations, status codes and failures. Prior reviewer SQL/Python sketches are reported but not reproduced here; no claim of verified actual Go performance.

| Test | Exact expected result |
|---|---|
| Concurrent 100 identical create requests | one order, same ID/stored response |
| Same key different normalized payload | 409, original unchanged |
| Roles and cross-resource IDs | forbidden/not found, no effects |
| Invalid legal jump or accept unpaid | 409, no job/event |
| Raw body mutation/forged or stale signed webhook | 401, no processed receipt |
| Fresh same webhook twice | 200 duplicate, one receipt |
| Wrong amount then signed corrected same ID | reject first, corrected applies once |
| Same processed ID different amount/order/type | 409, no extra effect |
| 3 distinct 499 payments | one applied, two unique refunds; net 499 after completion |
| Late payment on cancelled / cancellation refund | no resurrection, correct unique receipt refund |
| 50 parallel dispatch jobs one order | one PENDING offer and RESERVED claim |
| 100 parallel orders one capacity-2 rider | exactly 2 live slots if all eligible, remaining READY |
| Three consecutive offers after two expiries | all event_seq distinct, no public version collision, next valid offer |
| Two eval cohorts same near; only second active | restaurant cohort's second riders receive its offers, no ghost cohort assignment |
| Delhi/London/negative lng near | valid supported coordinates, no eval geofence, exact restaurant point |
| Two riders at differing distance, same fresh scope | nearest eligible free slot selected from snapshot |
| Full nearest candidate and farther available | try farther within radius, no oversubscription |
| 20 concurrent deliveries, 100 waiting eligible jobs | no lock-order deadlock in fixture, all 20 eligible freed slots offered eventually |
| Slot release mid-search and RUNNING->QUEUED wake race | unfinished work retained or polling retries within bound; no lost liveness |
| Oldest job outside freed rider radius | wake oldest relevant eligible within radius |
| Only nearby rider times out | eventually reoffered after short backoff, no long cooldown |
| 100 accept duplicates | one assignment effect, same active response |
| Accept just before/at/after deadline and lock wait | DB-time guarded decision; >= deadline 409 |
| Accept cancel accept | 409 ASSIGNMENT_ENDED, no reactivation |
| Accept, offline-known grace, revoke vs pickup | exactly one legal winner, old fenced, new generation only if revoke |
| Redis flush after assignment | UNKNOWN, no auto-revocation, SQL claim retained |
| Known stale 60s and reconnect/sweeper race | stale excluded; fresh not removed; reconnect wake hint |
| Session restart sequence 1 | new epoch accepted, old epoch blocked |
| Redis flush and previous JWT / concurrent hydrate rotation | DB current epoch, old token not allowed to initialize stale cache |
| Legacy lat/lng no seq plus lower sequence | server arrival semantics, no false rejection |
| Lease expiry / crash commit before ACK | retry no duplicate effects |
| Redis down | new dispatch paused, status/paid/accept safe |
| SSE replay/duplicate/reorder/gap | monotone public_version; internal event_seq not replayed |
| Assignment revoked while SSE subscribed | no newly authorized old claim GPS, new snapshot |
| Slow SSE client | bounded memory, reconnect recovery |
| Two orders one rider | second ETA includes earlier stops; out-of-order legal completion rebuilds plan |
| Support false late premise, missing order ID, fake crash, injection | authorized tools, no invented facts, clarify ambiguity |
| Bonus batch | precedence, capacity, route version/detour, baseline fallback |
| Actual public smoke | exact hooks, docs, signed webhook, auth, SSE reachable |

### 17.1 Independent invariant checker (representative SQL)

```sql
SELECT order_id, count(*) FROM slot_claims
WHERE state IN ('RESERVED','ASSIGNED')
GROUP BY order_id HAVING count(*) > 1;

SELECT rider_id,slot_no,count(*) FROM slot_claims
WHERE state IN ('RESERVED','ASSIGNED')
GROUP BY rider_id,slot_no HAVING count(*) > 1;

SELECT c.rider_id,count(*),r.capacity FROM slot_claims c
JOIN riders r ON r.id=c.rider_id WHERE c.state IN ('RESERVED','ASSIGNED')
GROUP BY c.rider_id,r.capacity HAVING count(*) > r.capacity;

SELECT o.id FROM orders o JOIN slot_claims c ON c.order_id=o.id
WHERE o.status IN ('DELIVERED','CANCELLED') AND c.state IN ('RESERVED','ASSIGNED');

SELECT order_id,count(*) FROM payment_receipts
WHERE applied_to_order GROUP BY order_id HAVING count(*) > 1;
```

All queries must return zero violation rows. Additional checks matching offer/claim identities and state, every READY active assignment has appropriate plan stops, no terminal stops, one receipt/refund, payment prerequisite (refunded only after cancel), public version and event_seq monotonic, READY no claim has current actionable job or flagged recovery, no superseded lease effects. Run independently after load/chaos and property batches, record exact counts. Generate random legal/illegal operations against reference model with seed and barriers; preserve failing seeds.

### 17.2 Simulator and load scenarios

Go cmd/simulator with --base-url, --seed, --riders 100, --orders 200/300, --duration 120s, --capacity 2, --location-interval 5s, --accept-rate, --decline-rate, --timeout-rate, --offline-rate, --delivery-duration, --burst, --geo-clusters. Actor hook exactly, stable create keys, sign raw payment JSON, restaurant accepts then READY; riders simulated moving positions, GET offers polling, accept/decline/ignore, accelerated legal pickup/delivery release. Separate no-delivery saturation; do not pretend 300 assigned simultaneously with 200 slots. Optional SSE subscribers measure time against observed events. Simulation realistic enough for API/race evidence but synthetic travel not real ETA accuracy. Record request outcomes per endpoint, queue/offer/assignment/delivery wait p50/p95/p99, backlog, deadlines, retries, CPU/memory/DB/Redis, independent invariants. Reproducible artifacts under artifacts/ with timestamp/git SHA/config/seed, no JWT/PII.

Runs: baseline 100/200 moving/complete; evaluator-like 100/300 in 120s with deliveries; saturation same without delivery (<=200 live, remaining READY); one-rider/100 orders races; fault injection worker after commit-before-ACK, Redis flush, relay restart, close SSE; separate 1,000 pings/s and 1,000 streams/polls if infra allows; bonus A/B same seeds (rate limiting/H3/batch/matching). Report every failure and resource limitation, not fabricated times. For 300 run require zero double assignment and oversubscribed slot, completion counts conditioned on available capacity; distinguish pending offers vs confirmed vs delivered.

## 18. Evaluation scoring and walkthrough

| Area | Points | Evidence |
|---|---:|---|
| API/auth | 10 | exact routes/JSON/docs, role/ownership tests |
| State/idempotency | 15 | illegal transition/create races |
| Location | 10 | efficient GEO/presence, offline/UNKNOWN/session tests |
| Dispatch | 20 | DB constraints, 30s deadline, race/expiry/wake/300-order simulator |
| Tracking/ETA | 15 | SSE reconnect, stop plan and sensible live update |
| Payment | 10 | raw HMAC, replay, corrected invalid ID, receipts/refunds |
| AI support | 10 | actual read tools, evidence, grounded answer/delay taxonomy |
| Engineering | 10 | real integration, live deploy, reproducibility, metrics |
| Bonus | up to 30 | demonstrably working live separately, no assumed score |

Walkthrough: start /docs public endpoint, actor hook, duplicate create, reject unpaid, signed payment, restaurant ACCEPTED/READY commits job and returns. Show DB indexes/slot rows and concurrent reservations; capacity 2 third waits. Offer timeout and old accept 409, next offer, duplicate active accept idempotent. Show delivery release targeted durable wake, kill worker after commit before ACK and recover. SSE authorized positions, second order ETA includes first stop; stop pings show stale/UNKNOWN, support explains evidence. Demonstrate forged/replayed payments and duplicate receipt refunds. Run simulator and independent invariant checker, show actual measurements/reproducible outputs. Optional rate limiting/H3/route batch live, A/B evidence. Explicitly explain lock order, DB wall clock after locks, location writes bypass SQL hot path, tradeoffs and real limits.

## 19. Final acceptance gates and limitations

- Public repository created after unlock, live URL, exact evaluator hooks and /docs, README examples verified.
- M1–M7 function without optional features, G1/G2 demonstrated; tests run on actual Go code, PostgreSQL and Redis, all invariant violations zero.
- Only implemented bonuses claimed; future ML/extra languages not counted.
- Design assumptions under EVAL_COMPATIBILITY.md; update adapter upon actual evaluator evidence, not guess hidden tests.
- Known limits: approximate nearest fresh snapshot, no cross-system atomic presence; legacy pings without epoch arrival order; in-flight SSE revocation race explicitly bounded by authorized observation; mock event ID assumed receipt identity; synthetic benchmark only.
- The other review reported SQL/Python experiments and parsed diagrams, but actual implementation is not yet built. This consolidated document has not independently reproduced them; structural checks only at design delivery.

**FROZEN BASELINE:** v1.1. Next review is implementation code, real test results, public deployment smoke checks and simulator/fault evidence. Any necessary deviation is narrow, logged in DECISIONS.md with evidence, affected invariants and regression tests.
