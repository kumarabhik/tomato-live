# Evidence: P0 batch 1 (P0-01 to P0-10)

- **Code commit verified by the gate:** `0b9be8d247a7f3f610f9e353d01914be5263ff6c`, local branch `p0-batch-01` (no remote).
- **Environment:** Windows 11 host, Go 1.26.3, Docker Desktop 29.2.1, `postgres:17.2-alpine` and `redis:7.4.2-alpine` (`maxmemory-policy noeviction`), pinned by digest in deploy/compose.yaml.
- **Redaction:** no JWTs, secrets or passwords are recorded. Request IDs are replaced with `<uuid>` where they appear. The local stack ran with `EVAL_MODE=true` as an isolated local eval environment.

| File | Content | Result |
|---|---|---|
| gate/01-static.txt | `gofmt -l .`, `go vet` (with and without the integration tag), `go build` | clean, exit 0 |
| gate/02-unit.txt | `go test -count=1 -v ./...` | 33 PASS / 0 FAIL, exit 0 |
| gate/03-integration.txt | `go test -tags integration -count=1 -v ./...` (real PostgreSQL + Redis; fresh migrated DB per test) | 51 PASS / 0 FAIL, exit 0 |
| gate/04-race.txt | `go test -race -tags integration -count=1 -v ./...` in `golang:1.26.3-bookworm` (linux/amd64) on the compose network | 51 PASS / 0 FAIL / 0 DATA RACE, exit 0 |
| gate/05-repeat-x5.txt | integration packages (`postgres`, `tests/integration`, `transport/http`) with `-count=5` | ok, exit 0 |
| gate/06-makefile-targets.txt | `make lint`, `make test`, `make integration` in the bookworm container | exit 0 |
| gate/07-migration-and-image.txt | image rebuilt from the commit; `migrate` rerun applies `[]`; schema_migrations checksums; served `/openapi.json` sha256 equals committed file | as expected |
| gate/08-smoke.txt | `scripts/smoke_local.sh` against the compose stack | 15/15 PASS, exit 0 |
| gate/09-invariants.txt | `tests/sql/p0_invariants.sql` via psql on the compose DB | 0 violations (4 READY cohorts, 1241 actors, 800 slots, 0 orders) |
| invariants-negative-control.txt | same SQL on a throwaway DB with guards dropped and violations planted | detects I04, I02, I09, I11 (non-zero counts) |
| invariants-local-compose-db.txt | first invariant run (before the gate) | 0 violations |
| openapi-redocly-lint.txt | `redocly/cli:1.25.15 lint` | 0 errors, 5 warnings (no license chosen; health/docs have no 4XX) |
| operational-checks.txt | Redis stopped then restarted (ready degraded/200, live 200), invalid config refused (exit 1), eval secret refused without EVAL_MODE, admin provisioning plus HTTP login, SIGTERM graceful drain (exit 0) | as expected |
| local-compose-smoke.txt | first smoke run (before commit; the image predated a docs-only OpenAPI fix) | superseded by gate/08 |

## What these results do not cover

- Order create/status, payments, dispatch, tracking and support are not implemented. Their routes answer `501 FEATURE_NOT_READY`. Order and payment invariants are therefore vacuously 0 on live data; the negative control shows the queries do detect violations.
- There is no public deployment or public repository. The CI workflow has not run on GitHub.
- No benchmark was run. The 100/10/200 provisioning time (~113 ms in `TestEvalHookEvaluatorScale`) is one local observation, not a performance claim.

## Reproduce

```sh
docker compose -f deploy/compose.yaml --env-file deploy/.env up -d --build --wait
export TEST_DATABASE_URL="postgres://tomato:<pw>@127.0.0.1:55432/postgres?sslmode=disable" TEST_REDIS_URL=redis://127.0.0.1:56379/1
go test -tags integration -count=1 ./...
# race (Linux container; the Windows host cgo toolchain fails):
docker run --rm --network tomato_default -v "$PWD:/src:ro" -w /src -e GOFLAGS=-buildvcs=false \
  -e TEST_DATABASE_URL="postgres://tomato:<pw>@postgres:5432/postgres?sslmode=disable" -e TEST_REDIS_URL=redis://redis:6379/1 \
  golang:1.26.3-bookworm go test -race -tags integration -count=1 ./...
bash scripts/smoke_local.sh
docker exec -i tomato-postgres-1 psql -U tomato -d tomato < tests/sql/p0_invariants.sql
```
