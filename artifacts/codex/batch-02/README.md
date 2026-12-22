# Codex batch 02 independent verification evidence

Branch: `codex/batch-02`  
Backend revision inspected: `51fec26` (`P0 batch 2`; latest committed Claude
revision at audit time)  
Simulator reused: prior Codex commit `e23e625`, cherry-picked as `ac34cfe`

## Ownership audit

- Claude's active worktree is `p1-batch-03` and contains uncommitted P1
  dispatch/location/migration/API work. It was not modified.
- Kiro's worktree remains at `9e6b851` with one uncommitted
  `artifacts/kiro/run-01/03-unit.txt`; no unique source implementation was found.
  It is preserved and was not deleted.
- Codex work is isolated to this worktree and the permitted independent tooling
  paths.
- The original challenge brief is absent from the repository; compatibility
  documents explicitly record this blocker.

## Implemented in this batch

- CODEX-11: repository/ownership audit.
- CODEX-12: read-only PostgreSQL checker for applicable P0 invariants, with
  supported checks and explicit PENDING I03/I05/I06/I07/I08/I12/I14/I15/I16/I17
  because offers/claims/routes/location/SSE/support tables are absent at
  `51fec26`.
- CODEX-13: checker reports population counts and never treats pending or an
  empty population as proof. Existing planted-violation evidence remains in
  `artifacts/P0/batch-02/invariants-negative-control.txt`.
- CODEX-14: seeded 2,000-sequence reference-model property test with failing
  seed preservation.
- CODEX-15: isolated, environment-gated black-box race entry points for eight
  dispatch race classes.
- CODEX-16: reviewed and reused simulator `e23e625`; no demonstrated simulator
  defect was found in focused tests.
- CODEX-17: k6 target profiles for GPS, burst order traffic and SSE; targets are
  clearly separate from achieved measurements.
- CODEX-18: bounded SSE parser fixture preserving IDs, ordering and multiline
  data; live backend SSE verification is pending.
- CODEX-19: fault-injection/recovery work remains pending until an explicitly
  disposable worker/Redis/PostgreSQL deployment is available.
- CODEX-20: existing P0 auth/payment/body-limit tests were reviewed; P1/SSE/
  session/support security cases remain pending with the corresponding routes.
- CODEX-21: simulator metrics plus checker output and k6 measurement guidance.
- CODEX-22: independent verification report and prioritized defects below.

## Actual commands and results

All commands below completed with exit code 0 in this worktree:

```text
gofmt -w cmd/invariantcheck internal/invariantcheck internal/verification tests/property tests/blackbox
go test ./...
go test -race ./tests/property ./internal/invariantcheck ./internal/verification ./tests/blackbox ./tests/simulator
go vet ./...
git diff --check
```

The race run covers independent Codex packages and simulator tests. No real
PostgreSQL/Redis integration or k6 load run was performed in this batch.

## Verification status

| Area | Result |
|---|---|
| P0 regression on committed `51fec26` | Go unit suite passes; existing P0 batch-02 integration evidence reports 91/91 and 38 SQL checks, but was not rerun here |
| Independent checker | Built/tested; live DB execution PENDING |
| Property model | 2,000 seeded randomized sequences pass; reference model only, not backend proof |
| Dispatch races | Harness prepared; PENDING isolated P1 deployment |
| SSE | Controlled parser fixture passes; live SSE PENDING |
| Fault recovery | PENDING disposable failure-injection environment |
| Security | P0 committed tests/evidence reviewed; new P1/P2 cases PENDING |
| Performance | No achieved load claimed; k6 targets prepared |

## Prioritized defects / attention for Claude

P0: none found in the committed P0 evidence reviewed.  
P1: before merging P1, run the independent SQL checker against the actual
dispatch schema and execute all eight race classes with real PostgreSQL/Redis;
verify expired acceptance, terminal claim release, physical-slot uniqueness,
and Redis-UNKNOWN handling.  
P1: commit Claude's P1 work before any Codex integration verification so the
tested backend SHA is unambiguous.  
P2: add live SSE replay/privacy/slow-subscriber tests and record bounded memory
and event-latency measurements.  
P3: run k6 only against a disposable stack and publish achieved throughput,
status failures, resources and full denominators.

## Not claimed

No public deployment, 50,000-order capacity, P1/P2 completion, invariant-zero
claim for a live database, fault recovery success, or evaluator scenario pass is
claimed by this artifact.
