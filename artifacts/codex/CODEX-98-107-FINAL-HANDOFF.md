# CODEX-98 through CODEX-107 final handoff

Date: 2026-12-24 (Asia/Calcutta)

## Immutable revisions reviewed

- Prior Codex checkpoint: `8880b63` (approved).
- F2 frontend: `frontend/f2 @ 5027d6c`.
- F2 backend/read APIs: `dae5da6` plus the integrated candidate at
  `integration/p1 @ 2679d2a`.
- Pagination/deployment fix: `1c73824`, documented as ADR D42.
- Claude's active worktree was not modified.

## Pagination fix: independent verification

The previous finding is fixed. `readmodel.Cursor` now uses a versioned,
HMAC-signed token. The MAC context binds the endpoint, sort order, authenticated
role and subject, normalized filters, cohort and cursor position. Page size is
intentionally not bound. Invalid, legacy, tampered, cross-user, cross-role,
cross-endpoint, cross-cohort and changed-filter cursors all return the same
400 `INVALID_REQUEST` before any database query. The SQL scope remains
authoritative; a cursor is not authorization.

Executed independently in a fresh worktree at `5027d6c`:

```text
go test ./internal/application/readmodel ./internal/transport/http ./internal/infrastructure/osrm ./internal/infrastructure/promquery
PASS

go test -race ./internal/application/readmodel ./internal/transport/http ./internal/infrastructure/osrm ./internal/infrastructure/promquery
PASS
```

The passing readmodel tests include valid continuation, different page size,
cross-user/role/endpoint/cohort reuse, changed filters, normalized status order,
malformed and tampered tokens, and key separation. HTTP tests cover malformed
queries, non-admin cohort rejection, rider ownership and metrics sanitization.
The real PostgreSQL/Redis pagination and cohort tests are present in
`tests/integration/reads_test.go` and F2 evidence, but were not rerun in this
handoff because Claude's explicit Docker-engine-health confirmation was not
present in the conversation.

## Authorization, ownership, cohort and evaluator review

Source analysis confirms:

- `GET /api/orders` scopes customer, restaurant, rider and admin reads in SQL;
- rider overview is same-rider only, while rider route is same-rider or admin;
- non-admin cohort filters are rejected;
- restaurant and rider redaction rules are applied;
- admin PromQL is fixed/allowlisted and the raw metrics listener remains private;
- the evaluator offers endpoint and exact `{"offers":[...]}` response are not
  changed;
- malformed and repeated query parameters are rejected before reads;
- read transactions are bounded and read-only.

F2's committed evidence reports real integration coverage for cross-cohort
orders, redaction, pagination, slot lifecycle, deadlines, OSRM geometry and
admin reads. Docker execution is the only outstanding independent rerun.

## Caddy, SPA fallback, CSP and SSE review

The D42 deployment fix is present in the reviewed source:

- backend paths are matched before the SPA handler, including `/api`, health,
  docs, OpenAPI and `/track`;
- SSE is proxied with `flush_interval -1`, preserving authenticated bearer
  headers and `Last-Event-ID` behavior through the same origin;
- `/demo/*` is explicitly disabled in production;
- immutable caching applies to hashed `/assets/*`, while the SPA shell is
  `no-cache`;
- `try_files {path} /index.html` provides client-route fallback, while missing
  hashed assets remain real 404s;
- `frontend/dist` is mounted read-only by `compose.prod.yaml`;
- the theme script is external (`/theme-init.js`), and the CSP has no
  `unsafe-inline` or `unsafe-eval`; MapLibre worker and OpenFreeMap origins are
  explicitly allowlisted;
- deployment guard tests and the committed browser CSP check cover backend
  route precedence, SPA fallback and role pages.

This is source/evidence verification, not a public TLS smoke claim. No hosting
target, DNS, public URL or GitHub CI run exists.

## FoodMatch timeboxed disposition

The source audit is complete; no new algorithm benchmark was run in this
handoff. FoodMatch's official repository describes C++11 algorithms and Python
evaluation over Swiggy/GrubHub data but provides no reviewed license grant:
<https://github.com/idea-iitd/FoodMatch>. The paper describes minimum-weight
matching, best-first sparsification, batching and angular distance, and reports
results from its own Swiggy experiments:
<https://arxiv.org/abs/2008.12905>.

Tomato's existing benchmark is an independent, executed experiment, not copied
FoodMatch code. Its 30-second windowed arm remains benchmark-only because the
fixed delay conflicts with Tomato's durable per-order jobs and exclusive
30-second offers, and its measured assignment delay tradeoff is already
documented in `artifacts/P5/batch-09/benchmark/`. No FoodMatch code/data or LaDe
training was added.

## Docker coordination and remaining boundary

No Docker-dependent command was started in this final handoff. Claude's
explicit healthy-engine confirmation was not available in the conversation, so
the following remain pending rather than being claimed:

- real PostgreSQL/Redis `tests/integration/reads_test.go` against the signed
  cursor revision;
- flags-off and flags-on Playwright F2 suites;
- real Caddy route/CSP/authenticated-SSE smoke through the production-shaped
  stack.

The next run should use the coordinated unique Compose project/ports agreed
with Claude and QA, and preserve separate flags-off/flags-on evidence.

## Disposition

CODEX-98/99: FoodMatch source research and reuse decision complete.

CODEX-100–105: authorization, ownership, cohort isolation, cursor integrity and
evaluator compatibility source review complete; signed cursor fix independently
verified by unit/race tests.

CODEX-106: F1 independently verified in `8880b63`.

CODEX-107: Caddy/SPA/CSP/SSE source review complete; public deployment remains
blocked and Docker-dependent final checks await explicit coordination.

