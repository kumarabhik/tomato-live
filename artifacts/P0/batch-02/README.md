# P0 Batch 2 evidence (P0-11 … P0-17)

- **Code commit under test:** `dcdb668` on local branch `p0-batch-02` (no remote exists).
- **Date:** 2026-12-22.
- **Machine:** Windows 11 host, Docker Desktop. Race suites ran in `golang:1.26.3-bookworm` (linux/amd64).
- **Dependencies:** PostgreSQL 17.2-alpine, Redis 7.4.2-alpine (`noeviction`), Caddy 2.8.4-alpine (rehearsal only), all pinned by digest.
- **Sanitization:** no tokens, signatures, webhook secret, passwords or personal data. A scan for JWT prefixes, `whsec_`, 64-hex signatures, the user's identity and every generated secret value returned 0 hits.

## Mandatory gate (13 items)

| # | Check | File | Result |
|---|---|---|---|
| 1 | gofmt | gate/01-gofmt.txt | clean |
| 2 | go vet (plain + integration tag) | gate/02-vet.txt | clean |
| 3 | unit tests | gate/03-unit.txt | 45/45 pass |
| 4 | PostgreSQL + Redis integration | gate/04-unit-plus-integration.txt | 91/91 top-level pass (+13 subtests), 0 fail |
| 5 | race detector (linux/amd64 container) | gate/05-race-linux-container.txt | 91/91 pass, 0 `DATA RACE` |
| 6 | repeated concurrency suites | gate/06-concurrency-x5-race.txt | 15 suites ×5 under `-race` = 75/75 pass, 0 data races |
| 7 | fresh-DB migration | gate/07-migrations.txt, prod-rehearsal-exposure.txt | tests pass; fresh volume `[1 2 3]` |
| 8 | existing-DB migration | gate/07-migrations.txt | Batch 1 compose DB upgraded `[3]`, re-run `[]`; `TestMigrateUpgradeFromBatch1Schema` keeps existing rows |
| 9 | OpenAPI validation | gate/08-openapi-redocly-lint.txt + contract tests in gate/04 | `redocly/cli:1.25.15` 0 errors, 5 warnings (no license chosen; health/docs have no 4XX) |
| 10 | local compose smoke | gate/09-local-compose-smoke.txt | 52/52 on the image rebuilt from `dcdb668` |
| 11 | independent SQL invariants | gate/10-invariants.txt | 38 checks, 0 violations |
| 12 | Batch 1 regression | gate/11-batch1-regression.txt | 50/50 Batch 1 tests still pass; 3 strengthened (listed), none weakened |
| 13 | end-to-end payment + lifecycle smoke | gate/09 (and prod-rehearsal-tls-smoke.txt) | create → replay → paid gate → signed payment → duplicate/conflict → extra → correction → accept → READY 501 → cancel → worker refund → late payment: all pass |

## Other files

| File | What |
|---|---|
| invariants-local-compose-db.txt | First invariant run after the populate (before commit; same code). 0 violations. |
| invariants-negative-control.txt | 8 violations planted inside a rolled-back transaction: all 8 detected (outbox gap, idempotency gap, public_version gap, payment_status inconsistency, stray provider movement, I18 amount, DEAD job, prep_due_at). |
| populate-run.txt | `scripts/populate_p0.py` aggregate output (300 scenarios, seed 20261222, API only). |
| prod-rehearsal-tls-smoke.txt | `scripts/smoke.sh` against `deploy/compose.prod.yaml` on this machine over verified TLS (Caddy `tls internal`): 52/52. **Local rehearsal, not public.** |
| prod-rehearsal-exposure.txt | Only Caddy publishes ports; `backend` network is internal; host ports 5432/6379 closed; HSTS and security headers; migrations `[1 2 3]`; worker processed 3 refund jobs; worker SIGTERM exit 0. |

## Population behind the invariant counts (gate/10)

307 orders (81 ACCEPTED/PAID, 123 PLACED/PAID, 3 PLACED/PENDING, 41 CANCELLED/PENDING, 59 CANCELLED/REFUNDED), 1053 order events (849 public), 1053 outbox rows, 307 idempotency rows, 365 payment events = 365 receipts (263 applied), 161 refunds (161 completed, 161 mock provider movements), 26 audited rejections, 161 jobs (161 done, 0 dead). All created through the public API (populate script + smoke runs).

## Commands

```sh
# host (Windows): unit + integration
export TEST_DATABASE_URL="postgres://tomato:<pw>@127.0.0.1:55432/postgres?sslmode=disable" TEST_REDIS_URL="redis://127.0.0.1:56379/1"
gofmt -l . ; go vet ./... && go vet -tags integration ./...
go test -count=1 -v ./... ; go test -tags integration -count=1 -v ./...

# race (the Windows host cgo toolchain cannot run -race)
MSYS_NO_PATHCONV=1 docker run --rm --network tomato_default -v "<repo>:/src:ro" -v tomato-gomod:/go/pkg/mod -w /src \
  -e TEST_DATABASE_URL="postgres://tomato:<pw>@postgres:5432/postgres?sslmode=disable" -e TEST_REDIS_URL="redis://redis:6379/1" \
  -e GOFLAGS=-buildvcs=false -e GOCACHE=/tmp/gocache golang:1.26.3-bookworm go test -race -tags integration -count=1 -v ./...
#   ... and -count=5 -run 'TestConcurrent|TestDeterministic|TestRefund|TestDistinctPayments|TestCancellation' ./tests/integration/

# OpenAPI
docker run --rm -v "<repo>/api:/spec:ro" redocly/cli:1.25.15 lint /spec/openapi.json

# local stack, smoke, population, invariants
docker compose -f deploy/compose.yaml --env-file deploy/.env up -d --build --wait
bash scripts/smoke_local.sh
WEBHOOK_SECRET=<from deploy/.env> python scripts/populate_p0.py http://127.0.0.1:8080 300 20261222
docker exec -i tomato-postgres-1 psql -U tomato -d tomato -v ON_ERROR_STOP=1 < tests/sql/p0_invariants.sql
```

## Not verified (external blockers)

- Public deployment and public smoke (P0-15/P0-16): no hosting target is authorized. See docs/DEPLOYMENT.md for the exact requirements.
- GitHub repository and GitHub Actions CI (P0-02/P0-17): no repository may be created without authorization. Every CI step was run locally (items 1–9), but the workflow itself has never run.
- The original challenge brief is not in the workspace (docs/EVAL_COMPATIBILITY.md §5).
