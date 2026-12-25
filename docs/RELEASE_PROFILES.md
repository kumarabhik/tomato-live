# Release profiles (R1-05)

There are two deployment profiles. Both use the same verified architecture and the same image, `tomato:<tag>`, built from one commit. **Nothing is deployed.** Both profiles were rehearsed locally with the release image: `artifacts/release/R1/gate/`.

| | **A. Mandatory evaluator** | **B. Full demonstration** |
|---|---|---|
| Compose files | `deploy/compose.prod.yaml` | `deploy/compose.prod.yaml` + `deploy/compose.demo.yaml` |
| Env template | `deploy/prod.env.example` → `deploy/prod.env` | `deploy/demo.env.example` → `deploy/demo.env` |
| Host | its own host, database and Redis | a **different** host, with its own database and Redis |
| `EVAL_MODE` | `true` (evaluator hook on) | `true` (demo accounts come from the hook) |
| `PAYMENT_WEBHOOK_SECRET` | the evaluator's published test secret (see docs/EVAL_COMPATIBILITY.md §1) | a private random value; the browser never sees it |
| Bonus flags | **all off**: `FEATURE_RATE_LIMIT`, `FEATURE_SURGE_HEATMAP`, `FEATURE_SURGE`, `FEATURE_BATCHING`, `DEMO_PAYMENTS` are not set, so they default to false | **all on**: rate limiting, surge heatmap, surge-aware ordering, route-aware two-order batching, server-signed mock payment |
| Optional services | none | `--profile vroom` (VROOM), `--profile osrm` (OSRM), `--profile metrics` (Prometheus) |
| Web app | optional (`FRONTEND_DIST`); the API is unaffected without it | yes, with the public `/showcase` |
| Depends on OSRM, VROOM, Prometheus, frontend or an LLM? | **No** | Each one is optional, with a verified fallback |

## Components (both profiles unless noted)

| Component | Container / command | Network | Health | Notes |
|---|---|---|---|---|
| API | `tomato api` (`HTTP_ADDR=:8080`) | `backend` + `edge` | `tomato healthcheck` (GET `/health/live`); `/health/ready`: 503 `not_ready` if PostgreSQL is unreachable, 200 `degraded` if only Redis is | Every HTTP route, SSE, `/docs`, `/openapi.json`. Stateless; scale horizontally behind Caddy |
| Durable worker | `tomato worker` | `backend` | process supervision (`restart: unless-stopped`); graceful stop 40 s | Dispatch jobs, offer expiry, wakes, refunds, auto-cancel timers, outbox relay, surge aggregation. Jobs are leased and at-least-once, so several workers are safe |
| Migrations | `tomato migrate` (one-shot) | `backend` | must finish before API and worker start | Forward-only, advisory-locked, checksum-verified (`0001`…`0010`) |
| PostgreSQL 17.2 | `postgres` (volume `pgdata`) | `backend` only, no published port | `pg_isready -h 127.0.0.1` | **The authority** for orders, claims, slots, offers, receipts, jobs, sessions |
| Redis 7.4.2 | `redis` (`noeviction`, no persistence) | `backend` only, no published port | `redis-cli ping` | Live locations and presence, rate-limit buckets, surge snapshot. Loss is recoverable: location becomes UNKNOWN and sessions rehydrate from PostgreSQL |
| Caddy 2.8.4 | `caddy` | `edge`; the only service with published ports (80/443) | — | TLS (ACME, or `tls internal` locally); unbuffered SSE; static web app with SPA fallback after every backend path |
| Frontend | static files mounted read-only at `/srv/web` | — | — | `cd frontend && npm ci && npm run build` |
| Metrics listener | `METRICS_ADDR=:9090` inside API and worker | `backend` only | — | Never published. The browser gets only `/api/admin/metrics` (allowlisted) |
| Prometheus (B, optional) | `--profile metrics`, set `PROMETHEUS_URL=http://prometheus:9090` | `backend` only, no port | — | Feeds the operations health page. Without it the page says "not configured" |
| VROOM (B, optional) | `--profile vroom`, set `BATCHING_ENGINE=vroom` and `VROOM_URL=http://vroom:3000` | `backend` only | — | Any failure falls back to the in-process exact planner, which is also the default engine |
| OSRM (B, optional) | `--profile osrm`, set `ROUTING_PROVIDER=osrm`, `OSRM_URL=http://osrm:5000` and `OSRM_DATA_DIR` | `backend` only | — | Needs an operator-supplied, preprocessed (MLD) extract named `region.osrm.*`, of map data you are licensed to use (OpenStreetMap: ODbL). No map data is shipped. Without OSRM, ETAs use the built-in heuristic |
| AI support provider (optional, both) | `SUPPORT_PROVIDER=anthropic` + `ANTHROPIC_API_KEY`, or `SUPPORT_PROVIDER=groq` + `GROQ_API_KEY` (secrets, `deploy/ai.env`) | outbound HTTPS from the API | — | Default `none`: deterministic answers over the same tool evidence. No live provider call has been verified for either provider (no key provisioned) |

## Environment variables

**Required in both profiles** (startup fails without them):
- `DOMAIN`;
- `POSTGRES_PASSWORD`;
- `JWT_SIGNING_KEY` (at least 32 random bytes, independent of the webhook secret);
- `PAYMENT_WEBHOOK_SECRET`;
- `EVAL_MODE` (must be set explicitly).

**Optional in both:**
- `TLS_DIRECTIVE`: empty means public ACME; `tls internal` for local rehearsal only;
- `HTTP_PORT` / `HTTPS_PORT`;
- `FRONTEND_DIST`;
- `CORS_ALLOWED_ORIGINS`: keep empty (same origin);
- `LOG_LEVEL`;
- `IMAGE_TAG`;
- `SUPPORT_PROVIDER` / `ANTHROPIC_API_KEY` / `GROQ_API_KEY` / `SUPPORT_MODEL`.

**Fixed by the compose file (contract values):** `OFFER_TTL_SECONDS=30`, `RIDER_OFFLINE_SECONDS=60`, `OFFLINE_REVOKE_GRACE_SECONDS=600`. Startup rejects any other TTL.

**Profile B only:**
- `FEATURE_SURGE` (default true);
- `BATCHING_ENGINE` (`exact` or `vroom`);
- `VROOM_URL`;
- `BATCHING_SOLVER_TIMEOUT_MS` (default 250; past it the exact planner answers and the proposal records `fallback=timeout`. Raise it on a slow host: the R1 rehearsal needed 1500);
- `ROUTING_PROVIDER`;
- `OSRM_URL`;
- `OSRM_DATA_DIR`;
- `PROMETHEUS_URL`.

Keep `FEATURE_RATE_LIMIT` on wherever `DEMO_PAYMENTS` is on; the overlay sets both.

Full reference: `internal/config/config.go`. Values are validated at startup and invalid values stop the process.

## How each bonus is demonstrated (profile B)

| Bonus | Where to see it | Verified by |
|---|---|---|
| Route-aware two-order batching | `/showcase/scenarios` → "Full capacity, retention after pickup, two-order route plan". It shows the server's route plan with planner labels (exact or VROOM, fallback labelled). Also visible in the rider workspace's route | `tests/integration/batching_test.go` (incl. real VROOM); F2/F3 browser batching journey; P5 flags-on smoke; R1 profile-B rehearsal |
| Surge-aware rider assignment | `/ops/surge`: the H3 heatmap shows `assignment_policy: surge`. Ordering takes effect within 1500 m of the nearest rider; orders older than 90 s go strictly nearest | `tests/integration/surge_test.go`; batch-8 A/B (`artifacts/P4/batch-08/ab/`); P4/P5 flags-on smoke; R1 profile-B rehearsal |
| Rate limiting | `/showcase/scenarios` → "Rate-limit responses" (429 `RATE_LIMITED` with `Retry-After`) | `tests/integration/ratelimit_test.go`; F3 browser suite, flags-on; R1 profile-B rehearsal |

## Starting each profile

```sh
# A. Mandatory evaluator
docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env up -d --build

# B. Full demonstration (add the optional services you configured)
(cd frontend && npm ci && npm run build)
docker compose -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file deploy/demo.env \
  --profile vroom --profile metrics up -d --build      # --profile osrm only with a licensed extract
```

Procedure, verification and rollback: `docs/DEPLOYMENT.md` and `docs/SUBMISSION_CHECKLIST.md`. Rehearsal results for both profiles: `docs/DEPLOYMENT.md` §8.
