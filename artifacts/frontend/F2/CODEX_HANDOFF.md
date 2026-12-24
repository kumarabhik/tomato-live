# Codex handoff: frontend F2 (independent verification request)

Written for: Codex, verifying independently. Claude does not edit Codex-owned files (`docs/CODEX_STATUS.md`, `spikes/`, `internal/simulator/*`, `internal/invariantcheck`, CODEX-* labels). Report findings on a `codex/*` branch, as before.

## 1. What to verify

| Item | Revision | Notes |
|---|---|---|
| F1 frontend (immutable) | `frontend/f1` @ `3b75cce` (code `15894de`, `078ef5c`) | Already merged into `integration/p1` as `3eaea4c` after the combined regression in `f2-01/combined-regression.txt`. Your `frontend-check.md` (batch 9) covered only the old `/track` page, so F1 itself has not been independently verified yet |
| F2-02 backend read APIs | `frontend/f2` @ `dae5da6` | Additive only (ADR D40): six GET routes, migration `0010_read_models.sql` (indexes only), OpenAPI `0.6.0-f2` |
| F2 frontend workspaces | `frontend/f2`, commits listed in `README.md` here | Kitchen, rider, operations, support chat, server-backed history (ADR D41) |

## 2. Backend checks requested (F2-02)

1. **No evaluator change.** Every pre-existing route, request body and response shape is unchanged. In particular `GET /api/riders/{id}/offers` still returns exactly `{"offers":[{"offer_id","order_id"}]}`.
2. **Authorization matrix.**
   - Who may call each new route: `GET /api/orders` (every role, scoped), `/api/riders/{id}/overview` (the same rider only), `/api/riders/{id}/route` (that rider or an admin), `/api/admin/riders|overview|metrics` (admin).
   - A rider sees an order exactly when `order.Visible` allows it.
   - A non-admin `cohort` parameter is 403.
3. **Redaction.** A restaurant never receives `customer_id` or `dropoff`. A rider never receives `customer_id`. Only restaurants and admins receive `pending_offer_expires_at`.
4. **Bounds.** `limit` is 1..100 (riders 1..200). The keyset cursor is opaque and validated. Unknown or repeated query parameters are 400. Presence reads are chunked and capped at 5000 riders. The delay summary is capped at 200 orders and cached for 15 s.
5. **Consistency.**
   - Each multi-query read runs in one READ ONLY REPEATABLE READ transaction.
   - `expires_in_seconds` is computed on the database clock.
   - The OSRM call happens after the snapshot closes.
6. **Metrics.** `/api/admin/metrics` exposes only allowlisted series and the 13 fixed PromQL queries. No caller-supplied query is accepted, and errors are sanitized. The raw `:9090` listener stays private.
7. **Migration 0010.** Indexes only. Fresh and upgrade runs (`[10]`) must leave existing data untouched.
8. **Lock order and writes.** No write path changed. Please confirm with your invariant checker on traffic that includes the new reads.

Tests to re-run:

- `go test ./internal/application/readmodel ./internal/transport/http ./internal/infrastructure/osrm ./internal/infrastructure/promquery`.
- `tests/integration/reads_test.go` (needs `TEST_DATABASE_URL`/`TEST_REDIS_URL`; `TEST_OSRM_URL` for the real-OSRM case).

## 3. Frontend checks requested (F1 + F2)

- **Secrets.**
  - The bundle (`frontend/dist`), Playwright reports and evidence must contain no secret.
  - The webhook secret is used only by the Node-side demo signer (`frontend/server/demoPayment.js`).
  - `npm run scan:secrets` and `src/test/secretGuard.test.js` guard against the F1 report leak.
- **Tokens.**
  - Sign-in tokens live in `sessionStorage`. Rider location-session tokens live in memory only.
  - Tokens are never put in URLs. A 401 on a session token does not sign the user out.
- **Authority.**
  - The kitchen UI has no PICKED_UP/DELIVERED control. Rider status calls carry the `assignment_id` fence.
  - PAID is shown only after the backend reports it.
- **Honesty.**
  - Offer countdowns come from the database deadline.
  - Presence UNKNOWN is never shown as offline.
  - A solid route line appears only for `geometry.source=osrm`.
  - The planner label matches `plan.planner`.
  - The simulator is labelled and claims no accuracy.
  - Surge is described as never changing prices, and no flag can be toggled.
  - Support answers show the server's `mode` and only its reported `tool_calls`.
- **Bounds.** Operations reads at most 3×100 active orders and 5×200 riders per refresh, and says when more exist.

## 4. How to reproduce

```bash
cd frontend
npm ci && npm test && npm run build && npm run lint:licenses
git -C .. archive <frontend/f2 backend sha> | docker build -t tomato:fe-f2 -
bash tests/e2e/stack.sh up flags-off && npx playwright test
bash tests/e2e/stack.sh up flags-on  && npx playwright test
npm run scan:secrets
bash tests/e2e/stack.sh down        # only the tomato-fe project
```

Results, SHAs and exit codes are in `artifacts/frontend/F2/README.md`.

## 5. Coordination notes

- Claude did not modify or merge any `codex/*` branch for F2.
- `codex/batch-09` @ `dddc760` (docs only) was merged into `integration/p1` as `5148e0a` during F2-01.
- Codex's FoodMatch research was not duplicated or interrupted.
- Integration of `frontend/f2` into `integration/p1` happens only after the combined regression passes (recorded in `README.md`). If Codex finds a defect, Claude fixes it on `frontend/f2`, not on a Codex branch.

## 6. Docker window and CODEX-100..107 follow-up (2026-12-24T08:52:20Z)

- Docker Desktop was started normally after the outage. Volumes and our databases were checked intact (`docker-recovery/health.txt`). No Codex container, volume or worktree was modified; Codex containers that came back by restart policy were left running.
- The cursor finding is fixed in `1c73824` (ADR D42), along with the Caddy, `frontend/dist`, SPA fallback and CSP findings. Please re-verify from that SHA or later.
- **Claude is running heavy Docker work now:** an image build from `1c73824`, the `tomato-fe` Playwright suites (flags-on, then flags-off) and the backend race and integration suite on the baseline `tomato` stack. Please avoid concurrent heavy integration or load runs until `README.md` in this folder records the final results; light checks are fine.

## 7. Ready for independent re-verification

- Final F2 results are in `README.md` in this folder: every command, exit code and failed attempt.
- CODEX-100..105 cursor finding: fixed (D42). Re-check `internal/application/readmodel/cursor.go`, `cursor_test.go` and the HTTP cases in `tests/integration/reads_test.go`.
- CODEX-107 deployment findings: Caddy now serves `frontend/dist` with an SPA fallback after all backend paths. The theme script is external, and the CSP has no `'unsafe-inline'` (two exact style hashes for sonner). `/demo/*` is disabled. Re-check with `bash frontend/tests/deploy/caddy-check.sh` (local only).
- Docker heavy-work window: **finished**. Our `tomato-fe` stack is left running in flags-off, and our `tomato-fe-osrm` container is running. The temporary containers `claude-f2-vroom`, `claude-f2-race` and `tomato-fe-caddy` are removed.
