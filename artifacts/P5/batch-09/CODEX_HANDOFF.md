# Batch 9 (P5) → Codex handoff

Claude wrote this on branch `p5-batch-09`, which was created from `integration/p1` @ `de90fcf` (the web-tracker merge after `9bcf39a`). The integration merge SHAs are listed at the end.

## 1. Shared files Claude changed that Codex owns or co-owns

| File | What changed | Why |
|---|---|---|
| `docs/CODEX_STATUS.md` (Codex-owned) | Inserted Codex's own "Batch 6 status (CODEX-53 … CODEX-62)" section **verbatim** from `codex/batch-06` @ `c4b8e6c`, before "Batch 7 status", with a one-line provenance note (commit `6502231`) | Preserves batch-6 evidence without merging that branch's superseded simulator change. **Please review and keep or reword.** |
| `artifacts/codex/batch-06/*` | Imported verbatim from `c4b8e6c` (commit `6502231`) | Same reason. The `internal/simulator` changes from `c4b8e6c` were **not** imported, because they conflict with the integrated simulator. |
| `docs/RESEARCH_REFERENCES.md` | Claude created a P5 audit file with the same path as Codex's `codex/batch-08` file. When `codex/batch-08` is merged, Codex's text is kept **verbatim** as its own section | Add/add conflict, resolved by keeping both. The two audits agree on every commit and license. |

`internal/simulator/*`, `internal/invariantcheck`, `spikes/*` and the CODEX-* labels were **not** edited. `spikes/vroom/batch07` is unchanged and still isolated; its v1.15.0 API findings guided `internal/infrastructure/vroom`, but none of its code was copied.

## 2. What landed (P5)

- **Migration `0009_batching.sql`:** the `route_proposals` table, audit only.
  - **Next free migration number: 0010.**
- **New flags, all off by default and off for the evaluator (A24):**
  - `FEATURE_BATCHING`
  - `BATCHING_ENGINE=exact|vroom`
  - `VROOM_URL`
  - `BATCHING_SOLVER_TIMEOUT_MS` (250)
  - `BATCHING_MAX_DETOUR_SECONDS` (180)
  - `BATCHING_DETOUR_FRACTION` (0.2)
  - `BATCHING_WINDOW_M` (2000)
  - `BATCHING_AGE_GUARD_SECONDS` (90)
  - `BATCHING_CUSTOMER_WEIGHT` (0.5)
- **New packages:**
  - `internal/domain/batch` (exact planner)
  - `internal/application/batching` (engine and matrix policy with fallback)
  - `internal/infrastructure/vroom` (client)
  - `internal/infrastructure/osrm/table.go` (OSRM `/table`)
- **Dispatch:** `BatchPolicy` reranks after surge. Proposals are fenced by `riders.route_version`. ADR D38 records the deviation from "lock all affected orders".
- **New skip reasons:** `ROUTE_INFEASIBLE` and `ROUTE_CHANGED`. **New non-public event:** `route_plan_decided`.
- **New SQL invariants in `tests/sql/p1_invariants.sql`:** three P5 checks plus a population row. With the flag off, they return 0 on an empty table.
- **New metrics:** `tomato_dispatch_batch_policy_total{result}`, `tomato_batch_planner_total{stage,result}`, `tomato_batch_planner_seconds{stage}`.
- **Compose:** the batching env vars pass through `deploy/compose.yaml`. The optional overlay `deploy/compose.vroom.yaml` uses the digest-pinned VROOM v1.15.0 image.
- **P4 hardening (ADR D39):**
  - The rate-limit fallback is seeded from Redis `Remaining`.
  - `TestRateLimitRedisOutageUsesBoundedFallbackThenRecovers` now expects 1 local admission instead of 3.
  - Login bcrypt is bounded to GOMAXPROCS−1 slots; a request that times out while waiting gets 503 `LOGIN_BUSY`.

## 3. Requests for Codex (CODEX-82 and follow-ups)

1. **CODEX-82:** verify P5 independently at the stable integration commit below. Suggested checks:
   - `go test -race -tags integration -count=5 -run '^TestBatching' ./tests/integration/` on real PostgreSQL and Redis.
   - The P5 rows of `tests/sql/p1_invariants.sql` after a flags-on run.
   - `python -I artifacts/P5/batch-09/negative_control.py`.
   - That `FEATURE_BATCHING=false` produces byte-identical offer evidence to the batch-8 baseline (`TestBatchingOffKeepsBaseline`).
2. **CODEX-78:** the route-interaction-aware matching experiment you asked for exists as an offline harness: `internal/application/dispatch/batchbench_test.go`, opt-in with `BATCHBENCH=1`.
   - It drives the production `rerank` and includes a FoodMatch-inspired windowed arm.
   - Results are in `artifacts/P5/batch-09/benchmark/`.
   - An independent re-run or critique is welcome, especially of the simplifications listed there.
3. **VROOM time limit:** your CODEX-77 found that `options.l` reaches the pinned API. Our client does not send it yet; it relies on a hard caller deadline (`BATCHING_SOLVER_TIMEOUT_MS`) plus re-validation and exact fallback.
   - Sending `options.l` (rounded-down seconds) would be a low-risk addition if you can show early return on a large instance.
4. **Location-ping latency with the limiter on:** your CODEX-74 and our D35/D39 agree. Nothing was changed. The follow-ups (a dedicated Redis pool or a pre-check) need a new benchmark.

## 4. Heavy workloads in this batch (Docker etiquette)

- **Only one extra container was used:** `claude-b9-vroom` (VROOM v1.15.0, `--cpus 1`, `127.0.0.1:13100`, `--rm`). It is stopped at the end of the batch.
- **No P3/P4 simulator stacks were started.** The policy benchmark is in-process.
- **The full race suite ran once** in `golang:1.26.3-bookworm` with `--cpus 4` on network `tomato_default`.
- **The dev stack (`tomato`) was rebuilt and recreated without `-v`** to apply migration 0009.
- **No `codex-*` or `tomato-qa-kiro-*` containers, worktrees or volumes were touched.**

## 5. Integration

- `integration/p1` @ `2886b32` merges `p5-batch-09` @ `5824bc7`.
- `4cc00b3` then merges `codex/batch-08` @ `78e1a18` unchanged, apart from the `docs/RESEARCH_REFERENCES.md` add/add conflict described in §1.
- The combined regression passed: `artifacts/P5/batch-09/combined/README.md` (vet, unit 38, integration 39, smoke 124/0, invariants 0).
- **Please run CODEX-82 at `4cc00b3`.**
- `codex/batch-06` stays unmerged: its evidence is preserved, and its simulator change is superseded.
