# Tomato Live — System Specification and Implementation Contract

**Version:** 1.1 frozen baseline.  
**Purpose:** Concise executable mental model for developers and coding agents; not a second competing architecture.  
**Authority:** docs/design_doc_v1.1.md and original challenge brief. Consult ROADMAP.md for sequence, AGENTS.md for operating rules, docs/EVAL_COMPATIBILITY.md for wire assumptions and docs/DECISIONS.md for changes.

## 1. Runtime boundaries

One Go codebase/one image; separate entrypoints or subcommands:
- api: HTTP/JWT/validation/OpenAPI/SSE; no dispatch inside request.
- worker: leases durable jobs, dispatch/expire/refund/revoke/reconcile.
- relay: durable public/internal outbox and targeted wake worker; can share worker process for demo.
- migrate: versioned SQL migration only, safe startup.
- simulator: independent black-box HTTP seeded client, no internal writes.
- invariantcheck: read-only independent SQL validator.

PostgreSQL is canonical for order FSM, payment receipts, slots/claims/offers, durable jobs/leases/events, route stops and session epochs. Redis ephemeral GEO/presence, latest GPS, epoch cache, fanout and rate limits. H3 surge only; no H3 nearest. SSE best-effort fast notifications + canonical durable version reconciliation. Go heuristic ETA; optional external LLM bounded and read-only, disabled/fallback supported. No Kafka, distributed transactions, extra-language service or model training in mandatory path. Optional HTML/CSS/JS.

## 2. Dependency and ownership map

| Package | Owns | Does not own |
|---|---|---|
| domain/order | allowed transitions, roles, state/promise values | HTTP, SQL, dispatch worker |
| domain/money/payment | exact decimals, signature-independent result policy | secret IO, provider network |
| domain/rider/offer | slot claim semantics, deadlines, stop constraints | Redis or SQL details |
| application/orders | create/get/change/cancel use cases, tx boundary | nearest search within HTTP |
| application/payments | verify handler integration, record receipt/refund workflow | arbitrary payment amount conversion |
| application/dispatch | candidate search, reserve/accept/expire/decline/revoke | direct HTTP response encoding |
| application/locations | ping validation, server epoch/session, presence hint | assignment authority |
| application/tracking | snapshots, public event replay, route-aware ETA, access | writing order status |
| application/support | authorized tool calls, delay reasons, factual answer | mutating tools |
| infrastructure/postgres | SQL, UoW, repositories/migrations, DB clock | global process locks |
| infrastructure/redis | Lua location/epoch, GEO query, fanout, optional rate limit | durable claims |
| infrastructure/jobs/outbox | lease, ack, retry, wake/reconciliation | order state shortcuts |
| transport/http,sse | routes, parsing, status/error, stream flow | business decisions |
| cmd | DI composition root, config, process lifecycle | duplicated domain logic |

Ports are narrow typed interfaces at use-case boundary (UoW/repositories, GeoPresence, Clock, ETA, SupportProvider, publisher), not interfaces everywhere. Pass context and deadlines. No cross-module direct SQL table writes beyond defined UoW operations; shared transaction composition in application. Use dependency injection from cmd, no hidden singleton mutable maps as authority. pgx parameterized SQL; exact decimal or scaled integer; timestamps UTC. Keep repo layout as design.

## 3. Canonical wire contract checklist

Routes exact: POST /api/orders (Idempotency-Key); POST /api/orders/:id/status; POST /api/riders/:id/location; POST /api/riders/:id/offers/:offerId/accept; GET /api/riders/:id/offers; GET /api/orders/:id; GET /api/orders/:id/track (SSE); POST /api/payments/webhook; POST /api/support/ask; POST /api/eval/actors env-gated; /docs. Optional /api/auth/login, /api/riders/:id/location/session, decline, admin metrics/timeline, health. Do not rename these or require hidden query/body fields.

Actor hook exact request riders/restaurants/customers integer counts, near lat/lng, rider_capacity; response riders[{id,token,capacity}], restaurants[{id,token}], customers[{id,token}]. Offers exact {"offers":[{"offer_id":"uuid","order_id":"uuid"}]} with actual IDs; empty {"offers":[]}. Order JSON minimum id/status/total. Use actual OpenAPI examples from compatibility doc. Canonical status uppercase. 201 create + original replay, 200 reads/accept/duplicates, 409 conflicts, 401 bad auth/signature, 404 unknown, 403 forbidden, 400 invalid input, 422 semantic amount/location, 429 limit, 503 dependency. All errors {"error":{"code":"CODE","message":"message","request_id":"uuid","details":{}}}. No fabricated success. Public docs and smoke required.

Auth: fixed JWT alg/issuer/audience/exp/subject/role, independent secret, per-resource ownership; admin provisioned separately. Eval hook isolated with EVAL_MODE=true and known test secret only in eval environment. See compatibility doc for fallback body aliases, no geofence in eval, cohort scoping, total semantics.

## 4. Domain types and state ownership

OrderStatus: PLACED, ACCEPTED, READY, PICKED_UP, DELIVERED, CANCELLED.
PaymentStatus: PENDING, PAID, REFUND_PENDING, REFUNDED.
OfferState: PENDING, ACCEPTED, EXPIRED, DECLINED, CANCELLED.
ClaimState: RESERVED, ASSIGNED, RELEASED; release_reason.
Presence: ONLINE (<60s known), OFFLINE (>=60s known), UNKNOWN (missing/unavailable).
JobState: QUEUED, RUNNING, DONE, DEAD.
WakeState: PENDING/leased, CONSUMED, NO_ELIGIBLE_WORK, obsolete/deferred reason.
PublicVersion: monotonic customer-visible changes. EventSeq: monotonic every timeline event; audit-only public_version null. Location sample dimension separate.
Money: exact decimal <=2 fractional digits; canonical numeric equality, bounded; no float64 money. Order total same numeric unit as webhook amount. Mock event ID denotes receipt identity (documented assumption).

State transitions: PLACED -> ACCEPTED only applied paid receipt, ACCEPTED -> READY (insert durable generation), READY -> PICKED_UP (current confirmed claim), PICKED_UP -> DELIVERED (exact release). Cancel only before pickup; terminal immutable except idempotent same-state authorized response. Offer acceptance retains READY. Pending and confirmed both occupy capacity. Assignment ended replay 409; active or delivered same rider 200.

## 5. Mandatory invariants; stop on violation

I01 one customer/key/order; I02 legal paid state transitions; I03 ≤1 live claim & pending offer/order; I04 ≤1 live claim/physical slot and ≤capacity; I05 PENDING exact RESERVED match; I06 ASSIGNED exact ACCEPTED match, READY/PICKED_UP; I07 DB time < expiry and current fence for new acceptance; I08 terminal no live claim/stops; I09 one applied receipt/order, unique valid event/refund per receipt; I10 durable work/wake atomic with business mutation; I11 event/public version and authorized SSE no regression; I12 known fresh snapshot for new dispatch, UNKNOWN never offline proof; I13 stale jobs/leases/generations no duplicate effects; I14 support read-only grounded; I15 custody confirmed pickup rule, no auto revoke after pickup; I16 current durable session epoch and sequence; I17 plan stops appropriate and versioned; I18 invalid signed amount rejection cannot consume successful ID.

Hard database constraints (migration must include full FKs/checks):
```sql
CREATE UNIQUE INDEX uq_live_order_claim ON slot_claims(order_id)
WHERE state IN ('RESERVED','ASSIGNED');
CREATE UNIQUE INDEX uq_live_slot_claim ON slot_claims(rider_id,slot_no)
WHERE state IN ('RESERVED','ASSIGNED');
CREATE UNIQUE INDEX uq_pending_order_offer ON offers(order_id) WHERE state='PENDING';
CREATE UNIQUE INDEX uq_claim_offer ON slot_claims(offer_id);
CREATE UNIQUE INDEX uq_applied_receipt ON payment_receipts(order_id) WHERE applied_to_order;
CREATE UNIQUE INDEX uq_public_order_event ON order_events(order_id,public_version)
WHERE public_version IS NOT NULL;
```

Physical rider_slots PK(rider_id,slot_no); immutable capacity exact rows. order_events PK(order_id,event_seq). Processed event PK provider_event_id; receipt event unique; refund receipt unique. Queue dedup key unique. Outbox event_id unique. Wake release source unique. Never infer free capacity from Redis/counter. Cross-table invariants via UoW and independent checker.

## 6. Transaction matrix and concurrency protocol

Universal lock order: order rows sorted ascending -> rider rows sorted -> slots ascending -> offer/claim -> rider plan rows. Business locks short; no Redis, external model, maps/network calls inside. Queue lease/ack/wake transactions separate, never lock job then order/rider. Use READ COMMITTED, locked revalidation, constraints, bounded lock wait, transient retry. Generation guards obsolete dispatch; lease_token guards ack/retry; exact offer/claim IDs guard accept/release. SQL wall clock clock_timestamp() after locks and immediately at guarded deadline mutation, not NOW or app clock. Deadline equality expired.

| Use case | Read before tx | Transaction writes | External after commit |
|---|---|---|---|
| CreateOrder | parse normalize | customer key insert, order, public event, response | outbox |
| RecordPayment | HMAC raw verify, validate | lock order, event/receipt, applied or extra refund/job, event | response |
| RestaurantAccept | authorized IDs | lock order, paid check, prep_due, public event | relay |
| Ready | authorized IDs | order READY, generation/job/public event | return HTTP |
| Dispatch | GEO candidates + bulk SQL free hints | locked order/generation, rider/slot, offer+reserved claim+expiry job+audit event | notify |
| AcceptOffer | metadata hint | lock all, DB deadline, accept/assign, baseline stops, public event | response |
| Expire/Decline | offer hint | same locks, exact release, gen++, new job+wake, audit | 409 or no-op |
| Pickup | current claim hint | exact fenced READY->PICKED_UP, remove pickup stop, public event | notify |
| Deliver/Cancel | authorized IDs | exact terminal state/release, stops, wake, refund if eligible, event | notify |
| OfflineRevoke | known-stale freshness evidence | READY exact active claim, release+gen+dispatch+wake, remove stops, public event | tracking update |
| Refund | receipt job | receipt/refund idempotent state, event if public changes | no real provider |
| SessionRotate | authenticated rider | durable epoch increment (session path) | cache activate monotone/issue token |

No release by decrement count. ACCEPTED historical offer state immutable after assignment; claim records terminal reason. For route-aware batching lock all affected orders before rider; standard plan changes only rider-owned rows under same rider lock. Never lock a second order after acquiring rider. No-candidate retry same generation; only READY/expiry/decline/revoke advances.

## 7. Wire-to-storage use cases (pseudocode synopsis)

Create: validate and hash normalized semantic request, INSERT unique customer+key, conflict read fresh statement, same hash original response, different 409; create order and response atomic.

Payment: raw HMAC(t+"."+body) constant time, 300s past/30s future, parse exact amount, order lock, existing valid ID same hash 200/no effect, conflict 409, wrong amount rejects separate audit (no processed ID). Insert successful event + receipt, first applies once, extras/late cancelled refund individually, mock refund job. Never auto order ACCEPTED.

Dispatch: lease due job; READY paid current gen no claim; GEO radius 2/5/10 sorted, batch latest/fresh and SQL availability, same cohort; candidate transaction reserves physical slot and 30s offer; expiry in same transaction. Try farther when full, previous expired/declined after short backoff if sole eligible; no reoffer automatically to OFFLINE_REVOKED rider for same order.

Accept: lock exact rows, active accepted replay 200; delivered historical 200; cancelled/revoked 409 ASSIGNMENT_ENDED. Pending must be READY+PAID, RESERVED exact claim and clock<expiry. Update offer/claim/stops/public event; expired pending release and requeue commit then 409.

Wake: durable per free slot release, separate worker selects oldest eligible radius+scope QUEUED job SKIP LOCKED, schedule one earlier + consume event atomically. If no selectable job but ANY relevant unfinished QUEUED or RUNNING, retain/retry; no shared wake counter. Short periodic dispatch polling fallback. Fresh reconnect bounded hint, no per-ping durable churn. Implemented in Batch 5 (D32): `application/wake` + `postgres/wake.go` (final states CONSUMED / NO_ELIGIBLE_WORK / OBSOLETE / DEAD with `outcome_reason`; UNKNOWN presence retried, never offline), RECONNECT hint inserted only on the UNKNOWN/offline→fresh transition and coalesced by a partial unique index; `application/recovery` reconciler (overdue offers via the real Expire use case; dedup-keyed repair of missing expiry/dispatch/wake/refund work, ≤3 reconciler dispatch jobs per generation; health counts).

Location: lat/lng only required eval; server arrival order ignores seq if legacy. Strict sessions authenticated epoch from token, Redis cached current authoritative epoch (cold hydrate SQL, never JWT seed), session-only advisory coordination for rotation/cache fill, monotone activation and sequence. Atomic GEO+last_seen+latest. Keep presence evidence >600s after GEO removal. Missing data UNKNOWN; never revoke from Redis loss. Offline at 60s; revoke pre-pickup only after known 600s grace, current claim and READY. No physical pickup until backend confirms status.

## 8. Tracking, ETA, support

Persist rider-owned baseline stop list (pickup/dropoff per assignment even without batching), append FIFO; actual legal out-of-order status rebuilds remaining stops under rider lock, route_version++. ETA sums current point to target dropoff through preceding stops + dwell, configurable road factor/city speed, stage/prep and promise. No false monotonic ETA, stale/unknown -> null/flag. Do not expose other customer's route coordinates.

SSE authorized snapshot-first with subscribe/buffer, public event id=orders.version, event_seq internal only. Replay visible order_events by public_version, gap -> canonical snapshot; location transient no durable ID, assignment fence and current authorization before coalesced send. Redis pubsub lossy, periodic DB reconciliation. Bound per-client buffers/streams, keepalive, expiry, terminal close. No long-lived JWT in URL. On Redis failure stale/unknown; DB failure no guessed facts.

Support: authorize and resolve explicit order or sole/latest active per policy, clarify ambiguity. Execute typed get_order/get_assignment/get_tracking/get_timeline/classify_delay; principal/order bound server side. Templates default, optional model uses tools and validated structured facts, timeout/fallback. Return redacted actual tool_calls/evidence/as_of, status, ETA nullable and reason codes. Correct false late premise, unknown accident; no invented causality, no raw prompts/PII. Stable promised_at and prep_due. Ops reason metrics.

## 9. Configuration and local workflow

Use design defaults; validate env at startup, separate test/eval normal config. Mandatory EVAL_MODE=false default; eval env true + whsec_aiopen_r2_test, OFFER_TTL_SECONDS=30, RIDER_OFFLINE_SECONDS=60, OFFLINE_REVOKE_GRACE_SECONDS=600. AUTO_CANCEL_UNPAID/AUTO_CANCEL_UNACCEPTED off eval (normal 15m/10m guard). No-candidate cap ~2s healthy, bounded workers and pools. Redis noeviction. Feature flags RATE_LIMIT/SURGE/BATCHING/BACKLOG_MATCHING independent, baseline nearest off bonuses. SUPPORT_LLM_ENABLED optional, no secret committed. Actual env names align config and OpenAPI/README.

Proposed Makefile/CI commands (implement before claiming available):
```text
make up       # compose DB, Redis, migration, api/worker/relay as implemented
make test     # go test ./...
make integration
make race     # go test -race with real-dependency suite where applicable
make lint     # gofmt check, go vet, OpenAPI validate
make smoke    # black-box deployed/local route tests
make invariant-check
make sim
make down
```

Evidence record command/exit code, commit, seed, resource limits, full pass/fail; simulator actual 100/200, 100/300/120s with deliveries, no-delivery saturation; <=200 live claims if capacity2. SQL invariant checker independent, not app counter. SLOs targets, never results unless run. Readiness DB and Redis degradation, live process only, graceful lease recovery. Expose metrics/logs with redaction and no cardinality explosion. Deploy P0 publicly after unlock and authorization, no public DB/Redis, TLS/SSE proxy buffering off.

## 10. Technical non-goals

No exact real-world routing guarantee, no globally atomic Redis+SQL presence, no exactly-once pubsub, no real financial provider, no restaurant handover absent backend confirmation, no automatic reassignment after pickup, no fabricated ETA model quality, no Kafka/K8s/Rust/C++/C#/ONNX services for mandatory, no bonus before baseline gates, no exact hidden evaluator schema claim. The challenge protocol takes precedence when clarified; document narrow deviations and regression evidence, do not reopen design.
