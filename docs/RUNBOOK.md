# Operations runbook (P3-08)

**Scope:** the local and self-hosted compose deployment (`deploy/compose.yaml`; production shape in `deploy/compose.prod.yaml`). Public deployment is not authorized yet. When it is, this runbook applies to it unchanged.

**PostgreSQL is the authority.** Redis holds only ephemeral presence, GEO data and the session cache. Every durable action (dispatch, offer expiry, wakes, refunds, outbox) lives in PostgreSQL tables and is retried until settled.

## 1. Health and where to look

| Check | How |
|---|---|
| Liveness / readiness | `GET /health/live`, `GET /health/ready` (readiness reports PostgreSQL and Redis separately) |
| Metrics | `METRICS_ADDR` on each container (`api:9090`, `worker:9090` on the compose network). Optional Prometheus: `docker compose -f deploy/compose.yaml -f deploy/compose.observability.yaml up -d`, UI on `127.0.0.1:9095` |
| Logs | `docker compose logs api worker` (JSON; no JWTs, secrets or PII). `client closed request` (INFO) means the client gave up; it is not a server fault |
| Invariants | `make invariants` (SQL p0/p1) and `DATABASE_URL=… go run ./cmd/invariantcheck` (independent checker). Every violations count must be 0 |
| DB-level accounting | `psql … < scripts/p3/accounting.sql` (read-only) |

## 2. Alerts → action

The alerts are defined in `deploy/observability/rules.yml`.

| Alert | Meaning | Action |
|---|---|---|
| `TomatoQueueStuck` (oldest due job > 30 s) | Worker down, saturated or crash-looping | `docker compose ps worker` and logs. Restart is safe (§3). Leases expire after 30 s and other workers take over. Check `tomato_worker_executions_total{result!="done"}` |
| `TomatoOutboxBacklog` | Relay not publishing; SSE live updates delayed. Streams still reconcile from PostgreSQL every 5 s | Check Redis (`/health/ready`) and worker logs. The relay is at-least-once; duplicates are harmless (version-deduplicated) |
| `TomatoDeadJobs` | A job exhausted its retries | The reconciler (worker, every 10 s) recreates missing or dead dispatch work and overdue expiries. Inspect `SELECT type, last_error, count(*) FROM dispatch_jobs WHERE state='DEAD' GROUP BY 1,2`. Do **not** edit business rows by hand |
| `TomatoHigh5xx` | More than 1% of requests return 5xx | Logs `level=ERROR msg="internal error"` (with request_id). A 503 `TIMEOUT`/`DEPENDENCY_UNAVAILABLE` points at PostgreSQL or Redis |
| `TomatoDBPoolSaturated` | Requests are waiting for a connection | Check `tomato_db_pool_connections{state="acquired"}` against max (default 20 per process), `tomato_db_lock_waiters` and slow statements. Raise `pool_max_conns` in `DATABASE_URL` only with matching Postgres `max_connections` |
| `TomatoRedisFailures` | Redis errors | See §4.2. Tracking shows `tracking_stale` / UNKNOWN. Dispatch pauses for riders with unknown location; it never treats unknown as offline |

## 3. Safe restarts

- **Worker** (`docker compose restart worker`). Graceful stop: leasing stops and in-flight jobs drain (40 s grace). A crash or SIGKILL is also safe: unacked jobs come back when their 30 s lease expires, and lease tokens and generation fences stop a stale worker from settling them (I13). Several worker replicas are safe (`FOR UPDATE SKIP LOCKED`).
- **API** (`docker compose restart api`). `Shutdown` drains HTTP (25 s grace), and tracking streams receive `stream_end SERVER_SHUTDOWN`. Clients reconnect with `Last-Event-ID` and get replay plus a fresh snapshot. Requests in flight during a hard kill may be lost from the client's point of view:
  - order creation is protected by its `Idempotency-Key` (retry with the same key);
  - webhooks are deduplicated by event ID;
  - an accept or status call can simply be retried: a duplicate accept by the same rider returns 200, and repeating a status the order already has is a no-op that returns 200 with no effects.
- **Migrations.** Run `tomato migrate` before starting new binaries. Both api and worker refuse to start when the schema is behind.

## 4. Recovery procedures

### 4.1 PostgreSQL restart

API requests fail with 503 until it is back, and readiness turns red. No business state is lost (Postgres is durable). Jobs and wakes resume from their tables.

### 4.2 Redis outage or flush

**Effects:**
- rider presence and GEO data are gone;
- tracking reports location UNKNOWN (`tracking_stale`), and dispatch finds no candidates;
- **no rider is revoked**: auto-revoke needs known-stale evidence, and missing data is UNKNOWN;
- GPS pings return 503 `LOCATION_UNAVAILABLE` while Redis is down;
- pub/sub fan-out stops, but streams still reconcile every 5 s.

**Recovery:**
- riders' next pings rebuild presence;
- session epochs re-hydrate from PostgreSQL. An old JWT can never seed a session after a flush (I16);
- wakes with unknown presence retry boundedly, and the reconnect hints and polling backstop refill freed slots.

**Action:** restore Redis. Nothing has to be replayed by hand. Redis runs with `noeviction`, so memory exhaustion fails writes loudly instead of silently dropping keys.

### 4.3 Outbox relay crash

Events are published at least once, including when a crash happens after publish and before ack. Subscribers drop versions they have already seen. Nothing needs to be done beyond restarting the worker.

### 4.4 Payment provider (mock) failure

Refund jobs retry with backoff, and one refund per receipt is enforced by its idempotency key (I09). A stuck refund shows up as a non-done `REFUND` job.

### 4.5 ETA provider (OSRM) failure

`tomato_eta_provider_requests_total{result=~"timeout|error"}` rises. ETAs fall back to the deterministic heuristic (`eta_method=heuristic`). No action is needed beyond restoring OSRM.

### 4.6 Support provider failure

Answers fall back to deterministic templates (`mode=deterministic_fallback`, `tomato_support_fallbacks_total{reason}`). Facts still come only from the read-only tools.

## 5. What never to do

- Never edit `slot_claims`, `offers`, `orders.status` or receipts by hand to "unstick" an order: invariants I03–I09 would break silently. Use the API (cancel) or let the reconciler re-create durable work.
- Never shorten `OFFER_TTL_SECONDS` or `RIDER_OFFLINE_SECONDS`. They are contract-fixed (30 s and 60 s), and config rejects other values.
- Never publish PostgreSQL, Redis or the metrics port to the internet. Never enable `EVAL_MODE` outside an isolated evaluator environment.
- Never paste JWTs or webhook secrets into tickets or logs.
