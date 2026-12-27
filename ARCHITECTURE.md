# Tomato Live: architecture

This page gives the shape of the system in one read: the components, how a request flows, the data model and the main trade-offs. The full baseline is [docs/design_doc_v1.1.md](docs/design_doc_v1.1.md), module boundaries and transaction contracts are in [SYSTEM.md](SYSTEM.md), and each decision with its evidence is in [docs/DECISIONS.md](docs/DECISIONS.md).

## 1. Components

```mermaid
flowchart LR
  subgraph clients[Clients]
    EV[Evaluator / curl]
    WEB[Web app<br/>React SPA, optional]
    PSP[Payment provider<br/>mock, signed webhook]
  end

  subgraph edge[Edge]
    CADDY[Caddy<br/>TLS, only public ports 80/443]
  end

  subgraph app[One Go binary: tomato]
    API[api<br/>stateless HTTP + SSE<br/>N replicas]
    WK[worker<br/>dispatch, 30 s expiry, wakes,<br/>refunds, outbox relay, reconciler]
    MIG[migrate / provision-admin<br/>one-shot]
  end

  subgraph data[Internal network only]
    PG[(PostgreSQL 17<br/>transactional authority)]
    RD[(Redis 7, noeviction<br/>GEO positions, presence,<br/>session seq, pub/sub, rate buckets)]
  end

  subgraph opt[Optional, profile B only]
    VROOM[VROOM solver]
    OSRM[OSRM routing]
    PROM[Prometheus]
    LLM[LLM provider<br/>Anthropic or GroqCloud]
  end

  EV --> CADDY
  WEB --> CADDY
  PSP --> CADDY
  CADDY -->|/api, /health, /docs, /openapi.json, /track| API
  CADDY -->|everything else| WEB
  API <--> PG
  API <--> RD
  WK <--> PG
  WK <--> RD
  MIG --> PG
  WK -.-> VROOM
  API -.-> OSRM
  WK -.-> OSRM
  API -.-> LLM
  PROM -.->|internal /metrics| API
  PROM -.-> WK
```

| Component | Role | State |
|---|---|---|
| `tomato api` | Every HTTP route, JWT auth, validation, the order state machine, webhook verification, SSE fan-out, support tools | Stateless; scale horizontally |
| `tomato worker` | Leases durable jobs: dispatch, offer expiry, refunds, auto-cancel, offline revoke; consumes wake events; relays the outbox to Redis pub/sub; reconciler every 10 s | Stateless; safe with several replicas (lease tokens, `SKIP LOCKED`) |
| `tomato migrate` | Versioned, embedded SQL migrations (`migrations/0001…0010`) | One-shot |
| PostgreSQL | **The authority**: orders, payments, capacity slots, claims, offers, jobs, events | Durable |
| Redis | Only data that can be rebuilt: live positions (GEO), heartbeats/presence, session sequence state, SSE notifications, rate-limit buckets, surge snapshot | Rebuildable; loss means `UNKNOWN`, never "offline" |
| Caddy | TLS termination, routing, security headers, SPA fallback; DB and Redis are never published | Config only |

**Layering inside the binary.** Thin HTTP handlers (`internal/transport/http`) call the application layer (`internal/application`), which owns every transaction boundary. The domain (`internal/domain`) is pure Go with no I/O. Infrastructure adapters (`internal/infrastructure/...`) implement its ports; background loops live in `internal/worker`. Wiring is in the composition root (`cmd/tomato/main.go`).

## 2. Main flows

### Order to delivery

```mermaid
sequenceDiagram
  autonumber
  participant C as Customer
  participant A as api
  participant P as PostgreSQL
  participant W as worker
  participant R as Redis
  participant D as Rider

  C->>A: POST /api/orders (Idempotency-Key)
  A->>P: insert order PLACED, payment PENDING
  Note over A: Payment provider → POST /api/payments/webhook<br/>HMAC + timestamp verified on raw body first
  A->>P: receipt applied, payment PAID (one applied receipt per order)
  Note over A: Restaurant → ACCEPTED → READY
  A->>P: READY + DISPATCH_ORDER job in ONE transaction
  W->>P: lease job (SKIP LOCKED, lease token)
  W->>R: GEOSEARCH nearest fresh riders (2 → 5 → 10 km)
  W->>P: lock order → rider → slot; reserve slot claim + 30 s offer (DB clock)
  D->>A: GET /api/riders/{id}/offers
  D->>A: POST …/offers/{offerId}/accept
  A->>P: lock, read clock_timestamp(), accept only if now < expires_at
  A->>P: claim ASSIGNED, offer ACCEPTED, version++
  W->>R: outbox relay → PUBLISH order channel
  A-->>C: SSE order_status / rider_location / eta_update
  D->>A: PICKED_UP, then DELIVERED (releases that exact slot + wake event)
```

- **Offer expiry.** An `EXPIRE_OFFER` job fires at the deadline. It releases the exact claim, bumps the order's dispatch generation and enqueues a new dispatch that tries other riders first. A late accept loses to the clock and gets `409 OFFER_EXPIRED`.
- **Capacity wake.** Every release (delivery, cancel, expiry, decline, revoke) commits a durable wake event in the same transaction. The worker uses it to dispatch the oldest waiting order within that rider's radius and cohort. A short poll (≤ 2 s) and the 10 s reconciler are the backstops.
- **No dispatch in HTTP.** The READY request only commits the status and the job.

### Location and tracking

- Pings write **only to Redis**: GEO position, heartbeat and the optional strict session sequence. No ping writes to PostgreSQL.
- A rider is online while the last heartbeat is under 60 s old, and dispatchable only if the last trustworthy fix is also under 55 s old. Missing Redis data is `UNKNOWN`. Only a rider *known* offline for longer than the 600 s grace loses a pre-pickup assignment.
- SSE streams send the canonical `order_status` from PostgreSQL. Its `id` is the gap-free public `version`, so `Last-Event-ID` replays exactly the missed versions. Redis pub/sub is only a wake-up hint: if a notification is lost, the next snapshot is still correct.

### Support

The server resolves and authorizes the order before any tool runs. Five read-only tools are bound to that order: `get_order`, `get_assignment`, `get_tracking`, `get_timeline` and `classify_delay`. Answers come from typed templates over tool results. An optional LLM may only pick tools and a closed-enum intent; on any provider failure the deterministic path answers and says so (`mode`, `fallback_reason`).

## 3. Data model

PostgreSQL holds every fact that matters for correctness; constraints in the schema enforce the invariants, not application counters.

```mermaid
erDiagram
  eval_cohorts ||--o{ actors : groups
  actors ||--o| customers : "is a"
  actors ||--o| restaurants : "is a"
  actors ||--o| riders : "is a"
  riders ||--|{ rider_slots : "has capacity rows"
  customers ||--o{ orders : places
  restaurants ||--o{ orders : prepares
  orders ||--o| order_idempotency : "keyed by"
  orders ||--o{ order_events : "versioned history"
  orders ||--o{ outbox_events : "publishes"
  orders ||--o{ payment_events : "webhook events"
  payment_events ||--o| payment_receipts : "successful event = receipt"
  payment_receipts ||--o| refunds : "at most one"
  orders ||--o{ payment_rejections : "wrong amount audit"
  orders ||--o{ offers : "dispatch attempts"
  rider_slots ||--o{ offers : "offered slot"
  offers ||--|| slot_claims : "reserves"
  rider_slots ||--o{ slot_claims : "claimed slot"
  orders ||--o{ dispatch_jobs : "durable work"
  riders ||--o{ wake_events : "capacity released"
  riders ||--o{ route_stops : "route plan"
  orders ||--o{ route_stops : "pickup + dropoff"
  orders ||--o{ eta_predictions : "ETA audit"
  orders ||--o{ route_proposals : "batching proposals"

  orders {
    uuid id PK
    text status "PLACED..DELIVERED, CANCELLED"
    text payment_status "PENDING, PAID, REFUND_PENDING, REFUNDED"
    numeric total "numeric(18,2), never float"
    bigint version "public, gap-free (SSE id)"
    bigint event_seq "audit sequence"
    bigint dispatch_generation "fences stale jobs"
    timestamptz promised_at "never changes"
  }
  rider_slots {
    uuid rider_id PK
    int slot_no PK
  }
  offers {
    uuid id PK
    uuid order_id FK
    uuid rider_id FK
    int slot_no FK
    text state "PENDING, ACCEPTED, EXPIRED, DECLINED, CANCELLED"
    timestamptz expires_at "created_at + 30 s, DB clock"
  }
  slot_claims {
    uuid id PK
    uuid order_id FK
    uuid offer_id FK
    text state "RESERVED, ASSIGNED, RELEASED"
    text release_reason
  }
  dispatch_jobs {
    uuid id PK
    text type "DISPATCH_ORDER, EXPIRE_OFFER, REFUND, ..."
    text state "QUEUED, RUNNING, DONE, DEAD"
    uuid lease_token
    bigint expected_generation
  }
```

| Table group | Tables | What the schema guarantees |
|---|---|---|
| Identity | `eval_cohorts`, `actors`, `customers`, `restaurants`, `riders`, `rider_slots` | One role per actor; admins never belong to an eval cohort; `token_version` revokes JWTs; capacity is explicit `rider_slots` rows (1–10), not a counter |
| Orders | `orders`, `order_idempotency`, `order_events`, `outbox_events` | CHECK constraints tie every status to its timestamp; the paid gate (`status` past PLACED ⇒ `PAID`); no cancel after pickup; unique `(order_id, public_version)` keeps versions gap-free |
| Payments | `payment_events`, `payment_receipts`, `refunds`, `payment_rejections`, `mock_payment_provider_refunds` | `provider_event_id` unique; **one applied receipt per order** (partial unique index `uq_applied_receipt`); one refund per receipt with equal amount (composite FK); wrong amounts audited separately without consuming the event id |
| Dispatch | `offers`, `slot_claims`, `dispatch_jobs`, `wake_events`, `route_stops` | **One pending offer per order** (`uq_pending_order_offer`); **one live claim per order** (`uq_live_order_claim`) and **per physical slot** (`uq_live_slot_claim`); accept time < deadline (CHECK); jobs carry lease tokens and generation fences; one unfinished reconnect wake per rider |
| Tracking / bonuses | `eta_predictions`, `route_proposals` | ETA audit trail; batching proposals fenced by the rider's `route_version` |

Migrations are append-only, embedded in the binary, and tested from scratch on every integration run. The 18 invariants (I01–I18) and the SQL that checks each one are in [docs/INVARIANT_MAP.md](docs/INVARIANT_MAP.md) and `tests/sql/`.

## 4. Concurrency rules

- **One lock order everywhere:** orders (sorted) → riders (sorted) → slots (sorted) → offer/claim → route plan. Nothing locks another order after locking a rider.
- **Revalidate under the lock;** the partial unique indexes are the final guard if anything slips.
- **The DB clock decides deadlines.** `clock_timestamp()` is read after all locks; at equality the offer counts as expired.
- **Queue work is separate from business locks.** A job is leased and committed in its own transaction before the order is locked. Jobs are at-least-once, made safe by lease tokens and generation/offer/claim fences.
- **No network I/O while business locks are held** (no Redis, OSRM, VROOM or LLM calls inside those transactions).

Evidence: barrier-driven race tests on real PostgreSQL and Redis under `-race` (the critical set ×5 in CI), an independent SQL invariant checker, and simulator saturation runs (300 orders on 200 slots, 0 over capacity). See [docs/WALKTHROUGH.md](docs/WALKTHROUGH.md) and [docs/P3_RESULTS.md](docs/P3_RESULTS.md).

## 5. Trade-offs

| Decision | Chosen | Alternative not taken | Why / cost | ADR |
|---|---|---|---|---|
| Service shape | Go modular monolith; `api`, `worker`, `migrate` roles of one binary | Microservices | One transaction domain and a simple deploy; the roles still scale and fail independently | D01 |
| Work queue | PostgreSQL durable jobs + outbox | Kafka/RabbitMQ/Redis queue | READY and its dispatch job commit atomically, with no dual-write; costs polling and table growth | D02 |
| Capacity | Physical slot rows + partial unique indexes | An `assigned_count` column | Races cannot overbook and the state is inspectable; costs more rows | D03 |
| Offers | One pending 30 s offer per order, DB deadline | Broadcast to several riders | Simple exclusive reservation; an ignored offer costs up to 30 s of waiting | D04 |
| Lock discipline | Universal sorted order; queue leases outside business locks | Ad-hoc locking | Prevents deadlocks by construction; every code path must follow the order | D05 |
| Event ids | Public `version` separate from audit `event_seq` | One sequence | Offer churn never creates SSE gaps or duplicate ids | D06 |
| Proximity | Redis GEO + SQL free-slot filter + lock revalidation | Pure SQL/PostGIS, or H3 rings for correctness | Fast pings and nearest search; no cross-store atomicity, so PostgreSQL revalidates | D07 |
| Freeing capacity | Targeted durable wake event per release | Shared counter / global rescan | No hot row and no lost wakes; costs one row per release | D09 |
| Redis loss | `UNKNOWN`, `noeviction`, durable session epoch | Treat missing data as offline | A Redis flush never mass-revokes riders or revives old session tokens; tracking is degraded until pings resume | D11, D12 |
| Offline revoke | Only known-offline, only before pickup, after 600 s grace | Revoke at 60 s | Never steals food in transit or reassigns too eagerly; a stuck order can wait up to 10 min | D13 |
| Money | Exact `numeric(18,2)`; evaluator total trusted | float64, guessing units | No rounding errors; taxes and fees are not recomputed | D15 |
| Payments | Raw-body HMAC + timestamp; receipt per event; refund per receipt | Status flag on the order | Duplicate and extra payments are refunded exactly once, auditably | D16–D18 |
| Live tracking | SSE from the PostgreSQL snapshot; Redis pub/sub only as a hint | WebSockets; Redis as the source of truth | Replay is exact and survives lost notifications; costs a DB read per change | D20 |
| AI support | Read-only typed tools, template answers, optional constrained LLM | Free-form LLM answers | No invented status or causes, and no prompt-driven writes; answers read less naturally | D21, D45–D49 |
| Bonuses | Rate limit, surge ordering, batching behind flags, all off by default | Always on | The evaluator path is byte-identical to the baseline; bonuses are measured A/B, not assumed | D24–D26, D35–D38 |
| ML ETA | Deterministic heuristic (optional OSRM legs) | A trained model | The LaDe research closed with no model adopted: the gain did not hold on the second benchmark | D27, D50 |

## 6. Deployment shapes

- **Profile A (evaluator):** `deploy/compose.prod.yaml`. Caddy + api + worker + PostgreSQL + Redis, `EVAL_MODE=true`, every bonus off, `SUPPORT_PROVIDER=none`.
- **Profile B (demo):** adds `deploy/compose.demo.yaml`: VROOM, OSRM, Prometheus, the bonus flags and server-signed demo payments.
- **Managed hosting:** [docs/VERCEL_DEPLOYMENT.md](docs/VERCEL_DEPLOYMENT.md) maps the same two roles onto Vercel (API container + worker daemon) with external PostgreSQL and Redis, without moving dispatch into HTTP.

Details: [docs/RELEASE_PROFILES.md](docs/RELEASE_PROFILES.md), [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md), [docs/DEPLOY_RUNBOOK.md](docs/DEPLOY_RUNBOOK.md).
