# Vercel Hobby deployment: feasibility assessment

**Status: assessment only, 2026-12-26. Nothing has been deployed, configured or bought.** This document answers whether Tomato Live can run on the owner's existing Vercel Hobby account at zero cost, without redesigning the project. Facts about Vercel and the database and Redis providers come from their official pages, read on 2026-12-26 (sources at the end). They are beta features and free-tier terms, and they change; recheck them before deploying. Anything not yet observed on a real Vercel deployment is marked **unverified**.

## 1. Summary

The project can run on Vercel Hobby **without code changes**, using two beta features:
- the API as a **container Function**, built from the existing `Dockerfile`;
- the dispatch worker as a **Daemon**, from the same image.

The database and Redis come from free external tiers.

The binding constraint is the Hobby **Daemon quota**: 420 GB-hours of memory and 5 active CPU-hours per month, shared by the team. A 1 GiB worker running continuously needs 720 GB-hours a month. So the worker, and with it dispatch, offer expiry, refunds and the SSE event relay, can run **about 17 days per month** for free. Then Vercel stops it until the 1st of the next month (UTC).

The evaluator contract therefore holds only while the worker runs. Mandatory behaviour must not be faked when the worker is stopped, and dispatch must not move into HTTP requests. A free Vercel deployment is consequently **time-limited**, and that has to be planned around the evaluation window (§9, decision V1).

## 2. Hobby capabilities checked (sources §12)

| Capability | Available on Hobby | Stage | What matters here |
|---|---|---|---|
| Go HTTP server | yes. A full `net/http` server listening on `PORT` can run as a Function | Go runtime **Beta** | Function max duration 300 s, 2 GB / 1 vCPU, Fluid compute |
| Docker container Functions | yes. Built from a root `Dockerfile`; requests go to port 80, or to `PORT` if set | Container runtime **Beta** | a custom command for container Functions is not documented; the image's `CMD ["api"]` already starts the API |
| Vercel Services (several services per project) | yes | **Beta** | private by default; public routing through rewrites |
| Vercel Daemons (always-on background containers) | yes, production only | **Public Beta** | `command` replaces ENTRYPOINT/CMD, so `["/tomato","worker"]` fits. Hobby sizes 1 or 2 GiB. **Quota: 5 active CPU-hours and 420 GB-hours of provisioned memory per month per team; at quota every daemon stops until the 1st of the month.** No inbound traffic |
| Cron jobs | yes | GA | Hobby: at most **once per day**. Useless for dispatch |
| Streaming responses / SSE | streaming is supported; it does **not** extend the 300 s maximum | GA (streaming) | Go SSE through a container Function is **unverified**. Each stream ends at 300 s; the client reconnects with `Last-Event-ID`, which the API already replays (`internal/transport/http/track.go`) |
| WebSockets | yes, closed at max duration | GA | not used |
| Managed PostgreSQL | via the Marketplace (Neon, Supabase, Prisma Postgres) | — | see §6 |
| Managed Redis | via the Marketplace (Upstash, Redis Cloud) | — | see §6 |
| Included Function usage | 4 active CPU-hours, 360 GB-hours provisioned memory, 1 M invocations, 100 GB fast data transfer per month | — | an idle SSE stream accrues memory but not CPU |
| Limit behaviour | Hobby: "if you exceed your usage limits … you will have to wait until 30 days have passed"; daemons stop at quota. On-demand charges are described for Pro; the pages read do not explicitly say Hobby can never be charged | — | keep no payment method on the account; the risk is downtime, not a bill |

## 3. Architecture on Vercel

```mermaid
flowchart LR
  user[Browser / evaluator] -->|HTTPS *.vercel.app| edge[Vercel CDN]
  edge -->|static files + SPA fallback| web[frontend/dist]
  edge -->|rewrites /api/*, /health/*, /docs, /openapi.json, /track*| api["API: container Function<br/>Dockerfile, CMD api<br/>300 s max per request"]
  worker["Worker: Daemon<br/>same image, command /tomato worker<br/>1 GiB, no inbound traffic"]
  api -->|pgx, TLS| pg[(PostgreSQL<br/>Supabase Free via pooler)]
  worker -->|pgx, TLS| pg
  api -->|go-redis, TLS| rd[(Redis<br/>Redis Cloud Free 30 MB)]
  worker -->|go-redis, TLS| rd
  worker -->|PUBLISH order events| rd
  rd -->|PSUBSCRIBE| api
```

The process split is exactly the existing one. `/tomato api` serves HTTP and holds the SSE hub. `/tomato worker` runs the durable loops: job poll 200 ms, outbox relay 100 ms, reconciler 10 s, location sweeper 5 s, delay aggregation 30 s (`cmd/tomato/main.go`). Dispatch stays in the worker, never in an HTTP request.

## 4. Component by component

| Component | Vercel strategy | Change needed |
|---|---|---|
| Web app (`frontend/dist`) | Vercel static output with SPA fallback; security headers (CSP, HSTS, nosniff, frame-ancestors) copied from `deploy/Caddyfile` into `vercel.json` `headers`; `*.map` → 404; `/demo/*` → the same JSON 404 as Caddy | `vercel.json` (new file) |
| API | container Function from the existing `Dockerfile` (`ENTRYPOINT ["/tomato"]`, `CMD ["api"]`). It listens on `HTTP_ADDR`; set `HTTP_ADDR=:80`, or `PORT` plus `HTTP_ADDR` to match. Metrics stay on `METRICS_ADDR` inside the instance, never routed | env vars only; `vercel.json` service and rewrites |
| Worker | Daemon from the same `Dockerfile`, `command: ["/tomato","worker"]`, 1 GiB, 1 instance | `vercel.json` `daemons` entry |
| Migrations, admin | not a Function. Run once from the operator's machine against the managed database: `docker run --rm -e DATABASE_URL=… tomato:v1.1.0 migrate`, then `provision-admin` | none (documented commands) |
| PostgreSQL | Supabase Free through its pooler in **session mode**. Transaction mode would break prepared statements and the session-scoped advisory coordination | `DATABASE_URL` only |
| Redis | Redis Cloud Free (real Redis); eviction policy set to `noeviction`, as the design requires; small client pools via `REDIS_URL` options | `REDIS_URL` only; **unverified**, see §6 |
| VROOM, OSRM, Prometheus (demo profile) | not deployed. They need private always-on services with memory (OSRM 1 GiB) that would compete with the worker for the one Daemon quota | none; kept in the repository and the Docker runbook |
| GroqCloud | off (`SUPPORT_PROVIDER=none`); the key would stay server-side only | none |
| Ops copilot | off: the deployment runs `EVAL_MODE=true`, and the copilot is never enabled in `EVAL_MODE` (D48) | none |

## 5. Mandatory evaluator features

| Feature | Supported on Vercel Hobby | Condition |
|---|---|---|
| Exact routes, hook shapes, `/docs`, OpenAPI, order fields | yes | the API binary is unchanged |
| `EVAL_MODE`, actor hook, evaluator webhook secret | yes | env vars |
| Auth, roles, idempotency, signed webhook | yes | stateless per request; state in PostgreSQL |
| Order lifecycle up to READY | yes | — |
| Dispatch, offers, 30 s expiry, re-offer, refund completion | **only while the Daemon runs** | worker loops; durable jobs wait in PostgreSQL while it is stopped and resume afterwards (nothing is lost, but nothing is dispatched) |
| SSE tracking | yes, in 300 s segments with `Last-Event-ID` resume | events reach the stream only while the worker's outbox relay runs; Go streaming through a container Function is **unverified** |
| Location pings, presence, GEO nearest-rider | yes | Redis compatibility §6 |
| Deterministic support | yes | `SUPPORT_PROVIDER=none` |
| HTTPS | yes | `*.vercel.app` certificate |

## 6. Database durability and Redis compatibility

**PostgreSQL.** PostgreSQL is the authority: a lost Redis only degrades presence and rate limits. The worker polls the job queue every 200 ms, so the database never idles. That rules out compute-hour-metered free tiers:
- **Neon Free** suspends a project's compute after 100 CU-hours a month. At the minimum 0.25 CU, continuous polling uses that in about 16.7 days.
- **Prisma Postgres Free** allows 200,000 operations a month. Polling alone uses about 2.6 M.
- **Supabase Free** has no compute-hour cap: shared CPU, 500 MB RAM, 500 MB database. It pauses a project after a week of inactivity. Whether the worker's queries count as activity is not stated (**unverified**); while the worker is stopped (V1), the project could pause. Backups are not included on Free: export with `pg_dump` from the operator's machine.

Recommendation: **Supabase Free**, through its connection pooler in session mode. That Supabase's direct host is IPv6-only and that the pooler is the IPv4 path comes from general knowledge, not the pages read: **verify** in the Supabase dashboard. Durability is a single managed instance with no point-in-time recovery on Free. That is acceptable for an evaluation deployment, not for production data.

**Redis.** The code needs `GEOSEARCH`, Lua (`EVALSHA` for the location and presence scripts and the rate limiter), `PSUBSCRIBE`/`PUBLISH` (the SSE event bus), `WATCH`/`MULTI`, `SETNX`, `HSET`, `EXPIRE` and `maxmemory-policy noeviction` (design invariant). Only test code calls `CONFIG GET`.
- **Upstash Free** offers 500 K commands a month, TCP and REST. Its pages read here do not confirm `WATCH`, `PSUBSCRIBE` or `GEOSEARCH` individually. By my estimate (not measured), the worker's 5 s sweeper and 10 s reconciler alone would use a large share of that allowance before any traffic. **Not recommended.**
- **Redis Cloud Free** is real Redis with 30 MB, enough for a demo cohort. Connection limits and whether `noeviction` can be selected on Free are not stated on the pricing page: **unverified, check in its console**. Its free database has no persistence, which is acceptable: Redis is a cache here, and the strict epoch and session rehydrate from PostgreSQL (design §3.2).

## 7. Required environment variables (names only)

API Function and worker Daemon (same set):
- `DATABASE_URL`, `REDIS_URL`
- `EVAL_MODE=true`, `PAYMENT_WEBHOOK_SECRET` (the brief's published test secret, evaluator deployment only)
- `JWT_SIGNING_KEY`, plus the JWT issuer and audience if not default
- `HTTP_ADDR` (and `PORT` if not 80), `METRICS_ADDR`
- `LOG_LEVEL`
- `SUPPORT_PROVIDER=none` (no `GROQ_API_KEY`, no `ANTHROPIC_API_KEY`)
- `CORS_ALLOWED_ORIGINS` (empty: same origin)
- every `FEATURE_*` left unset (off)
- optional `DEMO_PAYMENTS` (decision V3)

Secrets are set as Vercel project environment variables (encrypted, server-side) and never committed.

## 8. Minimum deployment changes

1. **New `vercel.json`**, with no change to Go code or business logic:
   - an API service from the root `Dockerfile` (container runtime);
   - a `daemons.worker` entry with `command ["/tomato","worker"]` and 1 GiB;
   - the frontend build (`frontend`, `npm run build`, output `frontend/dist`);
   - rewrites for the backend paths before the SPA fallback (the same order as `deploy/Caddyfile`);
   - the Caddyfile's security headers, with `*.map` and `/demo/*` mapped to 404.
2. **Environment variables** from §7 in the Vercel project.
3. **Operator one-offs**: create the Supabase and Redis Cloud free databases; run `migrate` and `provision-admin` with the release image against them.
4. **Docs**: README live URL after the public smoke passes; `scripts/public/public_smoke.sh` runs unchanged against the `*.vercel.app` URL. The host-side checks (`bonus_live.sh`, `demopay_live.sh`, `inv.sh`) need `docker exec` on a host and don't apply. Invariants run with `cmd/invariantcheck` and the SQL checkers against `DATABASE_URL` from the operator's machine.

If a beta feature behaves differently from its documentation (for example SSE buffering), the first fallback is configuration (headers, `PORT`). Any code adapter needs your approval first.

## 9. Decisions for the owner

| # | Decision | Options |
|---|---|---|
| V1 | Daemon quota (about 17 days a month at 1 GiB) | (a) start the worker Daemon shortly before the evaluation window and stop it afterwards (instances 0), so the quota covers the evaluation; (b) run it continuously and accept a stop around day 17; (c) host only the worker on another zero-cost always-on platform (not assessed; outside the Vercel-only constraint) |
| V2 | Databases | Supabase Free (recommended) and Redis Cloud Free (verify `noeviction` and connections) |
| V3 | Demo payments in the web app | keep `DEMO_PAYMENTS` off (the evaluator profile; the app shows "payment not configured"), or turn it on (an extra route, server-signed mock payment, allowed only with `EVAL_MODE=true`) so the complete customer journey works in the browser |
| V4 | Bonus features on the free deployment | off, as in the evaluator profile (recommended); or rate limiting, surge and the exact batching planner on (no VROOM or OSRM), all in-process |

## 10. Unsupported on the free deployment (kept in the repository)

| Feature | Reason | Where it remains |
|---|---|---|
| Continuous dispatch all month | Daemon quota (§1) | worker code; Docker runbook (`docs/DEPLOY_RUNBOOK.md`) |
| VROOM, OSRM, Prometheus | private always-on services and memory beyond the free quota | `deploy/compose.demo.yaml` |
| Ops copilot in public | disabled in `EVAL_MODE` by design (D48) | code, recorded live evidence |
| Live GroqCloud support | no safe total spend limit on a public, open-hook deployment | code, runbook §C |
| SSE streams longer than 300 s | Function max duration; clients reconnect with `Last-Event-ID` | — |
| Host-side checks through `docker exec` | no host access | the Docker profiles |

## 11. Cost

**$0.** Only free plans are used: Vercel Hobby, Supabase Free, Redis Cloud Free. Add no payment method to any of them, so nothing can be billed. At quota, Vercel stops the Daemon and Hobby features wait for the next period; the free databases suspend or refuse rather than bill. No upgrade, overage or paid add-on is used.

## 12. Sources (read 2026-12-26)

- Vercel:
  - Go runtime https://vercel.com/docs/functions/runtimes/go
  - Container runtime https://vercel.com/docs/functions/runtimes/container
  - Services https://vercel.com/docs/services
  - Daemons https://vercel.com/docs/daemons and https://vercel.com/docs/daemons/limits
  - Daemons guide https://vercel.com/kb/guide/vercel-daemons
  - Docker vs Render https://vercel.com/kb/guide/docker-on-vercel-vs-render
  - Hobby https://vercel.com/docs/plans/hobby
  - Limits https://vercel.com/docs/limits and https://vercel.com/docs/functions/limitations
  - Usage https://vercel.com/docs/functions/usage-and-pricing
  - Streaming https://vercel.com/docs/functions/streaming-functions
  - WebSockets https://vercel.com/docs/functions/websockets
  - Cron https://vercel.com/docs/cron-jobs/usage-and-pricing
  - Storage https://vercel.com/docs/storage
- Providers: https://neon.com/pricing, https://supabase.com/pricing, https://upstash.com/pricing/redis, https://upstash.com/docs/redis/overall/rediscompatibility, https://redis.io/pricing/, and the Marketplace listings for Neon, Supabase, Prisma, Upstash and Redis.
