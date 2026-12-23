# Codex Batch 9 independent verification (CODEX-85 through CODEX-97)

Date: 2026-12-23 (Asia/Calcutta)

## Scope and immutable baseline

- Verification worktree: `codex/batch-09`, based on `integration/p1 @ 4cc00b3`.
- Previous independent contribution: `codex/batch-08 @ 78e1a18`.
- Batch 9 implementation evidence reviewed: `e84ec41` / `artifacts/P5/batch-09/`.
- Claude's active worktree was not modified. The disposable verification stack used
  Compose project `codex86-p5` and ports 18091, 55491, 56391; VROOM was exposed
  separately as `codex86-vroom` on 13109.

## Ticket results

### CODEX-85 — checkpoint and merge verification

VERIFIED. The Batch 8 contribution is an ancestor of `4cc00b3`; the Batch 6
evidence is present under `artifacts/codex/batch-06/`, and the imported P4/P5
documentation and evidence are present under `artifacts/P5/batch-09/`.
The Batch 6 simulator implementation was superseded by later simulator changes;
its evidence and reusable research remain preserved.

### CODEX-86 — independent P5 verification

VERIFIED on real PostgreSQL, Redis and VROOM:

```text
go test -race -tags integration -count=1 ./tests/integration -run '^TestBatching'
PASS; 13 batching tests; 52.838s

go test -race -tags integration -count=5 ./tests/integration -run '^TestBatching'
ok tomatolive/tests/integration 241.349s
```

The five-count run covers capacity, detour and promise bounds, age guard,
stale-at-reserve and stale-at-accept fences, malformed proposals, duplicate
dispatch jobs, solver fallback, SSE route changes, and real VROOM.

The live `tests/sql/p1_invariants.sql` query returned zero violations for every
reported check, including all P5 route-proposal and assignment checks.

The negative control detected all 11 deliberate mutations (`11/11`).

The flags-off byte-identity regression `TestBatchingOffKeepsBaseline` passed in
the real integration stack. Focused P5 unit packages also passed before the
integration run. VROOM and batching package race tests passed at count 5:

```text
go test -race -count=5 ./internal/infrastructure/vroom ./internal/application/batching
ok tomatolive/internal/infrastructure/vroom 69.456s
ok tomatolive/internal/application/batching 2.002s
```

### CODEX-87 — stale proposal and fallback audit

VERIFIED by source audit and the passing integration tests. The implementation:

- fences reservation with `riders.route_version` under the rider lock;
- records the proposal only after the reservation has succeeded;
- applies a proposal at accept only when the route version still matches;
- falls back to FIFO for stale or malformed proposals and records
  `STALE_FIFO`/`INVALID_FIFO`;
- validates the exact active stop set, new pickup/dropoff pair, uniqueness,
  and pickup-before-dropoff precedence before rewriting stops;
- keeps network planning outside business locks.

This is the documented D38 deviation: affected order rows are not all locked at
accept; the rider route-version fence and exact active-stop validation protect
the authoritative route plan while preserving the universal lock order.

### CODEX-88 — VROOM/OSRM failure verification

VERIFIED. VROOM failure, timeout, invalid-sequence, infeasible and OSRM matrix
failure paths fall back to the deterministic exact/heuristic planner. The real
VROOM agreement test reported 200 seeded problems with zero feasibility
disagreements. In the independent race run, the real VROOM test passed and the
solver-unavailable integration case passed.

### CODEX-89 — route benchmark

VERIFIED as an offline benchmark, not production evidence. The opt-in production
policy harness passed:

```text
BATCHBENCH=1 go test -run '^TestBatchingPolicyBenchmark$' -v ./internal/application/dispatch
PASS; 16.436s
```

The run delivered 360/360 dense orders and 180/180 sparse orders in each arm.
The saturated synthetic scenario remained capacity-limited, with unfinished
orders in every arm. Exact batching improved the dense and sparse outcomes but
was neutral/slightly worse in the saturated case. The FoodMatch-like 30-second
window arm had substantially larger ready-to-assigned waits and remains
benchmark-only. See `artifacts/P5/batch-09/benchmark/` for the full seeded
results and caveats about fixed travel and instant acceptance.

### CODEX-90 — FoodMatch audit

VERIFIED as research disposition. FoodMatch has no license grant in the reviewed
checkout, so no source was reused. The benchmark-only windowed experiment was
written independently and is not integrated because its fixed accumulation delay
conflicts with the evaluator contract and durable per-order dispatch model.

### CODEX-91 — ML/LaDe audit

VERIFIED as research-only. The LaDe parcel dataset experiment uses only
prediction-time features and aggregate committed metrics; no LaDe code or data
is shipped. Residual models improved MAE/median error but worsened tail error and
showed domain mismatch with food delivery. No ML model was integrated.

### CODEX-92 — P4 hardening

VERIFIED by reviewing the Batch 9 hardening evidence and running the current
batching/rate-limit path checks. The Redis-seeded fallback and bounded bcrypt
slot behavior remain covered by the imported P4 tests/evidence; no weakening of
auth, rate limits, or evaluator flags was made.

### CODEX-93 — regression

VERIFIED for the independent focused scope: P5 integration race x5, VROOM and
batching race x5, SQL invariants, negative control, frontend unit tests, and
health/docs/OpenAPI smoke all passed. Historical full-suite evidence remains in
`artifacts/P5/batch-09/gate/`; it was not redundantly rerun.

### CODEX-94 — capacity

VERIFIED. Capacity is represented by explicit rider slots and is checked in the
planner and reservation transaction. The third-order-over-capacity integration
test passed, the negative control detected removal of capacity checks, and the
live SQL invariant `I04 riders with more live claims than capacity` returned 0.

### CODEX-95 — deployment readiness

BLOCKED externally, READY locally. The isolated Compose stack built and became
healthy, migrations completed, and `/health/live`, `/docs`, and `/openapi.json`
returned HTTP 200. No public target, DNS, TLS endpoint, repository publication,
or deployment credentials were available; therefore no public-smoke claim is
made. The evaluator profile remains flags-off by default and batching is a
separate optional deployment feature.

### CODEX-96 — frontend verification checklist

VERIFIED for the shipped optional tracker page's local modules:

```text
node --test tests/web/tracker.test.mjs
10 tests passed, 0 failed, 337.224ms
```

The tests cover chunk-independent SSE parsing, monotone public versions,
stale-ETA clearing, assignment fencing, terminal reconnect behavior, bounded
logging, and progress/age presentation. The page is plain same-origin HTML/CSS/
ES modules, uses the real API/SSE stream, and labels its coordinate view as
schematic per the existing README. Browser E2E and public TLS verification are
deployment-blocked, not claimed.

### CODEX-97 — final report

The independent P5 verification is complete for local evidence. No production
code was changed in this batch. Public deployment, public smoke, CI execution,
and the final release tag remain owner-authorized follow-up actions.

## Known gaps and disclosures

- P5 gains are synthetic/offline and must not be presented as live evaluator
  performance.
- Saturated benchmark demand exceeds fleet capacity; its unfinished denominator
  is reported rather than hidden.
- OSRM production map data and a live support-model key are not provisioned.
- The original challenge brief remains the authoritative external contract and
  must be checked before public submission.

