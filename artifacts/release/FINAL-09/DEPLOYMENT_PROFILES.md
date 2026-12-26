# FINAL-09 deployment profiles, infrastructure and hosting decisions

**Status: prepared and rehearsed locally, not deployed.** No hosting has been bought, no DNS record exists and no public URL exists. The step-by-step host commands are in `docs/DEPLOY_RUNBOOK.md` (§0 VM, §A evaluator, §B demo, §C provider, §D rollback). This file states what each profile must provide, where the repository already provides it, and what was rehearsed.

Local rehearsal on 2026-12-26 used the publication image `tomato:pub-final`. That image is built from `b7ab4f7`: application code identical to `v1.1.0-rc1`, plus `/licenses/LICENSE`. Both profiles ran behind Caddy TLS with a local CA. Evidence is in `rehearsal/`.

## Profile A: evaluator (`deploy/compose.prod.yaml` alone)

| Requirement | How it is provided | Rehearsed |
|---|---|---|
| Exact mandatory API contract | the unchanged API; `artifacts/release/R2/compliance.md` | brief conformance 68/68; smoke 127/127 |
| `EVAL_MODE=true` | `deploy/prod.env` (runbook A2). The template defaults to `false` on purpose; the runbook sets `true` on this host only | start-up line `eval_mode=true` |
| Required test hooks | `POST /api/eval/actors`, mounted only when `EVAL_MODE=true`, no auth header | in smoke and brief conformance |
| Evaluator webhook configuration | `PAYMENT_WEBHOOK_SECRET` = the brief's published test secret (`docs/EVAL_COMPATIBILITY.md` §1). The config refuses that secret unless `EVAL_MODE=true` | signed, stale, forged, duplicate and wrong-amount checks in smoke |
| Deterministic support fallback | `SUPPORT_PROVIDER=none`, no provider key on the host | support 51/51, `mode=deterministic` |
| PostgreSQL and Redis | PostgreSQL 17.2 and Redis 7.4.2 (`noeviction`, digest-pinned), private network only, no host ports | exposure: 5432, 6379, 8080, 9090 closed |
| Persistent API and worker | separate `api` and `worker` services, both `restart: unless-stopped`; the API is health-checked (`/tomato healthcheck`), the worker is not; migrations as a one-shot service | start-up record, `migrations applied: [1 … 10]` |
| HTTPS and unbuffered SSE | Caddy with automatic certificates (HTTP-01), HSTS, HTTP→HTTPS 308; `flush_interval -1` on the API proxy | TLS verified, 308 redirect; SSE status, location and ETA frames through Caddy in smoke |
| OpenAPI documentation | `/docs` and `/openapi.json`, same origin | 200; spec `openapi: 3.x`; Redocly valid |
| Frontend, if enabled | optional `frontend/dist` mounted by Caddy (`FRONTEND_DIST`); the API is unchanged without it (owner decision A8) | 12/12 public web checks (accessibility basics, CSP and headers, SPA fallback, API 404 JSON, no source maps) |
| Unknown API routes return JSON 404 | Caddy proxies `/api/*` before the SPA fallback | GET and POST `/api/definitely/not/here` → 404 JSON envelope; the SPA fallback answers only non-API paths |
| Every bonus flag off | no `compose.demo.yaml`; rate limit, surge, heatmap, batching and copilot off | start-up line shows them all `false` |

## Profile B: optional demo (`compose.prod.yaml` + `compose.demo.yaml`)

| Requirement | How it is provided | Rehearsed |
|---|---|---|
| Batching | `FEATURE_BATCHING=true`, route-aware planner, `BATCHING_ENGINE=vroom` | batching demo 18/18 |
| VROOM and OSRM | VROOM v1.15.0 (`--profile vroom`), OSRM v6.0.0 (`--profile osrm`), both private. OSRM needs map data (decision H5) | real VROOM and OSRM on a synthetic grid; engine restarts 0 |
| H3 surge-aware assignment | `FEATURE_SURGE=true`, `FEATURE_SURGE_HEATMAP=true` (H3 resolution 8) | flags on in the start-up line; covered by Playwright flags-on in the final gate (22/22) |
| Rate limiting | `FEATURE_RATE_LIMIT=true` (Redis token buckets per principal and category) | 429 with `Retry-After`, refill, and the hook in a separate category. Host-side check: isolation fixed in `scripts/public/bonus_live.sh` (waits for the rider's bucket to refill before the burst; assertions unchanged): 17/17 in 3 of 3 runs, burst 11 × 200 and 49 × 429 each (`rehearsal/public-demo/11b-hostside-bonus-isolated.txt`). The first rehearsal with the R1 script gave 16/17, because the previous phase had drained the same bucket |
| Operations copilot | **conflict, see decision H6.** It is never enabled while `EVAL_MODE=true` (D48), and this profile needs `EVAL_MODE=true` for the actor hook and demo payments | the UI shows "copilot off" on a 404 (`OpsCopilot.test.jsx`) |
| Controlled Groq access | runbook §C: dedicated key with a monthly spend limit, only in the demo host's env file and only in the `api` container; `SUPPORT_TIMEOUT_MS=8000`; two-stage protocol; support rate limit 1/s, burst 5 per principal | not run (no Groq request authorized). The one-question check `scripts/public/support_provider_once.sh` is prepared |
| Full frontend showcase | `frontend/dist` required; `DEMO_PAYMENTS=true` (server-signed mock payments) | public web checks pass; Playwright flags-on 22/22 in the final gate |

## Infrastructure requirements

The sizing is derived from compose limits and the measured P3 load test. It is not a public load measurement.

| | Evaluator host | Demo host |
|---|---|---|
| VM | 2 vCPU, 2 GB RAM (minimum), 20 GB SSD | 4 vCPU, 4 GB RAM, 30 GB SSD (OSRM data and Prometheus) |
| Why | API limit 2 CPU / 512 MiB, worker 1 CPU / 256 MiB, Redis maxmemory 256 MB. P3 peaks under load: API 72 MiB, PostgreSQL 149 MiB, worker 10 MiB, Redis 9 MiB | the same, plus VROOM 1 CPU / 256 MiB, OSRM 1 CPU / 1 GiB, Prometheus 0.5 CPU / 512 MiB |
| OS and software | Linux x86-64 with Docker Engine and the compose plugin (runbook §0) | same |
| Network | public ports 80 and 443 only; SSH from the operator IP; DNS A/AAAA record before the first start | same |
| Persistent volumes | PostgreSQL data, Caddy certificates | the same, plus Prometheus |
| Backups | nightly `pg_dump` with an off-host copy (DEPLOYMENT.md §6) | same |
| Outbound | Let's Encrypt; image registries at build time | the same, plus the GroqCloud API if H4 is approved |

## Remaining hosting decisions (owner)

| # | Decision | Options | Notes |
|---|---|---|---|
| H1 | Hosting provider and monthly cost | name a provider, or deploy only the evaluator host | two small VMs, or one VM for the evaluator only |
| H2 | Domain and DNS names | two host names under a domain you control, e.g. `eval.<domain>` and `demo.<domain>` | needed for TLS |
| H3 | Off-host backup target | object storage or a second machine | may cost money |
| H4 | GroqCloud on the demo host | no (deterministic only), or yes with a **dedicated key and a provider-side monthly spend limit**, plus consent to send synthetic order facts and questions to GroqCloud | the actor hook is open in `EVAL_MODE`, so anyone can mint principals; per-principal rate limits do not bound total spend. The provider-side limit is the hard bound |
| H5 | OSRM map data on the demo host | none (`ROUTING_PROVIDER=none`); the synthetic grid used in rehearsal (no real geography); or a licensed OpenStreetMap extract (ODbL attribution) | — |
| H6 | Operations copilot in public | **C0** keep it off in public and show the recorded live evidence (`artifacts/copilot/batch-01/`; recommended, needs no change). **C1** a third, non-evaluator deployment (`EVAL_MODE=false`, `FEATURE_OPS_COPILOT=true`, Groq key) that has no actor hook, no demo cohorts and no demo payments, so its read models stay nearly empty. **C2** allow the copilot in `EVAL_MODE`: a code change contrary to D48 and the feature freeze; not proposed | — |
| H7 | Web app on the evaluator host | ship `frontend/dist` (same origin) or serve the API alone | owner checklist A8 |
