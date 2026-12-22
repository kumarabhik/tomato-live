# Tomato Live

Order dispatch and live-tracking backend: a Go modular monolith with PostgreSQL as the transactional authority and Redis for GEO/presence.

> **Status: P0 implemented and verified locally; public deployment, public repository and GitHub CI are pending authorization.** Implemented: health, `/docs` and `/openapi.json`, JWT auth, the EVAL_MODE actor hook, orders (idempotent create, GET, legal transitions with the paid gate, cancellation with refunds), the signed payment webhook with receipts and durable mock refunds, and the job worker. Dispatch, location, offers, accept, tracking and support are P1/P2 and answer `501` after authentication. `READY` answers `501 DISPATCH_NOT_READY` without changing the order until the P1 dispatcher exists. See [ROADMAP.md](ROADMAP.md), [docs/ROUTE_MAP.md](docs/ROUTE_MAP.md) and [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md). There is no public URL.

## Requirements

- Go 1.26.3 (see `go.mod`)
- Docker with Compose v2

## Quickstart (local)

```sh
cp deploy/.env.example deploy/.env      # then replace every value
docker compose -f deploy/compose.yaml --env-file deploy/.env up -d --build --wait
curl -s localhost:8080/health/ready
open http://localhost:8080/docs
```

The stack runs `postgres`, `redis` (`maxmemory-policy noeviction`), a one-shot `migrate`, `api` and `worker`. PostgreSQL and Redis ports bind to `127.0.0.1` only. `bash scripts/smoke_local.sh` runs the end-to-end smoke against it (needs `EVAL_MODE=true` in `deploy/.env`).

### Evaluator actor hook (EVAL_MODE=true only)

```sh
curl -s -X POST localhost:8080/api/eval/actors -H 'Content-Type: application/json' \
  -d '{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}'
```

With `EVAL_MODE=false` (the default), this path returns `404 NOT_FOUND`. The evaluator webhook secret `whsec_aiopen_r2_test` is refused unless `EVAL_MODE=true`.

### Orders and payments

Use tokens returned by the hook (or `/api/auth/login`). Money is an exact decimal JSON number in one opaque unit (`499`, `499.0` and `499.00` are equal; at most 2 decimals; quoted numbers are rejected).

```sh
# create (Idempotency-Key required; same key + same canonical body replays the original 201)
curl -s -X POST localhost:8080/api/orders -H "Authorization: Bearer $CUSTOMER" -H 'Idempotency-Key: k-1' \
  -H 'Content-Type: application/json' \
  -d '{"restaurant_id":"'$RESTAURANT_ID'","total":499.00,"dropoff":{"lat":12.9761,"lng":77.6012},"items":[{"name":"Meal","quantity":1,"price":499.00}]}'

# signed mock payment: X-Signature t=<unix>,v1=hex(HMAC-SHA256(secret, "<t>.<raw body>"))
BODY='{"id":"evt_1","type":"payment.succeeded","data":{"order_id":"'$ORDER_ID'","amount":499.00}}'
TS=$(date +%s); SIG=$(printf '%s.%s' "$TS" "$BODY" | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | sed 's/^.*= *//')
curl -s -X POST localhost:8080/api/payments/webhook -H "X-Signature: t=$TS,v1=$SIG" --data-binary "$BODY"

# restaurant accepts (409 PAYMENT_REQUIRED before payment); customer/restaurant/admin may cancel before pickup
curl -s -X POST localhost:8080/api/orders/$ORDER_ID/status -H "Authorization: Bearer $RESTAURANT" -d '{"status":"ACCEPTED"}'
curl -s localhost:8080/api/orders/$ORDER_ID -H "Authorization: Bearer $CUSTOMER"
```

A fresh redelivery of a processed event is `200` with `"duplicate":true` and no effect. Forged or stale signatures are `401`. The same id with different content is `409`. A wrong amount is `422`, audited, and does not consume the id. Each distinct valid event id is one mock receipt. Only one is applied per order; every other one (and the applied one, on a paid cancellation) is refunded once by the worker. Refunds go through a mock provider ledger: no real money moves.

### Admin (operator-provisioned, never via HTTP)

```sh
docker compose -f deploy/compose.yaml --env-file deploy/.env run --rm \
  -e ADMIN_PASSWORD='<12+ chars>' migrate provision-admin --username ops-admin
curl -s -X POST localhost:8080/api/auth/login -d '{"username":"ops-admin","password":"<...>"}'
```

## Development

| Command | What it does |
|---|---|
| `make deps` | start PostgreSQL + Redis only |
| `make test` | unit tests |
| `make integration` | real PostgreSQL + Redis suite (`-tags integration`; fails if `TEST_DATABASE_URL`/`TEST_REDIS_URL` are missing) |
| `make race` | integration suite under the Go race detector |
| `make concurrency` | barrier-synchronized race suites ×5 under the race detector |
| `make smoke` | end-to-end smoke against the local stack |
| `make invariants` | independent invariant SQL against the local stack database |
| `make lint` | gofmt check + go vet |
| `make up` / `make down` | full local stack |

`TEST_DATABASE_URL` must point at a server where the test user can `CREATE DATABASE`. Each test gets a fresh database, migrated from scratch.

## Configuration

All configuration is validated at startup, and invalid values stop the process. The main variables are `DATABASE_URL`, `REDIS_URL`, `JWT_SIGNING_KEY` (≥32 bytes, independent of the webhook secret), `PAYMENT_WEBHOOK_SECRET`, `EVAL_MODE` (default `false`), `OFFER_TTL_SECONDS=30`, `RIDER_OFFLINE_SECONDS=60`, `OFFLINE_REVOKE_GRACE_SECONDS=600`, `AUTO_CANCEL_UNPAID`/`AUTO_CANCEL_UNACCEPTED` (default on in normal mode, off in eval) with `AUTO_CANCEL_UNPAID_SECONDS=900`/`AUTO_CANCEL_UNACCEPTED_SECONDS=600`, `CORS_ALLOWED_ORIGINS` (exact origins, comma-separated; wildcards rejected; empty disables CORS), `WORKER_CONCURRENCY=8`, and `WEBHOOK_MAX_AGE_SECONDS=300`/`WEBHOOK_FUTURE_SKEW_SECONDS=30`. See `internal/config/config.go`.

`/docs` loads a pinned Swagger UI from unpkg with Subresource Integrity. If the CDN is unreachable, the page falls back to a plain same-origin listing of `/openapi.json`.

## Errors

Every error uses one envelope:

```json
{"error":{"code":"UNAUTHENTICATED","message":"A valid bearer token is required.","request_id":"<uuid>","details":{}}}
```

## Documents

[AGENTS.md](AGENTS.md) · [SYSTEM.md](SYSTEM.md) · [ROADMAP.md](ROADMAP.md) · [docs/design_doc_v1.1.md](docs/design_doc_v1.1.md) · [docs/DECISIONS.md](docs/DECISIONS.md) · [docs/EVAL_COMPATIBILITY.md](docs/EVAL_COMPATIBILITY.md) · [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)
