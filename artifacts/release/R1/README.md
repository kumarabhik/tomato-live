# Release Preparation R1: evidence index

**Branch:** `release/r1` from `integration/p1` @ `bac07a9`. **Go/application tree under test:** `26b06a3`. The commits after it change only documentation, deploy configuration and evidence. **Release image:** `tomato:r1`, `sha256:9a29d83018710267231528cf9497fc14ace27a6f4c0d7e59369a09d15a69d3ee` (`git archive 26b06a3 | docker build`).

**RC SHA:** `6697d7f57437961153777c597d4a3fe7704a6d9f` (local annotated tag `v1.0.0-rc1`; the next commit only records this SHA). `integration/p1` is unchanged at `bac07a9` until owner approval.

**Nothing was deployed or published.** Every result below is local, on one Windows 11 workstation whose Docker VM was shared with other agents' stacks.

## Commits on `release/r1`

| Commit | Content |
|---|---|
| `68f815d` | R1-01: merge `codex/batch-11` @ `05eb23d`. Adds only Codex's files: FoodMatch spec, benchmark, report, `docs/CODEX_STATUS.md` |
| `2604048` | R1-04: `go mod tidy` annotation fix; OSS matrix note; `dependencies.md` |
| `26b06a3` | R1-03/R1-05: demo payment review; demo overlay (optional OSRM and metrics profiles, surge on by default, pass-throughs); Codex handoff |
| `b3fa641`, `819b17e` | R1-05/R1-07: `RELEASE_PROFILES.md`; support-provider pass-through in prod compose; solver-timeout pass-through in the demo overlay; FoodMatch review; gate evidence 01–16 |
| `004e819` | R1-02/06/09: compliance record, `DEPLOYMENT.md`, README, `WALKTHROUGH.md` |
| `553d9a6` and later | R1-10: checklist, ROADMAP, handoff, scans, the remaining gate evidence, this index |

## Documents

| Ticket | File |
|---|---|
| R1-02 compliance (brief absent: documented and requested) | `compliance.md` |
| R1-03 demo payment security review | `demo-payment-review.md` |
| R1-04 dependencies and licences | `dependencies.md` |
| R1-05 profiles | `docs/RELEASE_PROFILES.md` |
| R1-06 deployment procedure | `docs/DEPLOYMENT.md` |
| R1-08 FoodMatch | `foodmatch-review.md` |
| R1-09 README and walkthrough | `README.md`, `docs/WALKTHROUGH.md` |
| Coordination | `CODEX_HANDOFF.md` |

## R1-07 gate (`gate/`)

| # | Check | Result |
|---|---|---|
| 01 | gofmt, go vet (also with `-tags integration`), `go mod verify`, build | clean; exit 0 |
| 02 | unit tests | 40 packages ok, 0 FAIL |
| 03 | release image | built, exit 0 |
| 04 | OpenAPI (Redocly 1.25.15) | valid, 0 errors, 6 warnings (unchanged since batch 9) |
| 05 / 05b | host integration (real PG/Redis, real OSRM grid, real VROOM) | 40 ok. One package failed **4 timing-sensitive tests on the loaded host** (700 ms test-only offer TTLs; one statement timeout). Isolated ×3 rerun: **12/12 PASS**. Both records kept |
| 06–10 | **Profile A** (evaluator, `compose.prod.yaml`, all bonuses off) through Caddy TLS (local CA, no `-k`) | migrations `[1…10]`. Smoke **122 PASS / 1 explained** (SPA fallback for a non-backend path; API 404 envelope confirmed under backend prefixes). SQL p0/p1 and `cmd/invariantcheck`: **0 violations**. SSE Last-Event-ID reconnect **15/15**. Exposure: only Caddy published, metrics not reachable |
| 11–16 | **Profile B** (full demo, + VROOM, OSRM grid, Prometheus) through Caddy TLS | smoke **122 / 1 explained**; batching demo **18/18** ×2; **VROOM proposal applied** (after `BATCHING_SOLVER_TIMEOUT_MS=1500`; at 250 ms the exact planner answered with `fallback=timeout`); surge policy on every offer; rate limit **429 + Retry-After**; demo payment checks; Prometheus targets up. Bonus live **17/17**. Invariants **0 violations** |
| 17 | full race (container, `-race -tags integration`) | 41 packages ok, 370 PASS, **0 FAIL, 0 data races**; 10 env-gated skips |
| 18 | frontend vitest, build, licences, secret scan | **104/104**; build ok; licences ok; no secrets |
| 19 | secret scans: tracked files, every blob on every ref, exact values of the R1 rehearsal secrets | no real credential. Hits are the known synthetic fixtures and gitignored local files (classified) |
| 20 | critical concurrency set ×5 under race (`make concurrency` regex + batch-9 set) | 91 tests × 5 = **455 PASS, 0 FAIL, 0 races** |
| 21 | real-engine tests, verbose (OSRM grid, VROOM v1.15.0) | 6 PASS; 1 SKIP (Monaco real-road extract not available) |
| 22 | Playwright full suite, flags off, `tomato:r1` | **19/19 passed** (14.9 min), exit 0 |
| 23 | Playwright full suite, flags on, `tomato:r1` | **19/19 passed** (15.8 min), exit 0, no flaky |
| 24 | production-style Caddy check (`frontend/tests/deploy/caddy-check.sh`) | **5/5** (backend paths never hit the SPA, SPA fallback and assets, demo route disabled, unbuffered SSE, CSP with no violations) |

**Script errors found and corrected during the gate** (recorded in the files, not hidden):
- the SSE id assertion (the snapshot repeats the last replayed id, by design);
- the demo-pay lifecycle-versus-payment-status assertion;
- a float-formatting comparison;
- a Git Bash path mangling in the exposure check;
- the tracked secret scanner's working directory.

No product defect was found in R1.

**Not rerun, deliberately.** The historical P3 simulator and k6 experiments (`docs/P3_RESULTS.md`) and the batch-8 surge A/B. The application code they measured is unchanged in R1 except for the go.mod annotation change, which changes no versions.

## Docker resources used

`claude-r1-eval` and `claude-r1-demo` were stopped with `down` **without `-v`**; volumes kept: `claude-r1-{eval,demo}_{pgdata,caddy_data,caddy_config}`. `claude-r1-race` and `claude-r1-vroom` were removed after their runs (`--rm` / stopped). `tomato-fe` was recreated on `tomato:r1` for Playwright and left running in the flags-on profile. The Playwright visual specs overwrite the committed F2/F3 screenshots; they were restored with `git checkout` after each run. No `codex-*` or `tomato-qa-kiro-*` resource was touched. Port 18443, held by `codex-batch11-caddy-tls`, was avoided.
