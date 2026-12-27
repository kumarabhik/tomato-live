# Final deployment and submission checklist

**Status:** prepared in Batch 9 (2026-12-23); updated in Frontend F3 (2026-12-24) for the web app, the demo profile and recovery; updated in Release Preparation R1 (2026-12-25) for the release candidate, the two profiles and the deployment procedure ([DEPLOYMENT.md](DEPLOYMENT.md), [RELEASE_PROFILES.md](RELEASE_PROFILES.md), `artifacts/release/R1/`). **Deployed 2026-12-27:** web app https://tomato-live-weld-ten.vercel.app, API https://devoted-generosity-production-e9f378e2.up.railway.app; section D shows what was run publicly. Every step marked *(authorization)* needs explicit owner approval first. These are: creating the public repository, choosing a hosting provider and spending money, adding DNS records, running GitHub CI, and publishing the URL. Run each step only after its predecessors succeed. Record the real outputs under `artifacts/P0/<run-id>/` (or `artifacts/P3/…` for scenarios). Never record secrets. Updated in Release Preparation R2 (2026-12-25): original brief received and audited, D44 fixed, Codex handoff items executed by Claude, backup/restore and rollback rehearsed, publication review. Updated in Publication Preparation (2026-12-25): `integration/p1` at `v1.0.0-rc2`, source maps disabled, sanitization and MIT proposals, exact runbook; owner decisions in `artifacts/release/PUB/OWNER_CHECKLIST.md`. Updated in FINAL (2026-12-26): local final candidate `v1.1.0-rc1` on `release/final-candidate` (GroqCloud support, operations copilot, ML research closed with no model adopted); combined regression and publication scan in `artifacts/release/final-candidate/`.

## A. Before anything is published

| # | Check | Command / evidence | Status |
|---|---|---|---|
| A1 | The original challenge brief is in the workspace and diffed against the implementation (exact routes, hook shape, payment hook, scoring) | Brief received in R2. Audit with literal brief payloads, live: `artifacts/release/R2/compliance.md`, `gate/07` (73/73). One mismatch fixed (D44, webhook hex case); the remaining interpretations are listed there | DONE locally (R2) |
| A2 | Local gate green at the release commit: gofmt/vet/build, `go mod verify`, unit, host integration, full race (container), concurrency ×5, migrations, negative controls, invariant SQL, smoke flags off and on, Redocly, secret scan | R1 full gate: `artifacts/release/R1/gate/`. R2 targeted gate for R2 changes, plus both profiles live and Playwright in both flag profiles: `artifacts/release/R2/gate/` (index: `artifacts/release/R2/README.md`). Final candidate full gate on the application tree of `f2fe34e`: full race + integration in a container (430 passed, 0 failures, 0 data races, 10 env-gated skips), concurrency ×5 (280 passed), both release profiles live, Playwright flags off and flags on, Redocly, secret and publication scans: `artifacts/release/final-candidate/gate/` (index: `artifacts/release/final-candidate/README.md`) | DONE locally (R1 full + R2 targeted + final candidate full) |
| A3 | Choose the project license; `LICENSE` file at the root; THIRD_PARTY_NOTICES and `LICENSES/third-party/` match `go version -m` for the release binary | `go version -m tomato`; owner decision on the project license. R1 audit: 50 modules in the release binary, all with notices and license texts; 62 frontend runtime packages, all permissive (`artifacts/release/R1/dependencies.md`) | DONE locally (owner decision 2026-12-26): MIT, copyright Abhishek Kumar, `LICENSE` at the root and in the image; photos, fonts and third-party texts excluded in the scope note in `THIRD_PARTY_NOTICES.md` (LICENSE itself is the standard MIT text, so GitHub detects it) (`artifacts/release/PUB/license-proposal.md`) |
| A4 | Secret hygiene: `deploy/.env` and `deploy/prod.env` are gitignored; no tokens in artifacts | `python -I scripts/p4/secret_scan.py`; `git ls-files deploy/` | DONE locally |
| A5 | The evaluator profile is decided: `EVAL_MODE=true`, `PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test`, **all bonus flags off**: `FEATURE_RATE_LIMIT`, `FEATURE_SURGE_HEATMAP`, `FEATURE_SURGE`, `FEATURE_BATCHING` (A24). `ROUTING_PROVIDER=none` unless a self-hosted OSRM with licensed map data exists. `SUPPORT_PROVIDER=none` unless a key is provisioned | `deploy/prod.env.example`; `deploy/compose.prod.yaml` does not pass any `FEATURE_*`, so they default to off. Rehearsed in R1 as profile A ([RELEASE_PROFILES.md](RELEASE_PROFILES.md)) | READY (rehearsed locally) |
| A6 | Release tag at the reviewed `integration/p1` commit (local tag only until the repo exists) | `integration/p1` fast-forwarded to `v1.0.0-rc1` (`6697d7f`) in R2 with owner approval. The R2 candidate is on `release/r2` with local tag `v1.0.0-rc2` (SHA in `artifacts/release/R2/README.md`); fast-forward of `integration/p1` to it awaits approval | DONE locally: `integration/p1` fast-forwarded to `v1.0.0-rc2` (`0f4f342`) with owner approval. Final candidate: local annotated tag `v1.1.0-rc1` on `release/final-candidate` (SHA in `artifacts/release/final-candidate/README.md`); `integration/p1` is not moved. The final release tag waits for the owner (`OWNER_CHECKLIST.md` item 5) |
| A7 | Frontend F3 local gate at the release commit: Go unit/vet/gofmt, host integration with real VROOM, full race (container), vitest, build, license check, Playwright flags off and flags on, Caddy check, secret scans of files, bundle, reports, screenshots and Git history | `artifacts/frontend/F3/` (F3); rerun at the RC in `artifacts/release/R1/gate/` | DONE locally (F3 and R1) |
| A8 | Web app decision: ship `frontend/dist` with the evaluator deployment (same origin, `/demo/*` disabled, no demo payment route) or serve the API alone. Either way the evaluator contract is the API's | `FRONTEND_DIST` in `deploy/prod.env`; the API is unaffected when no build is mounted. Shipped on Vercel (`frontend/vercel.json`) | DONE (2026-12-27) |
| A9 | Source maps are not published: the build emits none and Caddy answers `*.map` with 404 | `frontend/vite.config.js` `build.sourcemap: false`; `deploy/Caddyfile`; `artifacts/release/PUB/gate/01`–`04` | DONE (owner instruction, PUB-07) |
| A10 | Submission documents: README has setup, `.env.example`, test logins, feature status and an AI usage log; `ARCHITECTURE.md` has the diagram, data model and trade-offs | README sections [Quick start](../README.md#quick-start), [Test logins](../README.md#test-logins), [Feature status](../README.md#feature-status), [AI usage log](../README.md#ai-usage-log); root [`.env.example`](../.env.example) (loads with `config.LoadFrom` in both modes); [ARCHITECTURE.md](../ARCHITECTURE.md) | DONE (published to GitHub); live URLs in README (D7) |

## B. Public repository (P0-02) *(authorization)*

1. Create the repository under the owner's account. Visibility as instructed by the brief.
2. Push `main` and the release tags from a fresh clone of the approved publication branch, following `artifacts/release/PUB/sanitization-proposal.md` §3 (option E1 or E2, chosen by the owner). Repository name: `tomato-live`. **No force push.**
3. Check that the README curl examples, `/docs` and OpenAPI match the deployed behaviour (Redocly 0 errors).
4. Turn on GitHub Actions (P0-17). The workflow must run unit, integration (service containers for PostgreSQL and Redis), race and the secret scan. Record the first green run URL.

## C. Hosting (P0-15) *(authorization)*

The provider-neutral requirements, the owner-authorization actions (O1–O11) and the full procedure are in [DEPLOYMENT.md](DEPLOYMENT.md); exact copy-paste commands for both profiles are in [DEPLOY_RUNBOOK.md](DEPLOY_RUNBOOK.md). The short form:

1. Provision a Linux VM: 2 vCPU, 2 GB RAM or more, Docker 24+ and Compose v2, inbound 80/443 only, SSH restricted.
2. DNS A/AAAA record → VM.
3. Generate on the server: `POSTGRES_PASSWORD` and `JWT_SIGNING_KEY` (`openssl rand -hex 32`). Write `deploy/prod.env` from `prod.env.example` with `DOMAIN` set and the evaluator profile from A5.
4. `docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env up -d --build`. The migrate log must show `[1 … 10]` (0010 is the F2 read-model indexes).
5. Provision the operator admin with `migrate provision-admin` (never over HTTP; credentials kept outside the repository).
6. Exposure check: only Caddy publishes 80/443; 5432 and 6379 are closed from outside; `/metrics` is not public.

## D. Public verification (P0-16, P1-19, P2-09, P3-08/09, P4-04 public parts)

| # | Check | Command |
|---|---|---|
| D1 | Public smoke flags off (M1–M7), from a machine outside the server | `WEBHOOK_SECRET=… bash scripts/smoke.sh https://<DOMAIN>`; expect every check to pass (122 locally). If a frontend build is mounted, "unknown path envelope" gets the SPA page (documented; R1 `gate/07`) |
| D2 | Invariant SQL on the server after the smoke | `… exec -T postgres psql … < tests/sql/p0_invariants.sql` and `p1_invariants.sql`: every row 0 |
| D3 | Codex independent checker on public traffic | `cmd/invariantcheck` (Codex procedure) |
| D4 | P3 moving simulator against the public URL at conservative rates: 200-order delivery, 300/120 s saturation | `scripts/p3/run_scenario.sh` adapted to the public base URL. Coordinate with Codex. Report the full denominator |
| D5 | `/docs`, `/openapi.json`, `/track` reachable over TLS; SSE unbuffered through Caddy | curl with `-N` on `/api/orders/{id}/track` |
| D6 | Bonus demonstration **on a separate, non-evaluator deployment or after the evaluator window**: flags on (`FEATURE_RATE_LIMIT`, `FEATURE_SURGE`, `FEATURE_BATCHING`, optional VROOM overlay) | `scripts/p4/smoke_flags_on.sh <url>` plus the batching smoke in `artifacts/P5/batch-09/gate/` |
| D7 | Record the URL, SHA, image digest and sanitized outputs; update README "Public URL" and ROADMAP statuses | manual |

**Public status, 2026-12-27** (`d3c9924`; evidence `artifacts/release/PUBLIC/README.md`):

| Item | Status |
|---|---|
| D1 | PARTIAL: one-order lifecycle 38/38 on Railway, 37/38 through Vercel (delayed SSE burst tail). The full smoke, which creates many orders, was not run |
| D2, D3 | NOT RUN: need read access to the live database |
| D4 | NOT RUN: no load on free hosting |
| D5 | DONE: `/docs`, `/openapi.json`, `/track` over TLS; SSE 150 s on Railway (unbuffered), 165 s through Vercel (some events delayed) |
| D6 | NOT RUN: optional features stay off |
| D7 | DONE for URLs, commit and outputs; image digest not recorded |
| Operator login | NOT RUN: no operator account was provisioned at check time |

## D′. Bonus demo deployment (optional, F3) *(authorization)*

Only on a **separate host with its own database and Redis**. Never on the evaluator deployment.

1. Copy `deploy/demo.env.example` to `deploy/demo.env` (gitignored) and replace every value. Use a **private** `PAYMENT_WEBHOOK_SECRET`, not the evaluator's public test value. The browser never sees it.
2. Start it:

   ```
   docker compose -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file deploy/demo.env up -d --build
   ```

   Add `--profile vroom` (with `BATCHING_ENGINE=vroom`, `VROOM_URL`), `--profile metrics` (with `PROMETHEUS_URL`) and, only with a licensed extract, `--profile osrm`. On a slow host raise `BATCHING_SOLVER_TIMEOUT_MS`. Rehearsed in R1 as profile B with all three optional profiles (`artifacts/release/R1/gate/11`–`16`).
3. Check that the API logs show `demo_payments=true eval_mode=true`. The config refuses `DEMO_PAYMENTS` without `EVAL_MODE`.
4. Walk `/showcase/journey` once, then the scenarios. Record the URL, SHA and outputs.
5. The demo exposes the eval actor hook publicly, as the evaluator deployment does. Anyone can create demo accounts in their own cohort. Mock money only.

## E. Submission

1. Submission form: public repository URL, public base URL, `/docs` URL, the hook endpoint path, and the admin walkthrough (credentials delivered privately, never in the repository).
2. Final report: what is verified (with evidence paths), what is blocked or disclosed (DECISIONS.md), and which bonuses are live and how they were measured. Batch 9 batching is offline-benchmarked only unless D6 is done.
3. Freeze: no deploys during the evaluation window except documented fixes. Any fix follows the AGENTS.md ADR protocol.

## Deployment blockers (R1, updated R2, 2026-12-25)

Everything that can be done locally is done. These remain, and each needs the owner:

| Blocker | Unblocks | Needed from the owner |
|---|---|---|
| Resolved: hosting (Railway, Vercel, Supabase), TLS on provider domains, public repository, licence | — | — |
| No separate demo host | D′, D6 | whether to run one at all |
| Live database checks | D2, D3 | run the invariant SQL, or authorize it |
| Author email in commit history is a personal address | publication | publish as-is, or authorize a mailmap history rewrite (changes every SHA) — `artifacts/release/R2/publication-readiness.md` |
| No off-host backup storage | daily backups off the VM | storage choice (DEPLOYMENT.md O11) |
| Optional: LLM provider on the demo host | live GroqCloud support on the demo host only (bounded demonstration 11/12, `artifacts/ai/final-verification/eval12/`) | whether to enable it there; a dedicated spend-limited key stored only in `deploy/ai.env` on that host. The evaluator host keeps `SUPPORT_PROVIDER=none` |
| Optional: no licensed OSRM extract | road-aware ETA in the demo | an extract choice under its licence |

## Rollback and recovery (F3-11)

These steps were written for the Compose deployment on one VM. On Railway and Vercel, roll back by redeploying the previous deployment from the provider's dashboard. They never use `down -v`, never delete volumes and never rewrite Git history.

- **Bad release (application).**
  1. Note the previous good image digest and SHA (D7).
  2. Check out the previous tag on the server, then run `docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env up -d --build api worker`. Postgres and Redis keep running.
  3. Migrations are forward-only and additive (0001–0010; F3 adds none). No migration contains `DROP` or `RENAME`, but rolling the binary back across a migration has **not been tested**. Prefer rolling back to the previous tag at the same migration level. Do not run down migrations.
  4. Rerun D1, D2 and D5.
  5. Rehearsed locally in R2 at the same migration level: image r2 → r1 → r2 on live data, 16 s / 15 s, smoke and invariants clean (`artifacts/release/R2/gate/16-…`).
- **Bad web build only.** Point `FRONTEND_DIST` at the previous build directory and run `docker compose … up -d caddy`, or unset it to serve the API alone. The API, the evaluator hook and the webhook are unaffected.
- **Demo profile misbehaving.** Restart the same host without the overlay (`compose.prod.yaml` alone). The demo payment route disappears (404) and every flag returns to off. The demo host never shares data with the evaluator host.
- **Worker crash or restart.** Jobs are durable and leased. Restarting the worker resumes them. This was verified in the P3 chaos run: SIGKILL ×2, with 0 invariant violations (`docs/RECOVERY_MATRIX.md`).
- **Redis loss or flush.** Location becomes UNKNOWN and nobody is revoked. Sessions rehydrate from PostgreSQL, and riders recover on the next ping (P3 chaos run). Rate limiting falls back per process.
- **PostgreSQL.**
  1. Take a scheduled `pg_dump` of the `postgres` service to storage off the host (procedure and cron line in DEPLOYMENT.md §6; off-host storage is an owner decision, O11). Backup → restore into a new database → 0 invariant violations was rehearsed locally in R2 (`artifacts/release/R2/gate/15-…`).
  2. To restore, stop api and worker first, restore the dump into a fresh volume, then start migrate, api and worker, and rerun D1 and D2.
- **Secret exposure.**
  1. Rotate the affected value in `deploy/prod.env` and restart api and worker.
  2. If it was `JWT_SIGNING_KEY`, every issued token and signed page cursor becomes invalid (D42), which is the intended effect: users sign in again.
  3. If it was `PAYMENT_WEBHOOK_SECRET` on the evaluator host, the brief fixes the value; disclose it instead of rotating.
  4. Never commit the new value.
- **Local stable baseline.** `integration/p1` is only ever fast-forwarded. To return to a previous verified state, check out its recorded SHA (ROADMAP progress record) on a new branch. Do not reset the shared branch.

## Known blockers (F3)

- A3 (project license), A8 and A9 (web app shipping and source maps), and every *(authorization)* step: repository, hosting, DNS, CI, publication.
- Public verification of the web app (TLS, SSE through a real CDN or proxy, CSP on a real domain) is pending until an approved deployment exists. It was checked only locally, through Caddy (`artifacts/frontend/F2/deploy-check/`, rerun in F3).
- The guided journey and scenarios need `EVAL_MODE=true`. They are not available on a deployment that disables the eval hook.

## Known limitations to disclose

- The OSRM ETA was verified on a synthetic grid only; production map data (ODbL) is not provisioned.
- No live Anthropic call was made. GroqCloud was demonstrated live on synthetic orders only: 11 of 12 provider-assisted answers on `openai/gpt-oss-120b`, ops copilot 2 of 2. This is a demonstration, not a reliability claim. Support defaults to deterministic templates, and the outage fallback was tested live in R2.
- The restaurant and rider copilots (COPILOT-02, -03) are optional and not implemented (deferred).
- No ML ETA model is used. The LaDe research was closed with no model adopted (`artifacts/ml/RESEARCH_CLOSURE.md`), so no production ML improvement is claimed.
- The rate-limit fallback is per process, not global. Location-ping p50 rises with the limiter on (D35, D39).
- Batching gains are offline and synthetic; it is neutral or slightly worse under saturation (D38). It is off for the evaluator.
- The optional tracker page's local module suite passed 10/10 in CODEX-96. Browser E2E and public TLS/SSE buffering remain pending until an approved public deployment exists.
- `TestConcurrentWakesScheduleDistinctJobs` failed once in a Codex batch-6 full race run (three reruns passed). It is tracked as a possible flake.
