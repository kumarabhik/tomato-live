# Batch 9 (P5) evidence

- **Branch:** `p5-batch-09`, created from `integration/p1` @ `de90fcf`.
- **Batch commits:**
  - `6502231`: batch-6 Codex evidence preserved.
  - `751abaa` and `ec5a6e0`: batching.
  - `0f0f0e3`: P4 hardening.
  - `ba0cbc7`: ML experiment.
  - `5e28a2c`: benchmark.
  - `cabb3e1`: docs.
  - `372587f`: scripts and handoff.
  - `47f2269`: negative-control gap tests.
  - The final evidence commit.
- **Environment:** Windows 11 host with 16 logical CPUs, Docker Desktop, Go 1.26.3. The race runs used `golang:1.26.3-bookworm` with `--cpus 4` on `tomato_default`.
- **Secrets:** the DB password is read from `deploy/.env` and is never printed.

## Gate (`gate/`)

| File | Check | Result |
|---|---|---|
| `01-gofmt-vet-modverify-build.txt` | gofmt, vet (with and without the integration tag), `go mod verify`, build @ `cabb3e1` | all clean, exit 0 |
| `02-unit.txt` | `go test ./...` | 38 packages ok |
| `03-integration-host.txt` | `go test -tags integration -p 2 ./...` on real PostgreSQL and Redis, plus real VROOM (`TEST_VROOM_URL`) | 39 packages ok, exit 0 |
| `04-race-full.txt` | full race in the Linux container, integration tag | 39 packages ok, 339 top-level tests passed, **0 data races**, 9 env-gated skips (OSRM, VROOM, probes, benchmark) |
| `05-concurrency-x5.txt` | `-race -count=5` over `TestBatching*`, `TestRateLimit*`, the shared evaluator IP test, `TestConcurrentWakesScheduleDistinctJobs`, `TestLoginBcryptBound` and the engine-fallback tests | 130 passed, 0 failed, 0 races (5 skips: real VROOM is not reachable from the container network) |
| `05b-new-tests-race-x3.txt` | the two gap-closing tests, `-race -count=3` @ `47f2269` | 6/6 pass, 0 races |
| `06a-negative-control-FIRST-gaps-M1-M9.txt` | first negative-control run | **9/11**. M9 (exact active stop set at accept) had no test: **a real gap**. M1 (per-step load check) was an equivalent mutant, because Validate rejects more orders than capacity up front. M4 was "detected" only by a compile error |
| `06-negative-control.txt` | after `TestBatchingMalformedProposalAtAcceptUsesFIFO` (4 tampered sequences) and `TestEvaluateRejectsOverCapacityInterleaving`, with M1 retargeted at both capacity guards and M4 reworded | **11/11 detected** |
| `07-compose-recreate-migrations.txt` | image rebuilt (`sha256:7afd87ae0595`); dev stack recreated **without `-v`**, flags off | migrate applied `[9]`; config `feature_batching=false batching_engine=exact` |
| `08-smoke-local-flags-off.txt` | `scripts/smoke.sh` against the dev stack (M1–M7 plus the tracker) | **124/124** |
| `09-invariants-flags-off.txt` | `tests/sql/p0_invariants.sql` + `p1_invariants.sql` (including the 3 P5 checks) on the dev DB | 84 checks, **0 violations** |
| `10a-flags-on-smoke-FIRST-overlay-missing-api-VROOM_URL/` | first flags-on attempt | **Overlay defect:** `VROOM_URL` was set on the worker only, and the API's config validation refused to start. Fixed in `deploy/compose.vroom.yaml` |
| `10-flags-on-smoke/` | `scripts/p5/smoke_flags_on.sh`: isolated project, `FEATURE_RATE_LIMIT`, `FEATURE_SURGE` and `FEATURE_BATCHING` on, `BATCHING_ENGINE=vroom` with the real VROOM container | smoke **124/124**. Live batching demo **18/18**: order B was offered 3 s after READY to the rider already holding A; the proposal (engine `vroom`, 4 stops, marginal 719 s) was **APPLIED** at accept, and `route_plan_decided` shows `stops_before=2`. The planner metrics show 10 VROOM engine calls, 9 under 100 ms and all under 250 ms, with 0 fallbacks. Invariants: 84 checks, 0 violations. The project was removed after the run |
| `11-redocly.txt` | `redocly/cli:1.25.15 lint` | valid, 0 errors, 6 warnings. The 6th warning is the 4xx rule on `/track`, from the tracker merge before this batch. `api/` is unchanged in batch 9 |
| `12-secret-scan.txt` | `scripts/p4/secret_scan.py` over batch-9 outputs, docs, scripts, internal and tests | 290 files, **0 hits** |

The host integration and full race ran at `cabb3e1`. Later commits changed only tests, scripts, docs and the compose overlay. The new tests were run separately (`05b`), and every remaining step (06–12) ran at `47f2269` or later.

## Other evidence

- `vroom/real-vroom-vs-exact.txt`: 200 seeded problems; 0 feasibility disagreements; VROOM p50 41 ms and p95 96 ms (1 CPU).
- `p4-hardening/`: the rate-limit fallback repro (5/20 before the fix, 0/20 after), the bcrypt probe, and verification.
- `benchmark/`: offline seeded policy benchmark (3 scenarios × 3 seeds). Batching helps when riders have slack and is neutral or slightly worse under saturation; windowed matching adds minutes of delay.
- `ml/`: LaDe residual-ETA experiment. Mean and median improve while the tail gets worse, and the domain does not transfer. **Not integrated.**
- `negative_control.py`: the batch-9 mutations.
- `CODEX_HANDOFF.md`: shared-file changes, requests (CODEX-82), and the next migration number, 0010.

## Integration

The integration merge SHAs and the combined regression results are recorded in `combined/README.md` once that step has run.
