# Deployment (P0-15 / P0-16)

**Status: public deployment BLOCKED: no hosting target has been authorized.** Everything below has been verified **locally only**: a production-shaped rehearsal on one machine, with Caddy issuing a certificate from its own local CA (`tls internal`). No public URL exists. This document lists what an operator needs to provide and the exact steps to deploy and verify once hosting is authorized.

## What gets deployed

`deploy/compose.prod.yaml` runs one stack:

| Service | Role | Network exposure |
|---|---|---|
| `caddy` | TLS termination (automatic ACME certificate) and reverse proxy to `api:8080`. `flush_interval -1` keeps SSE unbuffered. Adds HSTS. | **Only published service**: host ports 80 and 443 |
| `api` | `tomato api` | `edge` (to Caddy) and `backend` |
| `worker` | `tomato worker`: durable jobs (mock refunds, guarded auto-cancel timers; P1 dispatch) | `backend` only |
| `migrate` | `tomato migrate`, one-shot, advisory-locked, checksum-verified | `backend` only |
| `postgres` | PostgreSQL 17.2, persistent volume `pgdata` | `backend` only, **no published port** |
| `redis` | Redis 7.4.2, `noeviction`, no persistence | `backend` only, **no published port** |

`backend` is an `internal: true` Docker network: it has no route to or from the internet. All images are pinned by digest. The app containers run as distroless `nonroot` with read-only root filesystems, all capabilities dropped and `no-new-privileges`.

## Infrastructure requirements (to be provided and authorized by the owner)

1. **A Linux VM** (x86_64 or arm64) with Docker Engine 24+ and Compose v2. Minimum 2 vCPU, 2 GB RAM and 20 GB disk for the evaluator profile (the compose resource limits total about 3 CPU / 768 MB for the app plus PostgreSQL and Redis).
2. **A DNS name** (an A/AAAA record) pointing at the VM. Caddy uses it to obtain a public certificate automatically.
3. **Inbound TCP 80 and 443 open** to the internet (80 is needed for the ACME HTTP-01 challenge and the HTTPS redirect). Nothing else inbound; SSH restricted to the operator.
4. **Outbound HTTPS** from the VM, for ACME and image pulls.
5. **Secrets**, generated on the server and never committed: `POSTGRES_PASSWORD` and `JWT_SIGNING_KEY` (≥32 random bytes, for example `openssl rand -hex 32`). For the **isolated evaluator deployment only**, set `EVAL_MODE=true` and `PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test`. Any other deployment uses `EVAL_MODE=false` and a private webhook secret (the binary refuses the evaluator secret without `EVAL_MODE=true`). The one exception is the optional bonus demo deployment below: it needs `EVAL_MODE=true` for its demo accounts, uses a private webhook secret, and runs on a separate host.
6. **Isolation:** the evaluator deployment must have its own PostgreSQL and Redis (this stack provides both). Do not share them with any other environment.
7. A cost and ownership decision for the hosting provider. **No paid hosting has been provisioned.**

## Deploy (after authorization)

```sh
git clone <repo> tomato && cd tomato            # public repo creation is also pending authorization
cp deploy/prod.env.example deploy/prod.env       # fill in DOMAIN and secrets on the server
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env up -d --build
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env ps
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env logs migrate   # "migrations applied: [...]"
```

Provision an operator admin (never through HTTP):

```sh
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env run --rm \
  -e ADMIN_PASSWORD='<12+ chars>' migrate provision-admin --username ops-admin
```

Upgrades: rebuild, then `up -d`. `migrate` runs first; `api` and `worker` refuse to start if the schema is behind the binary. Migrations are forward-only. Rollback and recovery steps are in [SUBMISSION_CHECKLIST.md](SUBMISSION_CHECKLIST.md#rollback-and-recovery-f3-11).

### Web app (optional)

`compose.prod.yaml` mounts `${FRONTEND_DIST:-../frontend/dist}` read-only into Caddy. Build it with `cd frontend && npm ci && npm run build` before `up`.

- **Routing.** Caddy proxies `/api`, `/api/*`, `/health/*`, `/docs`, `/openapi.json`, `/track` and `/track/*` before the SPA fallback, so the web app can never answer an API, SSE, webhook, evaluator or docs request. `/demo/*` answers `404 DEMO_PAYMENTS_DISABLED` (ADR D42).
- **Without a build,** only the API is served.

### Bonus demo deployment (optional, F3; ADR D43)

Run it on a **separate host** with its own PostgreSQL and Redis, never on the evaluator deployment:

```sh
cp deploy/demo.env.example deploy/demo.env       # replace every value; PRIVATE webhook secret
docker compose -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file deploy/demo.env up -d --build
# optional VROOM engine: BATCHING_ENGINE=vroom VROOM_URL=http://vroom:3000 and add --profile vroom
```

**What the overlay turns on:**
- `DEMO_PAYMENTS`: an owner-only, server-signed mock payment at `POST /api/demo/orders/{id}/pay`. The config refuses it without `EVAL_MODE=true`.
- `FEATURE_RATE_LIMIT`.
- `FEATURE_SURGE_HEATMAP`.
- `FEATURE_BATCHING`, with the exact planner by default.

`FEATURE_SURGE` comes from the env file. The optional `vroom` service joins the internal network only.

**Checks:**
- `docker compose … config` was checked locally for the evaluator profile, the demo profile and `--profile vroom`.
- The demo profile itself has **not** been deployed.

## Public smoke (P0-16, after deployment)

Run from a machine **outside** the server:

```sh
WEBHOOK_SECRET='<the deployment webhook secret>' bash scripts/smoke.sh https://<DOMAIN>
```

The script checks 97 things and prints only status codes and outcomes, never tokens or secrets. It needs `EVAL_MODE=true` on the target (it provisions actors through the hook) and a running worker (it waits for a mock refund to reach `REFUNDED`). It covers: health, `/docs`, `/openapi.json`, the error envelope, the exact actor hook shape and counts, role and ownership checks, order create, byte-identical replay, equivalent-body replay, key conflict 409, GET authorization without existence leaks, the paid gate, forged/stale/modified webhook 401, valid payment, fresh duplicate, event-id conflict 409, extra payment, wrong-amount-then-corrected with the same id, ACCEPTED, paid cancel, refund completion by the worker, a late payment that does not resurrect the order, and the P1 dispatch flow: legacy pings, asynchronous offer after READY, exact offers shape, the real 30 s expiry and redispatch, old accept `409 OFFER_EXPIRED`, accept and replay, pickup, delivery and replays, decline and redispatch, and cancel releasing a pending offer. The dispatch part waits for one real 30 s deadline.

Then record the real URL, the git SHA and the sanitized smoke output under `artifacts/P0/<run>/`, and run the independent invariant SQL on the server:

```sh
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env exec -T postgres \
  psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p0_invariants.sql
```

P0-15/P0-16 may be marked VERIFIED only after these steps succeed against the real public URL.

## Local rehearsal (what was actually verified)

Run on the development machine with `DOMAIN=localhost`, `TLS_DIRECTIVE=tls internal`, `HTTPS_PORT=8443` and generated secrets kept outside the repository. curl verified the certificate chain against Caddy's local root CA (`--cacert`, with revocation checks off because a local CA has no CRL/OCSP; not `-k`). Results: `artifacts/P0/batch-02/prod-rehearsal-tls-smoke.txt` (52/52) and `artifacts/P0/batch-02/prod-rehearsal-exposure.txt` (only Caddy publishes ports, `backend` is internal, host ports 5432/6379 closed, migrations `[1 2 3]` on a fresh volume, worker processed 3 refund jobs, worker SIGTERM exit 0).

This shows the production configuration, image, migrations and env validation work together. It does **not** show public reachability, a real ACME certificate, DNS, or behaviour from an external network.
