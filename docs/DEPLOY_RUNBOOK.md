# Deployment runbook: exact commands (publication preparation)

**Nothing is deployed.** Run these commands only after the owner approves the host, the domain and the repository (owner checklist: `artifacts/release/PUB/OWNER_CHECKLIST.md`). This runbook spells out [DEPLOYMENT.md](DEPLOYMENT.md) as copy-paste steps. DEPLOYMENT.md remains the reference for requirements, backups, rollback and rehearsal results.

Placeholders, replaced by the operator:

| Placeholder | Meaning |
|---|---|
| `kumarabhik` | GitHub account that owns `tomato-live` (public: github.com/kumarabhik/tomato-live) |
| `<eval-host>` | DNS name of the evaluator host, e.g. `eval.example.org` |
| `<demo-host>` | DNS name of the demo host (a different VM) |
| `<operator-ip>` | the operator's public IP, for SSH |
| `<tag>` | the approved release tag, e.g. `v1.1.0-rc1` (final local candidate; `v1.0.0-rc2` remains available) |

Every secret is generated on the server by `openssl` and written to a file with mode 600 under `deploy/`, which is gitignored. No secret is typed into a command line that lands in shell history, except the admin password prompt in step A6, which reads from the terminal.

---

## 0. Both hosts: prepare the VM (once, as root)

Each profile gets its own VM: separate PostgreSQL, Redis, env file and DNS name.

```sh
apt-get update && apt-get install -y ca-certificates curl git openssl python3 netcat-openbsd
curl -fsSL https://get.docker.com | sh
systemctl enable --now docker
adduser --disabled-password --gecos "" ops && usermod -aG docker ops
ufw default deny incoming
ufw allow from <operator-ip> to any port 22 proto tcp
ufw allow 80/tcp && ufw allow 443/tcp
ufw --force enable
```

Point the DNS A/AAAA record of the host name at the VM **before** step A3/B3: Caddy obtains the certificate over HTTP-01 on port 80 at first start.

Membership of the `docker` group is equivalent to root and can read container environments (including the optional provider key). Add only the operator to it.

---

## A. Profile A: evaluator host (`compose.prod.yaml` alone, every bonus flag off)

No OSRM, VROOM, Prometheus, LLM key or web build is needed.

**A1. Code** (as `ops`)

```sh
git clone https://github.com/kumarabhik/tomato-live.git && cd tomato-live
git checkout <tag>
```

**A2. Environment file**

The evaluator's webhook secret is the test value published in the challenge brief (`docs/EVAL_COMPATIBILITY.md` §1). It is used **only** on this isolated host, never on a real payment provider.

```sh
umask 077
cat > deploy/prod.env <<EOF
DOMAIN=<eval-host>
IMAGE_TAG=<tag>
POSTGRES_PASSWORD=$(openssl rand -hex 32)
JWT_SIGNING_KEY=$(openssl rand -hex 32)
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=<the brief's published test secret, docs/EVAL_COMPATIBILITY.md §1>
CORS_ALLOWED_ORIGINS=
LOG_LEVEL=info
TLS_DIRECTIVE=
FRONTEND_DIST=../frontend/dist
SUPPORT_PROVIDER=none
ANTHROPIC_API_KEY=
GROQ_API_KEY=
SUPPORT_MODEL=
SUPPORT_TIMEOUT_MS=8000
EOF
chmod 600 deploy/prod.env
```

Optional web app on the evaluator host. Without it, Caddy still serves every API path and the API contract is unchanged:

```sh
docker run --rm -v "$PWD/frontend:/app" -w /app \
  node:22-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e \
  sh -c "npm ci --no-audit --no-fund && npm run build"
```

**A3. Build and start**

```sh
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env up -d --build --wait
```

**A4. Check the start-up record**

```sh
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env logs migrate | grep "migrations applied"
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env logs api | grep '"starting api"'
```

Expected: `migrations applied: [1 2 3 4 5 6 7 8 9 10]` on a fresh database, and in the api line `eval_mode=true demo_payments=false routing=none support=none feature_rate_limit=false feature_surge=false feature_surge_heatmap=false feature_batching=false prometheus_configured=false secrets=redacted`.

**A5. Public checks** (from any machine)

```sh
curl -fsS -o /dev/null -w '%{http_code}\n' https://<eval-host>/health/ready   # 200
curl -fsS -o /dev/null -w '%{http_code}\n' https://<eval-host>/docs           # 200
curl -fsS -o /dev/null -w '%{http_code}\n' https://<eval-host>/openapi.json   # 200
```

**A6. Operator admin** (out of band, never over HTTP; the password is read from the terminal)

```sh
read -rs -p "admin password (12+ chars): " ADMIN_PASSWORD; echo
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env run --rm \
  -e ADMIN_PASSWORD="$ADMIN_PASSWORD" migrate provision-admin --username ops-admin
unset ADMIN_PASSWORD
```

**A7. Contract smoke** (from the operator's machine; needs `bash`, `curl`, `openssl`, `python3` and a clone of the same tag)

```sh
WEBHOOK_SECRET='<the brief's published test secret>' bash scripts/smoke.sh https://<eval-host>
```

Expected: every check passes. With the optional web build mounted, the one "unknown path envelope" check is answered by the SPA fallback instead. That fallback is documented (`artifacts/release/R1/compliance.md`) and was observed in the R1 and R2 rehearsals.

Then check the brief's exact contract:

```sh
WEBHOOK_SECRET='<the brief's published test secret>' bash artifacts/release/R2/gate/brief_conformance.sh https://<eval-host>
```

Setting `ADMIN_USER` and `ADMIN_PASSWORD` as well adds the admin-role checks.

**A8. Exposure check** (from outside)

```sh
for p in 5432 6379 9090 8080; do nc -z -w 3 <eval-host> $p && echo "OPEN $p (wrong)" || echo "closed $p"; done
curl -s -o /dev/null -w '%{http_code}\n' https://<eval-host>/metrics   # not Prometheus text: 404, or the SPA page if a web build is mounted
```

**A9. Invariants and backups.** Follow DEPLOYMENT.md §7 (the SQL checkers and `cmd/invariantcheck`) and §6 (nightly `pg_dump`, off-host copy).

---

## B. Profile B: full-demo host (`compose.prod.yaml` + `compose.demo.yaml`, every bonus on)

A different VM from profile A. Its webhook secret is private and randomly generated; the browser never sees it.

**B1. Code** (as `ops`): as A1.

**B2. Environment file**

```sh
umask 077
cat > deploy/demo.env <<EOF
DOMAIN=<demo-host>
IMAGE_TAG=<tag>
POSTGRES_PASSWORD=$(openssl rand -hex 32)
JWT_SIGNING_KEY=$(openssl rand -hex 32)
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=$(openssl rand -hex 32)
CORS_ALLOWED_ORIGINS=
LOG_LEVEL=info
TLS_DIRECTIVE=
FRONTEND_DIST=../frontend/dist
FEATURE_SURGE=true
BATCHING_ENGINE=vroom
VROOM_URL=http://vroom:3000
BATCHING_SOLVER_TIMEOUT_MS=250
ROUTING_PROVIDER=none
OSRM_URL=
OSRM_DATA_DIR=./osrm/data
PROMETHEUS_URL=http://prometheus:9090
SUPPORT_PROVIDER=none
ANTHROPIC_API_KEY=
GROQ_API_KEY=
SUPPORT_MODEL=
SUPPORT_TIMEOUT_MS=8000
EOF
chmod 600 deploy/demo.env
```

**B3. Web app build** (required in this profile)

```sh
docker run --rm -v "$PWD/frontend:/app" -w /app \
  node:22-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e \
  sh -c "npm ci --no-audit --no-fund && npm run build"
```

The build emits no source maps (`frontend/vite.config.js`), and Caddy refuses any `*.map` request.

**B4. Build and start** (VROOM and Prometheus; both stay on the private network)

```sh
docker compose -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file deploy/demo.env \
  --profile vroom --profile metrics up -d --build --wait
```

Optional road-aware ETAs need an OSRM extract of map data you are licensed to use (owner decision; OpenStreetMap data is ODbL and needs attribution). Put the preprocessed `region.osrm.*` files in `deploy/osrm/data`, set `ROUTING_PROVIDER=osrm` and `OSRM_URL=http://osrm:5000` in `deploy/demo.env`, and add `--profile osrm`.

**B5. Check the start-up record**

```sh
docker compose -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file deploy/demo.env logs api | grep '"starting api"'
```

Expected: `eval_mode=true demo_payments=true routing=none support=none feature_rate_limit=true feature_surge=true feature_surge_heatmap=true feature_batching=true batching_engine=vroom prometheus_configured=true secrets=redacted`.

**B6. Checks.** Run A5, A6 and A8 against `<demo-host>`, plus:

```sh
WEBHOOK_SECRET="$(grep ^PAYMENT_WEBHOOK_SECRET= deploy/demo.env | cut -d= -f2-)" bash scripts/smoke.sh https://<demo-host>   # on the server
WEBHOOK_SECRET="$(grep ^PAYMENT_WEBHOOK_SECRET= deploy/demo.env | cut -d= -f2-)" bash scripts/p5/batching_demo.sh https://<demo-host>   # on the server
```

Then run the demo-payment checks in `artifacts/release/R2/gate/demopay_live.sh` (header lists its variables).

---

## C. Optional live AI provider (either host; off by default)

**Profile rule (final candidate).**
- The **evaluator host keeps `SUPPORT_PROVIDER=none`**: there is no `deploy/ai.env`, so no customer question leaves the host.
- GroqCloud belongs only on the separately configured **demo host**, with a dedicated, spend-limited key and synthetic data. It is a bounded demonstration (11 of 12 live, `artifacts/ai/final-verification/eval12/`), not a reliability guarantee.
- `FEATURE_OPS_COPILOT` is always off while `EVAL_MODE=true`, and both release profiles (evaluator and demo) use `EVAL_MODE=true`. The copilot is therefore available only on a separate non-evaluator deployment (`EVAL_MODE=false`, private webhook secret). That is how it was demonstrated live (`artifacts/ai/final-verification/live/08-ops-up.txt`).
- No ML model exists to deploy. The ETA is deterministic.

The deterministic support path is the verified one. A live provider changes only how the question is routed: the model picks read-only tools and an intent, the server composes every answer from tool results, and any provider error, timeout or refusal falls back to the deterministic answer, labelled `deterministic_fallback`.

Two providers are supported behind the same interface: `anthropic` (Anthropic Messages API) and `groq` (GroqCloud, `https://api.groq.com/openai/v1`, default model `openai/gpt-oss-120b`, the live-demonstrated one (D49); `openai/gpt-oss-20b` is selectable through `SUPPORT_MODEL` but intermittently fails the respond turn provider-side and then falls back). Pick one. GroqCloud is not xAI Grok.

**C1. Before enabling** (owner actions)
- Create a **dedicated** API key for this deployment only, in a workspace or organisation with a monthly spend or usage limit. Do not reuse a personal or shared key.
- For GroqCloud, check the account's rate limits; a rate-limited request (HTTP 429) is not retried and the answer falls back to the deterministic one.
- Decide whether customer questions may be sent to the provider. These leave the host:
  - the question text, after emails, phone-, card- and other long numbers, tokens and ids typed into it are replaced (D46);
  - the order's status, payment status, promised time, assignment flag, location state and its timestamp, ETA, delay class, and the timeline with free-text reasons omitted.

  The system sends no names, addresses, coordinates, user ids or credentials of its own. A name or street address a customer types into the question is not detected and is sent.
- Prefer profile B for a public live provider. There `FEATURE_RATE_LIMIT=true` bounds support questions to 1 per second (burst 5) per user. Profile A keeps every bonus flag off, so only authentication, the 2,000-character limit and the per-request timeout bound it.

**C2. Store the key in its own file** (mode 600, gitignored, never in the main env file, a command line or the repository)

Anthropic:

```sh
umask 077
read -rs -p "provider API key: " K; echo
printf 'SUPPORT_PROVIDER=anthropic\nANTHROPIC_API_KEY=%s\n' "$K" > deploy/ai.env; unset K
chmod 600 deploy/ai.env
```

GroqCloud (the default model is `openai/gpt-oss-120b`; add a `SUPPORT_MODEL=` line only to choose another). Space questions so the account's tokens-per-minute limit holds; each question is two requests of about 1.3k tokens in total, and a 429 falls back:

```sh
umask 077
read -rs -p "GroqCloud API key: " K; echo
printf 'SUPPORT_PROVIDER=groq\nGROQ_API_KEY=%s\n' "$K" > deploy/ai.env; unset K
chmod 600 deploy/ai.env
```

Values in a later `--env-file` override earlier ones, so `deploy/ai.env` switches the provider on without editing `prod.env` or `demo.env`.

**C3. Restart with the key** (profile A shown; for profile B add the demo file and profiles as in B4)

```sh
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env --env-file deploy/ai.env up -d --wait api
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env --env-file deploy/ai.env logs api | grep '"starting api"'   # support=anthropic or support=groq, secrets=redacted
```

**C4. Verify one live call** before claiming one: ask a support question as a customer (`POST /api/support/ask`). The response must show `"mode":"provider"` and a non-null `model`. `"mode":"deterministic_fallback"` with a `fallback_reason` means the provider was not used for that answer.

**What keeps the key private** (verified in `artifacts/release/PUB/gate/05` and `02`):
- the key reaches only the `Authorization` header of requests to the provider;
- startup logs print `secrets=redacted`, and the failure log records only a reason class;
- provider errors never carry the key or the upstream message, even when the upstream echoes the key;
- the browser bundle contains no key or provider variable (the frontend has no access to server env);
- `ANTHROPIC_BASE_URL` is not passed by the compose file, so the endpoint cannot be redirected through the env file;
- the worker container gets `SUPPORT_PROVIDER=none` and empty provider keys (it never calls a model), so a key lives only in the `api` container;
- the GroqCloud endpoint is a constant in the code (no environment variable at all), and the adapter refuses HTTP redirects, so the key cannot be sent to another host (`artifacts/ai/batch-01/`).

**Rotate or revoke:** create a new key, rewrite `deploy/ai.env`, and run C3 again; then revoke the old key in the provider console. To switch the provider off, delete `deploy/ai.env` and run `up -d --wait api` without it.

---

## D. Rollback (both profiles)

Set `IMAGE_TAG` in the env file to the previous tag, check out that tag, and run the same `up -d --build --wait` command. Migrations are forward-only and additive. Rolling back across a migration has not been tested, so roll back only to a tag at the same migration level (`v1.0.0-rc1` and `v1.0.0-rc2` are both at level 10). Across a schema change, restore a backup instead (DEPLOYMENT.md §6). The R2 rehearsal (r2 → r1 → r2, both at level 10) took 16 s and 15 s and kept 0 invariant violations (`artifacts/release/R2/gate/16-rollback-rehearsal.txt`). Never run `docker compose down -v`: it deletes the database volume.
