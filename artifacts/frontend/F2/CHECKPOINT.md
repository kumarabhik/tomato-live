# Frontend F2 checkpoint (paused: Docker Desktop engine unresponsive)

> **Superseded.** Docker recovered on 2026-12-24 and all the work below was completed. Final results are in `README.md`; this file is kept as the record of the pause.

Date: 2026-12-24. Branch `frontend/f2` (worktree `Accio-frontend`). Not merged into `integration/p1`.

## Committed
| SHA | Content |
|---|---|
| `5148e0a` | Base: `integration/p1` (F1 + codex/batch-09 merged; F2-01 checkpoint) |
| `dae5da6` | F2-02: role-scoped read APIs, migration 0010 (indexes only), OpenAPI 0.6.0-f2, ADR D40 |
| `c858344` | F2-03..F2-10 frontend workspaces, support chat, flags-on E2E stack, docs, ADR D41 |
| this commit | Checkpoint, Codex handoff, deployment prerequisites, F2-01 regression log, interrupted-run evidence |

## Verified before the interruption (commands run, exit codes observed)
- F2-01 combined regression on `integration/p1` @ `5148e0a`: see `f2-01/combined-regression.txt`.
- F2-02: Go unit tests 0, gofmt/vet clean, integration read tests 6/6 on real PG/Redis, real-OSRM geometry test passed.
- Frontend: vitest 78/78 (exit 0), `vite build` 0, license check 0.
- Playwright `f2-journey -g "one order"` against the flags-on stack: passed in this session.
  Its raw log was overwritten by the next run and is NOT preserved, so it must be re-run before it counts as evidence.

## Interrupted / not yet valid
- `f2-journey -g "batched"`: failed after 8.9 s with `ECONNRESET` on `/api/auth/login` because the Docker engine stopped responding.
  This is an environment failure, not a product result. Evidence: `interrupted/` (results JSON and error context; the trace zip was not copied).

## Not yet run (Docker-dependent)
1. `bash tests/e2e/stack.sh up flags-on`, then the full Playwright suite (journey, admin, f2-journey x2, f2-access, visual, visual-f2).
2. `bash tests/e2e/stack.sh up flags-off`, then the same suite again, with results kept separate.
3. Inspect screenshots at 1440/1024/390 in light and dark.
4. `npm run scan:secrets` over the new outputs.
5. Full Go suite plus race and integration tests.

## Remaining after that
- `artifacts/frontend/F2/README.md` with final SHAs, commands, exit codes and results; ROADMAP F2 section.
- Commit, combined regression, then `--no-ff` merge into `integration/p1`. Stop; no F3, no deploy.

## Environment notes
- Our own compose projects: `tomato-fe` (E2E stack) and container `tomato-fe-osrm`. Nothing was deleted; no `down -v` was run during the outage.
- Other agents' containers and worktrees were not touched.
