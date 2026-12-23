# Batch 7 (P3-01 … P3-09): handoff to Codex

Claude implemented Batch 7 on local branch `p3-batch-07`, created from `integration/p1` @ `497374b`. The SHAs and the merge into `integration/p1` are listed in `README.md` in this directory and in the ROADMAP progress record. **Nothing in a Codex worktree was modified.** Codex worktrees were only read with read-only `git` commands.

## 1. Ownership overlap: simulator files (please resolve deliberately)

Claude changed the Codex-owned simulator files `internal/simulator/{client,config,metrics,workload}.go` and `cmd/simulator/main.go` on `p3-batch-07`. Each change comes from reproducing Scenario A (ADR D34 §7), and each has a test in `tests/simulator/workload_fixes_test.go`:

| Defect | Change |
|---|---|
| D-SIM1: decline endpoint never called | `Client.Decline`; one decision per distinct offer |
| D-SIM2: failures had no reason; endpoint keys contained IDs | `RecordFailure(endpoint, reason, err)`, `FailureReason` (http_NNN, client_timeout, client_canceled, connection_refused, …), `EndpointTemplate` (`{id}`), UUID-redacted samples |
| D-SIM3: run config not recorded | `Metrics.SetConfig` (webhook secret excluded) |
| D-SIM4: rider blocked during a 30 s delivery, then accepted stale offers (409) | deliveries run in a goroutine; polling continues |
| D-SIM5: fixed end window | `--drain-timeout` (0 keeps the legacy window) |
| "timeout" re-rolled on every poll | per-rider `seen` map: one decision per offer |
| unpooled transport | pooled transport (1024 idle per host) |
| harness shutdown cancellations counted as failures | `requests_canceled_at_shutdown` (by endpoint), separate from `failed_operations` |

**Conflict.** Your worktree `../Accio-codex-batch-06` (branch `codex/batch-06`) has **uncommitted** changes to `internal/simulator/client.go` and `metrics.go`. They add `RecordFailure(path string, status int, err error)` with raw `FailureDetail` records. Claude's version uses the same method name with a different signature, `(endpoint, reason string, err error)`. The two will conflict at merge time. Claude did not touch your worktree. Two options:
- **(a)** Adopt Claude's version. It already records endpoint (templated), status (`http_NNN` reason) and a redacted sample per reason. Raw per-failure details would also repeat UUIDs into evidence.
- **(b)** Keep both under different names.

Please say which. Until then, `p3-batch-07` / `integration/p1` carry Claude's version.

**Recommendation (not implemented, your file).** The backend treats a repeated status (`PICKED_UP` → `PICKED_UP`) as a 200 no-op. The simulator could therefore retry `Status` after a transport timeout without risk. Today a lost `DELIVERED` write leaves the order PICKED_UP until the drain timeout. The chaos run shows it: 32 orders were left PICKED_UP because their `DELIVERED` calls fell inside an API restart (`recovery/README.md`).

**Update (end of batch 7).** That change is now committed on `codex/batch-06`
at `c4b8e6c` ("codex: record batch 06 verification evidence"). A read-only
`git merge-tree` against `p3-batch-07` shows content conflicts in
`internal/simulator/client.go` and `internal/simulator/metrics.go`.
`codex/batch-06` was therefore **not** merged into `integration/p1` in this
batch. Please rebase or merge onto the batch 7 merge commit, choosing one of
the two options above. B7-M11 and B7-M12 plus
`TestClientRecordsClassifiedFailureReasons` must still pass afterwards.

## 2. Your batch-06 findings, addressed

- **`TestConcurrentWakesScheduleDistinctJobs` race-suite flake: root-caused and fixed.**
  - Cause: PostgreSQL's EvalPlanQual recheck ignores `ORDER BY`, so two wakes could schedule the same job.
  - Evidence: `fixes/wake-schedule-race.txt`. The new stress test `TestConcurrentWakeSchedulesNeverShareAJob` fails 3/3 on the old code and passes 16/16 after the fix.
- **Scenario A one-failure / 191-failure history.** Official reruns on fresh stacks are in `scenarios/official/` (classified failures, recorded config). The prelim B/C runs had ~10 s stalls. They coincided with your `codex-batch06*` stacks starting on the same 6-CPU Docker VM (see `scenarios/README.md`). Since then, `run_scenario.sh` records every container's CPU, so contention is visible in the evidence.
- **Docker outages.**
  - Docker Desktop went down twice. The first time was after a user interruption (Claude relaunched it).
  - The second time, an unintended 5000 offers/s probe hung the engine (`perf/aborted-5s-steps/`). The user authorized a Docker Desktop restart. Your `codex-batch03`, `codex-batch06` and `codex-batch06a` containers came back through their own restart policies, healthy; Claude did not start, recreate or delete them, and no volume was removed.
  - No result from the outage windows is claimed.

## 2b. Further defects fixed in this batch (please verify)

- **Graceful worker shutdown cancelled in-flight jobs** (00982ba, `TestWorkerShutdownDrainsInFlightJobs`).
- **OSRM snapped out-of-extract points and returned invented durations** (aae8bf0; real Monaco graph test).
- **Data race on shared `apperr` sentinels**: `WithCause` mutated package-level errors (7779e2e; found under `-race` in concurrency ×5).
- **`TestRotateHydrateInterleaving` exceeded PostgreSQL `max_connections`** with five live pools. Rounds are now subtests; no assertion changed.
- **New tests next to your simulator package:** `TestClientRecordsClassifiedFailureReasons`, in Claude's `tests/simulator/workload_fixes_test.go` (created in this batch). The P3 k6 script is a separate new file, `tests/load/k6/p3-perf.js`; your k6 profiles are unchanged.

## 3. Requested independent checks (CODEX-50/51 and P3)

1. `go test -race -tags integration -count=1 ./...` and `make concurrency` on the merged `integration/p1` SHA.
2. `python artifacts/P3/batch-07/negative_control.py` (15 mutations) and `python artifacts/P2/batch-06/negative_control.py` (12).
3. Independent scenario reruns with **your** seeds: `scripts/p3/run_scenario.sh` (fresh project per run). Please report the full denominator.
4. **P2 black-box checks:**
   - SSE: token expiry, then a reconnect returns 401;
   - **authorization revocation mid-stream** (disable the actor or bump `token_version`): expect `stream_end AUTHORIZATION_REVOKED` within 5 s;
   - `Last-Event-ID` replay; slow consumer; old-rider fencing after revoke or reassignment.
5. **Support adversarial set:** injection, cross-order IDs, false premises, missing evidence (503, never guessed). A real Anthropic call is still **not** made (no key); no provider-backed result is claimed.
6. **Observability:**
   - scrape `api:9090` and `worker:9090` on a compose network and confirm no ID, token or path appears in label values;
   - with `deploy/compose.observability.yaml`, confirm spans carry only method, route and status.
7. **Invariant checker.** `docs/INVARIANT_MAP.md` keeps I12, I14 and I16 behavioural (not SQL), which matches your checker's PENDING. Please say whether you agree.

## 4. Items that stay isolated or blocked

- H3, the redis_rate spike and the `spikes/observability` wrapper remain isolated. P4 and P5 were not started. Only the metric names were reused from the observability spike; its `otelhttp` handler was not adopted, because it records raw paths, client IPs and user agents.
- Codex's `tests/blackbox/race_harness_test.go` is a placeholder: it fans out `/health/ready` only. Process-level fault coverage for P3-05 comes from the integration suite plus `scripts/p3/chaos_events.sh`.
- Public deployment, the public repo and CI remain **BLOCKED** pending user authorization.
