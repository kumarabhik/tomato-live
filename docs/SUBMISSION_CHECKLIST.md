# Final deployment and submission checklist

**Status:** prepared in Batch 9 (2026-12-23). **Nothing here has been executed against a public target.** Every step marked *(authorization)* needs explicit owner approval first. These are: creating the public repository, choosing a hosting provider and spending money, adding DNS records, running GitHub CI, and publishing the URL. Run each step only after its predecessors succeed. Record the real outputs under `artifacts/P0/<run-id>/` (or `artifacts/P3/…` for scenarios). Never record secrets.

## A. Before anything is published

| # | Check | Command / evidence | Status |
|---|---|---|---|
| A1 | The original challenge brief is in the workspace and diffed against `docs/EVAL_COMPATIBILITY.md` (exact routes, hook shape, payment hook, scoring) | Manual. This is still the top open item (EVAL_COMPATIBILITY §5) | OPEN |
| A2 | Local gate green at the release commit: gofmt/vet/build, `go mod verify`, unit, host integration, full race (container), concurrency ×5, migrations, negative controls, invariant SQL, smoke flags off and on, Redocly, secret scan | `artifacts/P5/batch-09/gate/` (Batch 9). Rerun at the final tag | DONE locally for Batch 9 |
| A3 | Choose the project license; `LICENSE` file at the root; THIRD_PARTY_NOTICES and `LICENSES/third-party/` match `go version -m` for the release binary | `go version -m tomato`; owner decision on the project license | OPEN (owner) |
| A4 | Secret hygiene: `deploy/.env` and `deploy/prod.env` are gitignored; no tokens in artifacts | `python -I scripts/p4/secret_scan.py`; `git ls-files deploy/` | DONE locally |
| A5 | The evaluator profile is decided: `EVAL_MODE=true`, `PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test`, **all bonus flags off**: `FEATURE_RATE_LIMIT`, `FEATURE_SURGE_HEATMAP`, `FEATURE_SURGE`, `FEATURE_BATCHING` (A24). `ROUTING_PROVIDER=none` unless a self-hosted OSRM with licensed map data exists. `SUPPORT_PROVIDER=none` unless a key is provisioned | `deploy/prod.env.example`; `deploy/compose.prod.yaml` does not pass any `FEATURE_*`, so they default to off | READY |
| A6 | Release tag at the reviewed `integration/p1` commit (local tag only until the repo exists) | `git tag -a v1.0.0-rc1 <sha>` | OPEN |

## B. Public repository (P0-02) *(authorization)*

1. Create the repository under the owner's account. Visibility as instructed by the brief.
2. Push `integration/p1` as `main`. **No force push.** Push the release tag.
3. Check that the README curl examples, `/docs` and OpenAPI match the deployed behaviour (Redocly 0 errors).
4. Turn on GitHub Actions (P0-17). The workflow must run unit, integration (service containers for PostgreSQL and Redis), race and the secret scan. Record the first green run URL.

## C. Hosting (P0-15) *(authorization)*

1. Provision a Linux VM: 2 vCPU, 2 GB RAM or more, Docker 24+ and Compose v2, inbound 80/443 only, SSH restricted.
2. DNS A/AAAA record → VM.
3. Generate on the server: `POSTGRES_PASSWORD` and `JWT_SIGNING_KEY` (`openssl rand -hex 32`). Write `deploy/prod.env` from `prod.env.example` with `DOMAIN` set and the evaluator profile from A5.
4. `docker compose -f deploy/compose.prod.yaml --env-file deploy/prod.env up -d --build`. The migrate log must show `[1 … 9]`.
5. Provision the operator admin with `migrate provision-admin` (never over HTTP; credentials kept outside the repository).
6. Exposure check: only Caddy publishes 80/443; 5432 and 6379 are closed from outside; `/metrics` is not public.

## D. Public verification (P0-16, P1-19, P2-09, P3-08/09, P4-04 public parts)

| # | Check | Command |
|---|---|---|
| D1 | Public smoke flags off (M1–M7), from a machine outside the server | `WEBHOOK_SECRET=… bash scripts/smoke.sh https://<DOMAIN>`; expect every check to pass (122 locally) |
| D2 | Invariant SQL on the server after the smoke | `… exec -T postgres psql … < tests/sql/p0_invariants.sql` and `p1_invariants.sql`: every row 0 |
| D3 | Codex independent checker on public traffic | `cmd/invariantcheck` (Codex procedure) |
| D4 | P3 moving simulator against the public URL at conservative rates: 200-order delivery, 300/120 s saturation | `scripts/p3/run_scenario.sh` adapted to the public base URL. Coordinate with Codex. Report the full denominator |
| D5 | `/docs`, `/openapi.json`, `/track` reachable over TLS; SSE unbuffered through Caddy | curl with `-N` on `/api/orders/{id}/track` |
| D6 | Bonus demonstration **on a separate, non-evaluator deployment or after the evaluator window**: flags on (`FEATURE_RATE_LIMIT`, `FEATURE_SURGE`, `FEATURE_BATCHING`, optional VROOM overlay) | `scripts/p4/smoke_flags_on.sh <url>` plus the batching smoke in `artifacts/P5/batch-09/gate/` |
| D7 | Record the URL, SHA, image digest and sanitized outputs; update README "Public URL" and ROADMAP statuses | manual |

## E. Submission

1. Submission form: public repository URL, public base URL, `/docs` URL, the hook endpoint path, and the admin walkthrough (credentials delivered privately, never in the repository).
2. Final report: what is verified (with evidence paths), what is blocked or disclosed (DECISIONS.md), and which bonuses are live and how they were measured. Batch 9 batching is offline-benchmarked only unless D6 is done.
3. Freeze: no deploys during the evaluation window except documented fixes. Any fix follows the AGENTS.md ADR protocol.

## Known limitations to disclose

- The OSRM ETA was verified on a synthetic grid only; production map data (ODbL) is not provisioned.
- No live Anthropic call was made (no key provisioned). Support falls back to deterministic templates.
- The rate-limit fallback is per process, not global. Location-ping p50 rises with the limiter on (D35, D39).
- Batching gains are offline and synthetic; it is neutral or slightly worse under saturation (D38). It is off for the evaluator.
- The optional tracker page's local module suite passed 10/10 in CODEX-96. Browser E2E and public TLS/SSE buffering remain pending until an approved public deployment exists.
- `TestConcurrentWakesScheduleDistinctJobs` failed once in a Codex batch-6 full race run (three reruns passed). It is tracked as a possible flake.
