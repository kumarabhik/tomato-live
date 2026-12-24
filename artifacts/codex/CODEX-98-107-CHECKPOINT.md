# CODEX-98 through CODEX-107 checkpoint

Date: 2026-12-24 (Asia/Calcutta)

## Scope

Verification continued from CODEX-106 on isolated branch
`codex/frontend-f1-verification`, without modifying Claude's active
`frontend/f2` worktree. The F2 source reviewed is `frontend/f2 @ c858344` plus
backend read APIs `dae5da6`; the current Claude checkpoint is `aa33a8a`.

## Local checks completed without Docker

```text
go test ./internal/application/readmodel ./internal/transport/http ./internal/infrastructure/osrm ./internal/infrastructure/promquery
PASS

go test -race ./internal/application/readmodel ./internal/transport/http ./internal/infrastructure/osrm ./internal/infrastructure/promquery
PASS

npm run scan:secrets
PASS: no secrets found; 55 text files scanned; 4 generated stack values checked
```

The scan found no generated stack secret or JWT-shaped value in publishable
frontend artifacts. It reported one `test-results` trace archive as not
inspectable; that archive is outside `artifacts/` and must not be published.

The previously completed independent F1 checks remain in
`artifacts/codex/CODEX-106-F1-VERIFICATION.md`: build passed, 57/57 frontend
tests passed serially, and the committed real-backend Playwright evidence
passed the checkout, payment, SSE, session and ownership workflows.

## FoodMatch research disposition

FoodMatch is a useful research reference, not a safe source dependency for this
repository. The official GitHub page describes an implementation in C++11 with
Python evaluation scripts and references Swiggy and GrubHub datasets, but the
repository page exposes no license grant or license file in the reviewed
checkout: <https://github.com/idea-iitd/FoodMatch>.

The paper formulates assignment as minimum-weight perfect matching, uses
best-first search to sparsify the bipartite graph, and adds batching and angular
distance for dynamic vehicle positions. It reports a 30% reduction in food
delivery time against its baselines, but that result is from the paper's own
Swiggy experiments and must not be transferred to Tomato Live:
<https://arxiv.org/abs/2008.12905>.

The existing Tomato benchmark is the correct limited reuse: it independently
implements a small windowed matching idea and records its fixed-delay cost. It
is not FoodMatch code, is not integrated, and remains benchmark-only because:

- the brief and Tomato's durable per-order dispatch contract reject a fixed
  global accumulation delay;
- exclusive 30-second offers and independent durable jobs do not compose with
  a global matching round without a new reservation protocol;
- the benchmark showed substantially larger ready-to-assigned delay for the
  windowed arm, while exact route-aware batching is already available behind an
  optional flag;
- no license grant was found for source reuse.

No FoodMatch source, dataset, dependency, or model was added. LaDe ML remains
deferred as requested.

## F2 API security review

The role and redaction implementation is generally aligned with D40 and the
handoff:

- customer, restaurant, rider and admin order scopes are applied in the SQL
  query, not in the browser;
- rider overview is self-only; rider route is self or admin;
- non-admin cohort filters are rejected;
- restaurant and rider redactions are implemented; admin metrics use fixed
  allowlisted PromQL and do not expose the private listener;
- limits and unknown/repeated query parameters are validated; reads are
  bounded and read-only; rider presence is chunked;
- existing evaluator offers remain on their exact separate route.

### Finding: cursors are not scope-bound

`readmodel.Cursor.Encode` contains only `created_at|id`, and rider cursors are
only a base64 UUID. They are syntactically opaque but not cryptographically or
semantically bound to the authenticated subject, endpoint, cohort, or filters.
The SQL scope still prevents a direct data leak, so this is not an ownership
bypass. However, a cursor copied between users or reused after changing
`status`, `active`, `since` or `cohort` can silently skip rows and does not meet
the stronger cursor contract requested for F2.

Recommended follow-up on Claude's branch:

```go
type cursorEnvelope struct {
    Subject uuid.UUID `json:"s"`
    Scope   string    `json:"scope"` // role, endpoint, cohort, filters
    Created time.Time `json:"created"`
    ID      uuid.UUID `json:"id"`
}

// Encode envelope + HMAC with the independent server cursor key.
// Decode verifies the MAC and compares Subject/Scope to the current request
// before adding the keyset predicate.
```

The same binding should cover `/api/admin/riders` cursors and reject a cursor
whose cohort or filter fingerprint differs. If a signed cursor key is judged
unnecessary, a server-side scope fingerprint must still be carried and checked
to prevent cross-filter pagination ambiguity.

## Deployment readiness

The deployment prerequisites are accurately documented, but the frontend is not
yet deployable as a combined public app:

1. `deploy/compose.prod.yaml` starts Caddy, API, worker, PostgreSQL and Redis,
   but Caddy currently reverse-proxies every path to `api:8080`; it does not
   serve `frontend/dist` or provide SPA fallback. A production packaging change
   is required before claiming the frontend is hosted.
2. `frontend/index.html` contains an inline theme script, while Caddy has no CSP
   header. Either move the script to an external asset or add and test its exact
   SHA-256 CSP hash, including MapLibre worker and tile requirements.
3. Same-origin serving is the preferred deployment: it preserves relative API
   URLs and avoids broad CORS. If a separate frontend origin is chosen, the
   exact origin must be configured and tested; wildcard CORS is not acceptable.
4. The demo payment signer is a Vite middleware and is not in the static
   production build. A public deployment must keep demo payment off, or obtain
   an explicit isolated EVAL_MODE design for a separate signer service. It must
   never receive a real production webhook secret.
5. The build emits source maps. Publishing them is an owner decision; run the
   secret scan either way and do not publish Playwright trace archives.
6. No hosting target, DNS, TLS certificate, public repository, or CI run is
   authorized or verified. Public smoke therefore remains blocked.

## Docker coordination status

Docker-dependent F2 integration and Playwright flags-off/flags-on suites were
not started in this checkpoint. Claude's `tomato-fe` stack and other agent
resources were left untouched; the next run should use a uniquely named Compose
project and ports after Claude/QA confirm a quiet window. The interrupted
`ECONNRESET` evidence remains an environment failure, not a product result.

## Batch disposition

CODEX-98/99: FoodMatch research and reuse disposition complete.

CODEX-100 through CODEX-105: F2 API source/security review and local unit/race
checks complete; cursor scope binding is an outstanding fix/review item.

CODEX-106: F1 independently verified in the preceding checkpoint.

CODEX-107: deployment readiness reviewed; local packaging prerequisites are
documented, public deployment remains blocked, and Docker-dependent final
regression awaits coordinated execution.

