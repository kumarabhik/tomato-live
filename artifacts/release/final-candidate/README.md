# Final candidate `v1.1.0-rc1` (local only)

Claude executed every check in this folder. No independent reviewer (Codex) re-ran them. Nothing was pushed, published, provisioned or deployed. FINAL-09 and FINAL-10 wait for owner approval.

## Identity

| Item | Value |
|---|---|
| Branch | `release/final-candidate`, from `ml/batch-01` @ `ee9c53d` |
| Commits in this phase | `2975d06` FINAL-02 (frontend research page), `f2fe34e` ML-09 … 12 (research closure), `8034112` FINAL-05 evidence and FINAL-06 docs, then this evidence index |
| Tag | `v1.1.0-rc1`, annotated, local, → `8034112` (tag object `e169f49`) |
| Application tree | Identical to `f2fe34e`: `git diff f2fe34e 8034112` touches only docs, `artifacts/` and one Playwright spec line |
| Image tested | `tomato:final-rc`, built from `git archive f2fe34e`, sha256 `a50b6326040b4611091a7af2a71b7bb86d991d94f73c036e438ab06778dc93e5` |
| Existing tags | `p3-local-baseline`, `v1.0.0-rc1`, `v1.0.0-rc2`: unchanged |
| Integration | No merge was needed: every release, AI and ML branch is an ancestor of `ml/batch-01`. `codex/batch-06` (simulator conflict) and `infra/codex-simulator` (superseded) stay unmerged, as recorded before (D50). `integration/p1` was not moved. Worktrees and agent branches are untouched |

## What the candidate contains

The P0–P5 backend and the evaluator contract are unchanged since `v1.0.0-rc2`, with D44 (webhook hex case) included. On top of that:
- the optional web app;
- the support provider port, with grounded GroqCloud assistance (D49). It is off by default and off in the evaluator;
- the admin-only operations copilot (D48). It is 404 whenever `EVAL_MODE=true`;
- the ML research closure and the updated research and evidence pages (FINAL-02).

No production code changed in ML-05 … ML-12 or FINAL.

## Verification results (gate/)

| # | Check | Result |
|---|---|---|
| 01 | gofmt, go vet, build, `go mod verify`, `go mod tidy -diff`, unit | all exit 0; 42 packages ok |
| 02 | vitest, production build, source maps, licences, research pytest | 120/120; build ok; 0 maps; licences ok (first attempt used a wrong script name, recorded); pytest 20/20 |
| 03 | Release image | built, exit 0 |
| 04 | OpenAPI (Redocly 1.25.15) | valid, 6 warnings (same as R1) |
| 05 | Full race + integration, real PostgreSQL 17 and Redis, container `--cpus 3` | exit 0; 43 packages ok; 430 PASS; 0 FAIL; 0 DATA RACE |
| 05b | Concurrency suites ×5 (`make concurrency` set, race detector) | exit 0; 280 PASS; 0 FAIL; 0 races |
| 06–11 | Profile A (evaluator): `compose.prod.yaml`, `EVAL_MODE=true`, flags off, `SUPPORT_PROVIDER=none` | brief conformance 68/68; deterministic support 51/51; invariants PASS; smoke 122/123 (below); only Caddy published, on loopback; no Groq key in any container |
| 12–17 | Profile B (demo): `+ compose.demo.yaml`, VROOM, OSRM on a synthetic grid, Prometheus, `DEMO_PAYMENTS` | batching 18/18; bonus 17/17; demo payments 31/31; invariants PASS; smoke 122/123 (below) |
| 18 | Playwright flags off (22 tests) | final run 22/22 on a fresh stack; earlier attempts and their causes recorded |
| 19 | Playwright flags on (22 tests) | 22/22 |
| 20 | Repository secret scan of the worktree | 0 real credentials; 14 hits classified (gitignored cache, deliberate test fixtures, quoted fixtures) |
| 21 | FINAL-08 publication scan of the tag | 0 secret values in 2,424 blobs and 154 commit messages; no provider keys, weights or LaDe raw data |
| 22 | Frontend assets at the tag | 0 secrets (exact values and patterns), 0 source maps, licences ok |

**Known smoke failure (both profiles, same as R1 and R2).** The check "unknown path envelope" gets 200 instead of the JSON 404. Caddy's SPA fallback serves `index.html` for unknown paths, and that includes `/metrics`. That response is HTML and has no Prometheus content; Prometheus is only on the private `:9090` port.

**Skipped tests (05; all env-gated).** Real OSRM/VROOM engines were not in the test container:
- `TestLegsAgainstRealEngine`
- `TestTableAgainstRealEngine`
- `TestRoutePlanETAWithRealOSRM`
- `TestRiderRouteGeometryWithRealOSRM`
- `TestOSRMRealRoadNetworkMonaco`
- `TestBatchingWithRealVROOM`
- `TestRealVROOMAgreesWithExactPlanner`

Opt-in probes and benchmarks:
- `TestBcryptContentionProbe`
- `TestBatchingPolicyBenchmark`
- `TestDispatchRaceScenarios`

Profile B and Playwright flags-on run against real VROOM and OSRM, using a synthetic grid with no real map data.

**What went wrong during the run, kept in the evidence:**
- **Profile B, first start (gate 12 note).** My rehearsal script named the OSRM files `grid.osrm` while compose serves `region.osrm`. That run's results were discarded. After the fix, the profile was recreated and every check was rerun.
- **Playwright flags off, first attempt.** Two failures:
  - My FINAL-02 heading rename was missing from one e2e spec. The spec now expects the new heading; no assertion was removed.
  - Operator sign-in exceeded its 20 s wait while the host was saturated: login took 21 s, from bcrypt under contention.

  The fix was to stop the load, not to change timeouts. The owner closed a desktop game, and on owner instruction I stopped the six idle stacks of other sessions with `docker stop`, deleting nothing. Both suites then passed in full.

## FINAL-04 observability

These existing series are present on the private metrics port in both profiles:
- API: `http_requests_total`, `support_answers_total`, `support_tool_calls_total`, `eta_computations_total`, `eta_provider_requests_total` (profile B), `offer_outcomes_total`, `sse_events_total`
- Worker: `dispatch_attempts_total`, `worker_executions_total`

The Groq provider is bounded by the 8 s timeout and the two-stage protocol. No model metric exists and none was added, because no model runs.

## ML decision

**Not adopted** (ML-10). The owner accepted this on 2026-12-26. The protocol was frozen at `174969f` before any result.

The selected model was direct LightGBM Huber. Compared with the SPEED baseline:
- **Fresh Yantai holdout:** MAE improves by 6.8% (95% CI of ΔMAE −9.87 … −7.44 min). That gate passes.
- **Jilin:** MAE improves by only 0.8% (95% CI of ΔMAE −3.50 … +1.67 min), which fails the frozen Jilin gate.
- **Quantile model:** fails. P90 coverage is 0.898 on Jilin and 0.887 on Yantai, but coverage of long deliveries is only 0.33 and 0.53.

The gates were not changed. ML-09 is deferred until target-domain data and another fresh holdout exist. ML-11 is not applicable.

The deterministic ETA, OSRM routing and route-aware planning are unchanged. No LaDe prediction reaches the service or the UI as an order fact: there is no LaDe, LightGBM or ONNX reference in `cmd/` or `internal/`.

Write-ups: `artifacts/ml/RESEARCH_CLOSURE.md`, `artifacts/ml/batch-02/BENCHMARK.md`, `MODEL_CARD.md`. Raw data and models stay local and gitignored.

## Groq status

- **Demonstrated, not production-grade.** The final 12-question synthetic evaluation scored 11/12 with 24/24 requests (`artifacts/ai/final-verification/eval12/README.md`), and the operations copilot answered 2/2 live.
- **No Groq request was made in this phase.** Both rehearsal profiles ran with `SUPPORT_PROVIDER=none`.
- **Profile rule:**
  - The evaluator keeps `SUPPORT_PROVIDER=none`.
  - Groq may be enabled only on a separately configured demo host, with the key in that host's env file and nowhere else.
  - The copilot needs a non-evaluator deployment, because both release profiles set `EVAL_MODE=true`.

## Deferred features

- Restaurant copilot (COPILOT-02)
- Rider copilot (COPILOT-03)
- COPILOT-08
- ML-09 (FDNET / M2G4RTP features)
- FINAL-03 (H3 demand forecasting)
- Public repository, CI, deployment and public smoke (FINAL-09 / 10)

## Owner decisions still open

These are in `artifacts/release/PUB/OWNER_CHECKLIST.md`, which is preserved unchanged:
- Project licence (A3).
- Private-path redaction in committed evidence (PUB-03): 27 files in the tree, the same set as `release/publication`.
- Commit author email: every commit uses a personal university domain, so a rewrite or keep decision is needed.
- Web app shipped with the evaluator deployment or not (A8).
- Hosting target and DNS.
- Whether to provision a GroqCloud key on a demo host.
- Which candidate to publish (`v1.0.0-rc2` or `v1.1.0-rc1`), and whether to fast-forward `integration/p1`.

## Deployment readiness

- The candidate is ready to deploy locally by the runbook (`docs/DEPLOY_RUNBOOK.md`, example tag `v1.1.0-rc1`). Both profiles were brought up from a clean state, checked and torn down here.
- It is **not** deployed publicly. No public URL exists.

Not claimed:
- validated 50,000 orders/day capacity;
- production-grade Groq reliability;
- a production ML ETA improvement;
- public deployment;
- independent verification.

## Reproduce

- Profiles: `RC_SCRATCH=<private dir> bash artifacts/release/final-candidate/tools/rc_stack.sh a-up|a-check|b-up|b-check|b-down|a-down <gate dir>`. Run in that order: the demo-payment check needs profile A up. Env files are generated in `RC_SCRATCH` and are never printed.
- Publication scan: `python -I artifacts/release/final-candidate/tools/pubscan_final.py <repo> <ref> <env files…>`. It prints key names only.
- Playwright: an isolated copy of `frontend/`, with the project and ports renamed (diff in gate 18), so that no other session's stack is touched.
