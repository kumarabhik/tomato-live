# Tomato Live

Order dispatch and live-tracking backend: a Go modular monolith with PostgreSQL as the transactional authority and Redis for GEO/presence.

> **Status: P0 in progress.** Implemented so far: health, `/docs` and `/openapi.json`, JWT auth with login for provisioned actors, the EVAL_MODE actor hook, and the full P0 schema. Other contract routes answer `501 FEATURE_NOT_READY` after authentication. See [ROADMAP.md](ROADMAP.md) for verified status and [docs/ROUTE_MAP.md](docs/ROUTE_MAP.md) for route coverage. There is no public deployment yet.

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

The stack runs `postgres`, `redis` (`maxmemory-policy noeviction`), a one-shot `migrate`, and `api`. PostgreSQL and Redis ports bind to `127.0.0.1` only.

### Evaluator actor hook (EVAL_MODE=true only)

```sh
curl -s -X POST localhost:8080/api/eval/actors -H 'Content-Type: application/json' \
  -d '{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}'
```

With `EVAL_MODE=false` (the default), this path returns `404 NOT_FOUND`. The evaluator webhook secret `whsec_aiopen_r2_test` is refused unless `EVAL_MODE=true`.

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
| `make lint` | gofmt check + go vet |
| `make up` / `make down` | full local stack |

`TEST_DATABASE_URL` must point at a server where the test user can `CREATE DATABASE`. Each test gets a fresh database, migrated from scratch.

## Configuration

All configuration is validated at startup, and invalid values stop the process. The main variables are `DATABASE_URL`, `REDIS_URL`, `JWT_SIGNING_KEY` (≥32 bytes, independent of the webhook secret), `PAYMENT_WEBHOOK_SECRET`, `EVAL_MODE` (default `false`), `OFFER_TTL_SECONDS=30`, `RIDER_OFFLINE_SECONDS=60`, `OFFLINE_REVOKE_GRACE_SECONDS=600`, and `AUTO_CANCEL_UNPAID`/`AUTO_CANCEL_UNACCEPTED` (default on in normal mode, off in eval). See `internal/config/config.go`.

## Errors

Every error uses one envelope:

```json
{"error":{"code":"UNAUTHENTICATED","message":"A valid bearer token is required.","request_id":"<uuid>","details":{}}}
```

## Documents

[AGENTS.md](AGENTS.md) · [SYSTEM.md](SYSTEM.md) · [ROADMAP.md](ROADMAP.md) · [docs/design_doc_v1.1.md](docs/design_doc_v1.1.md) · [docs/DECISIONS.md](docs/DECISIONS.md) · [docs/EVAL_COMPATIBILITY.md](docs/EVAL_COMPATIBILITY.md)
