# CODEX-108 through CODEX-119 independent handoff

Date: 2026-12-24  
Codex worktree: `codex/batch-11`  
Integrated baseline reviewed: `integration/p1 @ 2679d2a`  
Claude F3 revision reviewed read-only: `frontend/f3 @ e4b6db1`  
Previous independent F2 verification: `codex/frontend-f2-verification @ 091821d`

## Completed independent verification

### CODEX-108/109: integration and F2 backend

- Branch/worktree inventory was rechecked. Claude’s active worktree remained
  untouched; its only observed untracked content was its own F3 regression
  artifact directory.
- The previous independent F2 verification at `091821d` remains the source of
  the real PostgreSQL/Redis signed-cursor and authorization evidence. It passed
  the targeted readmodel/HTTP/OSRM/promquery unit and race sets.
- On this batch baseline, the same four package groups passed again without
  Docker; unit and `-race` results were both green.
- The F3 evidence on `e4b6db1` records a real-host integration run and full
  race regression with exit code 0. Those are Claude-produced evidence and are
  not relabeled as Codex execution.

### CODEX-110/118: frontend and F3 review

On a separate detached worktree at immutable `e4b6db1`, Codex independently
executed:

```text
npm ci                                      exit 0
npm test -- --run                           103 tests passed / 13 files
npm run build                               exit 0
npm run lint:licenses                       exit 0
npm run scan:secrets                        exit 0
```

The F3 source and evidence were reviewed for workspace routes, support/showcase
flows, server demo payment ownership, production configuration and evidence
wording. Live browser journeys against a fresh isolated backend were not
rerun in this batch because Claude’s Docker race and F3 resources were active;
the existing F3 browser screenshots/evidence remain attributed to Claude.

### CODEX-111: Caddy

The actual F3 Caddyfile was run in two isolated containers against the already
running host backend and the detached F3 build. No application/database stack
was started. HTTP checks observed:

| request | result |
|---|---|
| `/` and `/showcase` | 200 SPA HTML with CSP and `Cache-Control: no-cache` |
| `/assets/missing.js` | 404; no SPA masking; immutable asset cache header |
| `/demo/pay` | 404 JSON `DEMO_PAYMENTS_DISABLED`; no-store |
| `/health/live` | 200 JSON through backend matcher |
| `/openapi.json` | 200 JSON through backend matcher |
| `/docs` | 200 Swagger HTML through backend matcher |
| unknown `/api/*` | 404 backend JSON, not `index.html` |
| unauthenticated SSE route | 401 backend `UNAUTHENTICATED`, not SPA HTML |
| local `tls internal` / `https://localhost` | 200 nested SPA response from inside the Caddy container |

This verifies local TLS rehearsal only. It does not verify public DNS or public
certificate issuance. Authenticated SSE event delivery and reconnection were
not claimed because no authorized session token was used in this isolated
probe. The Caddy access log showed the SSE request was proxied and the backend
returned the expected auth error.

### CODEX-112: support

Support source/tests were reviewed for order binding before provider calls,
ownership, false premises, prompt-injection text, unavailable provider and
deterministic fallback labeling. The focused support/readmodel/HTTP/promquery
unit suite and its race variant both passed. No live LLM provider was used.

### CODEX-113 through CODEX-116: FoodMatch research

The actual shallow FoodMatch checkout was inspected. C++ source locations for
route feasibility, Hungarian assignment, best-first graph expansion, angular
heuristic and DSU clustering are documented in `FOODMATCH_SPEC.md`. The
checkout had no `LICENSE` file, so no source reuse is recommended.

The independent SciPy experiment ran with exit code 0 using seeds
`20261224`/`20261225` for pruning and `20261224`–`20261228` for matching.
Results and limitations are in `FOODMATCH_BENCHMARK.md`. The central findings:

- fixed top-8 sparse pruning cut route evaluations by about 85% but missed
  444/574 and 530/627 feasible pairs in the two snapshots;
- route-aware prefiltering reduced route evaluations about 40% in these
  snapshots while retaining the baseline feasible set under the synthetic
  predicate;
- minimum-cost assignment reduced the route proxy from 71.3004 to 65.0400
  versus FIFO nearest in the five-snapshot sample;
- adding a fixed 420-second delay increased mean wait from 305.3471 to
  725.3471 seconds exactly in the controlled experiment.

Recommendations: top-K pruning **REJECT** as an exact shortcut; route-aware
prefilter **EXPERIMENTAL**; minimum-cost backlog assignment **DEFER** pending
real workload and invariant evidence; fixed seven-minute buffering **REJECT**
as a default; batch-affinity adjustment **REJECT** for this sample.

No production dispatch code was changed and no LaDe training was started.

### CODEX-117: security and publication hygiene

- Frontend F3 secret scan: no secrets in current generated frontend artifacts.
- Tracked/history review classified the three scanner hits as synthetic
  fixtures in `frontend/src/test/secretGuard.test.js`; no deploy `.env` or
  stack environment file was committed and no real credential was found.
- The published evaluator webhook identifier is intentionally documented and
  is not a private credential; non-evaluator webhook secrets remain external.
- No public repository, public URL, DNS, public TLS, CI run or deployment
  credentials were available, so those remain deployment blockers rather than
  verified claims.
- Existing evidence for authorization, SSE privacy, payment replay, capacity,
  uniqueness and worker/Redis recovery was reviewed; no new material defect
  was found in this source-only pass.

## Remaining blockers

1. A Codex-run authenticated browser suite against the immutable F3 stack is
   still pending coordinated Docker availability and credentials.
2. Authenticated SSE streaming/reconnection through Caddy needs a controlled
   session token and should be run with Claude/QA coordination.
3. Public deployment, DNS/TLS, evaluator smoke and repository publication are
   not authorized or available in this batch.
4. FoodMatch results are synthetic research only; no production dispatch
   recommendation is made without real workload measurements.

## Evidence files

- `FOODMATCH_SPEC.md`
- `FOODMATCH_BENCHMARK.md`
- `foodmatch_experiments.py`
- prior F2 evidence: `artifacts/codex/CODEX-98-107-FINAL-HANDOFF.md` on `091821d`
- Claude F3 evidence reviewed read-only under `artifacts/frontend/F3/`
