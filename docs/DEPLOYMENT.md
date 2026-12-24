# Deployment procedure (R1-06; supersedes the P0-15/P0-16 draft)

**Status: nothing is deployed.** No hosting provider, domain, repository or credentials have been authorized. Every step marked *(authorization)* needs the owner's explicit approval first.

What has been verified is local only. Both release profiles were rehearsed on one machine with the release image, behind Caddy over TLS. Caddy used its own local CA (`tls internal`), so this is not a real ACME certificate. Results: `artifacts/release/R1/gate/`.

The two profiles, their components and their environment variables are defined in [RELEASE_PROFILES.md](RELEASE_PROFILES.md). This document is the procedure.

## 1. What the platform must provide (any provider)

The procedure assumes **one Linux VM running Docker Compose**. It is the simplest target that meets every requirement below, and it is exactly what was rehearsed. A container platform (managed PostgreSQL and Redis, two long-running services) also works, but only if it meets every row:

| Requirement | Why | VM + Compose |
|---|---|---|
| **Persistent processes.** The API and the worker run continuously; no scale-to-zero or request-scoped functions | The worker leases durable jobs (dispatch, 30 s offer expiry, wakes, refunds). SSE streams stay open up to 1 h | yes (`restart: unless-stopped`) |
| **Long-lived HTTP streaming.** HTTP/1.1 chunked responses are not buffered, and the idle timeout is ≥ 60 s at every proxy or load balancer | SSE sends a heartbeat every 15 s; a stream lives up to 1 h, capped by token expiry | Caddy `flush_interval -1` |
| **Authenticated SSE.** The `Authorization` header passes through unchanged; no token is put in a URL | Tokens in query strings are refused (401) | yes |
| **Durable PostgreSQL 17** with backups. The `tomato` database is used only by this deployment | PostgreSQL is the authority for every invariant | volume `pgdata` |
| **Redis 7** with `maxmemory-policy noeviction`, private network | Evicting presence or rate-limit keys would silently change behaviour | fixed in the compose file |
| **HTTPS** with a certificate for a DNS name | The evaluator and browsers reach the API over TLS | Caddy ACME (HTTP-01 on port 80) |
| **Private network** for PostgreSQL, Redis and the metrics listener (`:9090`) | Never public | `backend` is `internal: true` |
| **Secret storage** for env values | JWT key, database password, webhook secret, optional LLM key | `deploy/*.env` on the server, mode 600, gitignored |
| **Resources** (profile A) | Compose limits: API 2 CPU / 512 MiB, worker 1 CPU / 256 MiB; Redis `maxmemory 256mb` | 2 vCPU / 2 GB RAM / 20 GB disk minimum; 4 vCPU / 4 GB recommended |

Profile B adds VROOM, optional OSRM (its memory depends on the extract) and optional Prometheus, so allow at least 4 vCPU / 4 GB.

**Not suitable without changes:**
- Serverless or functions platforms: there is no persistent worker, and request timeouts are shorter than the SSE lifetime.
- Proxies that buffer responses or cut idle connections at 30 s or less.
- Shared, multi-tenant PostgreSQL or Redis.

## 2. Actions that need owner authorization or credentials

| # | Action | Needs |
|---|---|---|
| O1 | Choose a hosting provider and accept its cost | Owner decision and a billing account |
| O2 | Create the VM (or platform services) | Provider credentials |
| O3 | Register or choose a domain; add A/AAAA records for the evaluator host (and a separate name for the demo host) | DNS account |
| O4 | Open inbound 80/443; restrict SSH to the operator | Provider firewall access |
| O5 | Create the public GitHub repository and push `main` and the tag (no force push) | GitHub account; the brief's visibility rule |
| O6 | Enable GitHub Actions CI | Repository admin |
| O7 | Optional: provision an LLM API key for `SUPPORT_PROVIDER=anthropic` | Provider account; key stored only in the env file |
| O8 | Optional: choose an OSRM extract of map data you are licensed to use (OpenStreetMap: ODbL attribution) | Licence decision |
| O9 | Choose the project licence (`LICENSE` at the root) | Owner decision (`artifacts/release/R1/dependencies.md`) |
| O10 | Publish the URLs in the README and the submission | Owner approval |

Nothing in this repository performs any of these actions.

## 3. Profile A: minimal evaluator deployment *(authorization: O1–O5)*

Profile A runs `deploy/compose.prod.yaml` alone: Caddy, API, worker, migrate, PostgreSQL and Redis. Every bonus flag is off, and there is no dependency on OSRM, VROOM, Prometheus, an LLM or the frontend.

```sh
# on the server, as the operator
git clone <repo-url> tomato && cd tomato && git checkout <release tag>
cp deploy/prod.env.example deploy/prod.env && chmod 600 deploy/prod.env
#   DOMAIN=<evaluator host name>
#   POSTGRES_PASSWORD=$(openssl rand -hex 32)
#   JWT_SIGNING_KEY=$(openssl rand -hex 32)
#   EVAL_MODE=true
#   PAYMENT_WEBHOOK_SECRET=<the evaluator's published test secret, EVAL_COMPATIBILITY.md §1>
#   TLS_DIRECTIVE=        (empty: real ACME certificate)
#   FRONTEND_DIST=        (optional: path to a built frontend/dist; unset = API only)
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env up -d --build --wait
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env logs migrate   # "migrations applied: [1 … 10]"
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env logs api | grep '"starting api"'
#   expect: eval_mode=true demo_payments=false feature_rate_limit=false feature_surge=false
#           feature_batching=false routing=none support=none
```

**Order of start-up.** `migrate` runs first; it is advisory-locked and checksum-verified. `api` and `worker` wait for it, and they refuse to start if the schema is behind the binary. Health checks:

| Endpoint | Meaning |
|---|---|
| `GET /health/live` | The process is up. Used by the container health check (`tomato healthcheck`) |
| `GET /health/ready` | 200 `ok`. 200 `degraded` if only Redis is down. 503 `not_ready` if PostgreSQL is unreachable |

**Admin.** Provision the operator admin out of band, never over HTTP. Keep the credentials outside the repository:

```sh
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env run --rm \
  -e ADMIN_PASSWORD='<12+ chars>' migrate provision-admin --username ops-admin
```

**Verify** from a machine outside the server:

```sh
WEBHOOK_SECRET='<deployment webhook secret>' bash scripts/smoke.sh https://<DOMAIN>
```

- **Expected:** all checks pass except "unknown path envelope", **if** a frontend build is mounted. Caddy serves the web app for paths outside the backend prefixes; that is the documented SPA fallback (`artifacts/release/R1/compliance.md`). Without `FRONTEND_DIST`, every check passes.
- Then run the SQL invariants and the independent checker (section 7).
- Then the exposure check: from outside, only 80 and 443 answer; 5432, 6379 and 9090 are closed; `/metrics` is not served.

## 4. Profile B: full demonstration deployment *(authorization: O1–O4; separate host)*

Run profile B on a **different host, with its own database and Redis**, never on the evaluator host. It uses a private webhook secret.

```sh
(cd frontend && npm ci && npm run build)
cp deploy/demo.env.example deploy/demo.env && chmod 600 deploy/demo.env   # replace every value
#   PAYMENT_WEBHOOK_SECRET=$(openssl rand -hex 32)   private, never the evaluator value
#   BATCHING_ENGINE=vroom  VROOM_URL=http://vroom:3000          with --profile vroom
#   PROMETHEUS_URL=http://prometheus:9090                     with --profile metrics
#   ROUTING_PROVIDER=osrm OSRM_URL=http://osrm:5000 OSRM_DATA_DIR=<dir with region.osrm.*>   with --profile osrm
#   BATCHING_SOLVER_TIMEOUT_MS=250   raise (e.g. 1000) on a slow host; past it the exact planner answers
docker compose -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file deploy/demo.env \
  --profile vroom --profile metrics up -d --build --wait        # add --profile osrm only with a licensed extract
```

Expected start-up config: `demo_payments=true feature_rate_limit=true feature_surge=true feature_batching=true`.

**Keep `FEATURE_RATE_LIMIT` on whenever `DEMO_PAYMENTS` is on.** The demo payment route is bounded by the `order_status` budget. Without the rate limit, the bound is only one receipt per order (`artifacts/release/R1/demo-payment-review.md`). The overlay sets both.

**Verify:**
- the smoke (as in profile A, with the demo secret);
- `scripts/p5/batching_demo.sh https://<demo host>`;
- `artifacts/release/R1/gate/bonus_live.sh` (rate limit and demo payment), run on the server because its burst runs from a container on the internal network;
- the SQL invariants.

## 5. Secrets and configuration

- Generate secrets on the server and never commit them. `deploy/*.env` is gitignored.
- `JWT_SIGNING_KEY` is independent of the webhook secret.
- The binary refuses the evaluator's published webhook secret unless `EVAL_MODE=true`, and refuses `DEMO_PAYMENTS` unless `EVAL_MODE=true`.
- The contract timers are fixed by the compose file: `OFFER_TTL_SECONDS=30`, `RIDER_OFFLINE_SECONDS=60`, `OFFLINE_REVOKE_GRACE_SECONDS=600`. Startup rejects anything else.
- Logs carry `secrets=redacted`. Tokens, secrets and personal data are never logged.
- Rotating `JWT_SIGNING_KEY` invalidates every issued token. Evaluator actors must then be provisioned again.

## 6. Backup, recovery and rollback

**PostgreSQL is the only state that must be backed up.** Redis holds presence, rate-limit buckets and the surge snapshot. All of it rebuilds: locations become UNKNOWN until the next ping, and sessions rehydrate from PostgreSQL (`TestRedisFlushAndRecovery`).

```sh
# backup (consistent snapshot, no downtime)
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env exec -T postgres \
  pg_dump -U tomato -d tomato -Fc > backup-$(date +%F-%H%M).dump
# restore into a NEW, empty database on a NEW stack (never over the live volume)
docker compose -p tomato-restore -f deploy/compose.prod.yaml --env-file deploy/restore.env up -d postgres
docker compose -p tomato-restore -f deploy/compose.prod.yaml --env-file deploy/restore.env exec -T postgres \
  pg_restore -U tomato -d tomato --no-owner < backup-<stamp>.dump
```

- Take a backup before every upgrade, and daily during an evaluation window. Copy it off the host.
- The restore procedure **has not been rehearsed**. Rehearse it once on the target before relying on it.

**Rollback (application).**
1. Note the previous good tag and image digest.
2. `git checkout <previous tag>`, then `docker compose … up -d --build api worker`. PostgreSQL and Redis keep running.
3. Migrations are forward-only and additive (`0001`–`0010`, no `DROP` or `RENAME`). Rolling the binary back across a migration has not been tested, so prefer a previous tag at the same migration level. Never run down migrations; never use `down -v`.
4. Rerun the smoke and the invariants.

**Worker crash.** Jobs are leased and durable; a restarted worker resumes them. P3 chaos test: SIGKILL ×2 with 0 invariant violations (`docs/RECOVERY_MATRIX.md`).

**Bad web build.** Point `FRONTEND_DIST` at the previous build, or unset it, and run `up -d caddy`. The API is unaffected.

## 7. Post-deploy verification and record

```sh
C="docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env"
$C exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p0_invariants.sql
$C exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p1_invariants.sql
# independent checker (reads only): go run ./cmd/invariantcheck --database-url <url on the backend network>
```

Every violation row must be 0. Record the following under `artifacts/<phase>/<run-id>/`, without secrets:
- the URL;
- the SHA and the image digest;
- the sanitized smoke output;
- the invariant output.

Only then may a public step be marked VERIFIED.

## 8. Local rehearsal at the release candidate (what was actually verified)

On 2026-12-24 both profiles were run with image `tomato:r1` (built from `26b06a3` via `git archive`). Each used a fresh volume, `DOMAIN=localhost` and `tls internal`. curl verified the chain against Caddy's local root CA; `-k` was never used.

| Check | Profile A | Profile B |
|---|---|---|
| Migrations on a fresh volume | `[1 … 10]` (log captured) | one-shot `migrate` completed before API/worker started (its log was not captured); the invariant SQL ran against the full schema |
| Published ports | Caddy only (loopback) | Caddy only (loopback); VROOM, OSRM and Prometheus have none |
| Smoke via Caddy | 122 PASS, 1 explained (SPA fallback) | 122 PASS, 1 explained |
| SSE Last-Event-ID reconnect | 15/15 | — |
| Bonus live checks | n/a (all off) | rate limit 429 + `Retry-After`; demo pay; VROOM proposal applied; Prometheus targets up |
| SQL invariants + independent checker | 0 violations | 0 violations |

Not shown by this rehearsal:
- public reachability;
- a real ACME certificate;
- DNS;
- an external network path;
- the backup restore.
