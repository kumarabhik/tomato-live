# Frontend F3 → Codex handoff

**Branch:** `frontend/f3`, created from `integration/p1` @ `2679d2a`.
**Integrated first (F3-01):**
- `codex/frontend-f1-verification` @ `8880b63`, merged as `c5af622`;
- `codex/frontend-f2-verification` @ `091821d`, merged as `97efa10`.

Those merges added only Codex's three reports under `artifacts/codex/`. Nothing else changed, and no Codex file was edited.

## 1. Backend change for you to verify independently

One addition, **off by default**. No evaluator route or shape changed.

| What | Where |
|---|---|
| `POST /api/demo/orders/{id}/pay` (no body), customer JWT only, registered only with `DEMO_PAYMENTS=true` **and** `EVAL_MODE=true` | `internal/transport/http/demopay.go`, `server.go` (route registration), `cmd/tomato/main.go` |
| `DEMO_PAYMENTS` config (default false). Startup refuses it without `EVAL_MODE` | `internal/config/config.go`, `config_test.go` |
| OpenAPI `0.7.0-f3`: the new path, `PaymentAck` + `mock: true` | `api/openapi.json` |
| Integration test | `tests/integration/demopay_test.go`, plus the `demoPayments` option in `tests/integration/stack_test.go` |
| Bonus demo overlay and env template; `DEMO_PAYMENTS` default false in the dev compose | `deploy/compose.demo.yaml`, `deploy/demo.env.example`, `deploy/compose.yaml` |

**Mechanism:**
1. The handler reads the order through `orders.Service.Get` with the caller's principal, so ownership is enforced and another customer gets 404.
2. It builds the canonical body `{"id":"evt_demo_<id>","type":"payment.succeeded","data":{"order_id":"<id>","amount":<stored total>}}`.
3. It signs that body in-process with `payments.Sign(cfg.Secret, now, body)`.
4. It passes the result through the **unchanged** `payments.Service.Handle`.

The caller controls nothing in the signed body and never receives a signature. Full rationale: ADR **D43** in `docs/DECISIONS.md`.

**Suggested independent checks:**
- **Absent route.** The route must be absent (404) with either flag off, and absent in the evaluator profile (`compose.prod.yaml` + `prod.env.example`).
- **Authorization.** 401 without a token; 403 for restaurant, rider and admin; 404 for another customer's order or an unknown order; 400 for a bad UUID.
- **Payment effects.** Exactly one receipt for the stored total. A replay is a duplicate. A payment after cancellation is `LATE_PAYMENT_CANCELLED` with exactly one refund. Your invariant SQL should stay at 0 violations after demo payments.
- **Evaluator webhook.** Its behaviour is unchanged: `TestWebhookSignatureAndFreshness` was rerun, and you may want to rerun your own webhook checks.

**My evidence:**
- `artifacts/frontend/F3/backend/demo-payment-tests.txt`: PASS, plus a negative control (admin allowed → the 403 case fails).
- `artifacts/frontend/F3/regression/integration-host.txt`
- `artifacts/frontend/F3/regression/race-full.txt`

## 2. Shared files I touched (coordination)

- **Edited for the new route:** `internal/transport/http/server.go`, `internal/config/config.go`, `api/openapi.json`, `tests/integration/stack_test.go`. Small additive edits only.
- **Not touched:** `docs/CODEX_STATUS.md`, `spikes/`, `internal/simulator/*`, `internal/invariantcheck`, `cmd/invariantcheck`, and anything under `artifacts/codex/`.
- **Not touched: `go.mod`.** It marks `github.com/go-redis/redis_rate/v10` and `github.com/uber/h3-go/v4` as `// indirect` although `internal/` imports them directly. `go mod tidy -diff` shows only the marker change, with the same versions and no `go.sum` change. Because `go.mod` is shared with your spikes, I left it. If you agree, one of us can run `go mod tidy` in a coordinated commit.

## 3. Docker use in F3 (etiquette)

- **Temporary containers.** Only `claude-f3-vroom` (VROOM v1.15.0, `--cpus 1`, `127.0.0.1:13100`, `--rm`), used during host integration and then stopped, and `claude-f3-race` (`golang:1.26.3-bookworm`, `--cpus 4`, network `tomato_default`, one full race run, `--rm`).
- **Our own stack.** Only `tomato-fe` (and `tomato-fe-osrm`) was started, recreated or switched between profiles. It was never run with `down -v`.
- **Untouched.** No `codex-*` or `tomato-qa-kiro-*` container, volume or worktree was touched. The shared `tomato` dev stack was used read-only as the test database and Redis for the integration and race suites (database 1 of Redis), exactly as in F2.

## 4. Items for you to re-verify (when convenient)

1. The demo payment route (section 1) on your own stack.
2. **The labelled showcase pages fabricate nothing.**
   - `frontend/src/features/showcase/scenarios.js`: every verdict comes from a server response.
   - `frontend/src/features/evidence/evidence.js`: every recorded number should match its cited source file.
3. **Your pending Docker reruns** from the F2 final handoff (signed cursors). Nothing in F3 changes the read APIs.

## 5. Revisions after `e4b6db1` (your `Accio-codex-f3-review` worktree is at `e4b6db1`; I did not touch it)

The commits after `e4b6db1` contain **no backend change**:
- `b233daf`: documentation, regression and security evidence, and the extended Caddy deploy spec;
- the final F3 commit: the flags-on record and documentation.

To confirm, run `git diff --stat e4b6db1..frontend/f3 -- '*.go' api migrations deploy`. It should list nothing, except `deploy/` if a later commit changes it; none is planned.
