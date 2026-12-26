# Deployment procedure (R1-06, updated in R2-06; supersedes the P0-15/P0-16 draft)

**Status: nothing is deployed.** No hosting provider, domain, repository or credentials have been authorized. Every step marked *(authorization)* needs the owner's explicit approval first. **Do not provision paid infrastructure without that approval.**

What has been verified is local only. Both release profiles were rehearsed on one machine with the release image, behind Caddy over TLS. Caddy used its own local CA (`tls internal`), so this is not a real ACME certificate. Results: `artifacts/release/R1/gate/` and `artifacts/release/R2/gate/` (R2 adds the backup/restore and rollback rehearsals, §6 and §8).

The two profiles, their components and their environment variables are defined in [RELEASE_PROFILES.md](RELEASE_PROFILES.md). This document is the procedure. Exact copy-paste commands for both profiles, and the secure configuration of the optional AI provider, are in [DEPLOY_RUNBOOK.md](DEPLOY_RUNBOOK.md).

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
| O5 | Create the public GitHub repository `tomato-live` and push `main` and the tags (no force push; `artifacts/release/PUB/sanitization-proposal.md` §3) | GitHub account; the brief's visibility rule |
| O6 | Enable GitHub Actions CI | Repository admin |
| O7 | Optional: provision an LLM API key for `SUPPORT_PROVIDER=anthropic` or `SUPPORT_PROVIDER=groq` (GroqCloud) | Provider account and spending limit; key stored only in the server env file or secret store |
| O8 | Optional: choose an OSRM extract of map data you are licensed to use (OpenStreetMap: ODbL attribution) | Licence decision |
| O9 | Choose the project licence (`LICENSE` at the root) | **Decided (owner, 2026-12-26):** MIT, copyright Abhishek Kumar; `LICENSE` at the root, also shipped in the image under `/licenses/LICENSE` |
| O10 | Publish the URLs in the README and the submission | Owner approval |
| O11 | Off-host backup storage (object storage or a second machine) | Provider account; it may cost money |

Nothing in this repository performs any of these actions.

## 2a. Preparing the Linux VM *(authorization: O1, O2, O4)*

Any current 64-bit Linux with Docker Engine and the Compose plugin works; the rehearsal used Docker Compose v2 with `restart: unless-stopped` services.

```sh
# as root, once
apt-get update && apt-get install -y ca-certificates curl git openssl
curl -fsSL https://get.docker.com | sh           # or the distribution's docker-ce + compose plugin packages
systemctl enable --now docker                     # containers come back after a reboot
adduser --disabled-password ops && usermod -aG docker ops
# firewall: inbound 22 (operator IPs only), 80 and 443; nothing else
ufw default deny incoming && ufw allow from <operator-ip> to any port 22 && ufw allow 80 && ufw allow 443 && ufw enable
```

- Docker publishes **only Caddy's 80/443**. PostgreSQL, Redis, the API, the worker, the metrics listener and the optional solvers have no published ports and sit on the `backend` network, which is `internal: true`.
- Note that Docker's published ports bypass `ufw`; the compose files publish nothing except Caddy, so this does not open anything else.
- Use separate VMs, or at least separate compose projects with their own volumes, env files and DNS names, for profile A and profile B.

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

Profile A does **not** need OSRM, VROOM, Prometheus, an LLM key or the web app. If a frontend build is wanted on the evaluator host, set `FRONTEND_DIST`; the API contract is unchanged either way.

**Optional AI provider** (off by default; the deterministic answers are the verified path):

```sh
#   SUPPORT_PROVIDER=anthropic | groq
#   ANTHROPIC_API_KEY=<anthropic only; owner's provider account; deploy/ai.env or secret store only>
#   GROQ_API_KEY=<groq only (GroqCloud); deploy/ai.env or secret store only>
#   SUPPORT_MODEL=                       (empty = provider default: claude-opus-5-5 / openai/gpt-oss-120b, D49)
#   SUPPORT_TIMEOUT_MS=8000              (default; 500..30000; one deadline across all tool rounds)
```

The model only chooses read-only tools and an intent. Any provider error, timeout or refusal is answered deterministically and labelled `deterministic_fallback`. After enabling it, ask one support question and confirm `"mode":"provider"` and a non-null `model` before claiming a live LLM call.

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

**Payments are mock-only in every profile.** There is no real payment provider integration in this codebase. Refunds are recorded against a mock provider table.
- The evaluator profile uses the brief's published test secret. It must never be configured on a real payment provider.
- The demo profile uses its own private secret, and its demo payment route signs only server-built mock events.
- Neither profile may be connected to a real financial workflow, account or webhook endpoint.

**Keep `FEATURE_RATE_LIMIT` on whenever `DEMO_PAYMENTS` is on.** The demo payment route is bounded by the `order_status` budget. Without the rate limit, the bound is only one receipt per order (`artifacts/release/R1/demo-payment-review.md`). The overlay sets both.

**Monitoring.** With `--profile metrics`, Prometheus scrapes the API and worker on the private network and is not published. The admin dashboard reads it through `PROMETHEUS_URL` (admin JWT only). Do not publish port 9090 or proxy `/metrics`. In profile A, metrics stay on the private `:9090` listener; scrape them from a private network if needed.

**Verify:**
- the smoke (as in profile A, with the demo secret);
- `scripts/p5/batching_demo.sh https://<demo host>`;
- `artifacts/release/R1/gate/bonus_live.sh` (rate limit and demo payment), run on the server because its burst runs from a container on the internal network;
- `artifacts/release/R2/gate/demopay_live.sh` (demo payment roles, replay, late-payment refund);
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
C="docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env"
# backup: pg_dump custom format, one consistent snapshot, no downtime
$C exec -T postgres pg_dump -U tomato -d tomato -Fc -Z 6 > /srv/backup/tomato-$(date +%F-%H%M).dump
sha256sum /srv/backup/tomato-*.dump > /srv/backup/SHA256SUMS
# copy off the host (O11), e.g. rclone/scp to object storage or a second machine
```

Schedule it with cron on the VM (daily during an evaluation window, and before every upgrade):

```sh
15 3 * * * cd /home/ops/tomato && docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env exec -T postgres pg_dump -U tomato -d tomato -Fc -Z 6 > /srv/backup/tomato-$(date +\%F).dump
```

**Restore** into a new, empty PostgreSQL. Never restore over the live volume. This is the procedure rehearsed in R2:

```sh
IMG=postgres:17.2-alpine@sha256:7e5df973a74872482e320dcbdeb055e178d6f42de0558b083892c50cda833c96
docker network create --internal tomato-restore
docker run -d --name tomato-restore-pg --network tomato-restore -v tomato-restore-pg:/var/lib/postgresql/data \
  -e POSTGRES_USER=tomato -e POSTGRES_PASSWORD=<new secret> -e POSTGRES_DB=tomato "$IMG"
docker exec -i tomato-restore-pg pg_restore -U tomato -d tomato --exit-on-error --no-owner < tomato-<stamp>.dump
docker exec -i tomato-restore-pg psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p0_invariants.sql
docker exec -i tomato-restore-pg psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p1_invariants.sql
docker run --rm --network tomato-restore -e DATABASE_URL=postgres://tomato:<secret>@tomato-restore-pg:5432/tomato?sslmode=disable \
  tomato:<tag> migrate                                  # expect "migrations applied: []"
```

To switch production to a restored copy, stop `api` and `worker`, point `DATABASE_URL` at the restored database, or restore into the stack's `pgdata` volume on a fresh stack, then start them again. Redis needs no restore.

**Rehearsed in R2** (`artifacts/release/R2/gate/15-backup-restore.txt`), on a disposable profile A stack:
- the 137 KB dump has 164 TOC entries;
- every table's row count matched after restore;
- migrations `1…10` and the five partial unique indexes were present;
- SQL invariants and `cmd/invariantcheck` found 0 violations on the restored copy;
- `migrate` found nothing pending.

It has not been rehearsed on a production-sized database, and timing at scale is not measured.

**Rollback (application).**
1. Note the previous good tag and image digest.
2. `git checkout <previous tag>`, then `docker compose … up -d --build api worker`. PostgreSQL and Redis keep running.
3. Migrations are forward-only and additive (`0001`–`0010`, no `DROP` or `RENAME`). Rolling the binary back across a migration has not been tested, so prefer a previous tag at the same migration level. Never run down migrations; never use `down -v`. With prebuilt images, set `IMAGE_TAG=<previous>` and run `up -d --wait`. That recreates `migrate`, `api` and `worker` and keeps the volumes.
4. Rerun the smoke and the invariants.

**Rehearsed in R2** (`artifacts/release/R2/gate/16-rollback-rehearsal.txt`), on the profile A stack with live data. Both images are at migration level 10.
- **Rollback, `tomato:r2` → `tomato:r1`:** 16 s; `migrations applied: []`; health ready; smoke 122 PASS plus the 1 explained SPA-fallback check; existing orders intact.
- **Roll forward to `r2`:** 15 s; brief conformance 68/68.
- **Invariants:** 0 violations after both moves.

**Restart behaviour.** Every long-running service has `restart: unless-stopped`, and Docker starts on boot. After a host reboot Docker restarts those services by itself. `migrate` has `restart: "no"` and does not rerun then; the schema is already current, so it isn't needed. The worker picks up again any leased job whose lease expired. After an upgrade, always use `up -d --wait`, which runs `migrate` first.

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

**R2 rehearsal (2026-12-25)**, image `tomato:r2` (`git archive 9b42c05`, `sha256:8f45dc744331…`), fresh volumes, `tls internal`, curl against the local root CA. Claude-executed only.

| Check | Profile A | Profile B |
|---|---|---|
| `docker compose config -q` | exit 0 | exit 0 (with `vroom`, `osrm`, `metrics` profiles) |
| Migrations on a fresh volume | `[1 … 10]` | `[1 … 10]` |
| Published ports | Caddy only (loopback) | Caddy only (loopback) |
| Smoke via Caddy | 122 PASS, 1 explained | 122 PASS, 1 explained |
| Brief conformance (literal brief payloads) | 73/73 | — |
| SSE reconnect / token expiry | 15/15 / 7/7 (expiry with a rehearsal-only 70 s token lifetime) | — |
| Support live (deterministic / provider unreachable) | 51/51 / 52/52 | 51/51 |
| Bonus and demo payment | n/a | batching 18/18; bonus live 17/17; demo pay 31/31 |
| Invariants + independent checker | 0 violations | 0 violations |
| Backup → restore → invariants | 0 violations on the restored copy | — |
| Rollback r2 → r1 → r2 | 16 s / 15 s, 0 violations | — |

Not shown by either rehearsal:
- public reachability;
- a real ACME certificate;
- DNS;
- an external network path;
- off-host backup storage;
- a production-sized restore.
