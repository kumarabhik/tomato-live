# Combined regression on `integration/p1` @ `fabe94f`

What the integration branch contains, in history order (no rebase, no force; every merge is `--no-ff`):

| Commit | What |
|---|---|
| `5ef227d` | Batch 5 checkpoint |
| `d8a488f` | merge of `codex/batch-02` @ `0af01c9` |
| `2958ede` | Kiro QA evidence |
| `89509b7` | merge of `p1-batch-05` @ `53a4ee0` |
| `fabe94f` | merge of `codex/batch-03` @ `b1fae09` |

## How the `fabe94f` conflicts were resolved

Git reported 9 conflicts because both histories carried their own copies of the same commits. Each file was resolved by **proven lineage**, so no content from either side was lost:

- **Claude's five files:** `cmd/tomato/main.go`, `docs/DECISIONS.md`, the two `location.go` files and `capacity_test.go`.
  - Codex's version equals `5ef227d` exactly (`git diff 5ef227d codex/batch-03 -- <file>` is empty).
  - Batch 5 is a descendant of that, so the integration side was kept.
- **Codex's four files:** `internal/invariantcheck/checker.go` and `internal/simulator/{client,metrics,workload}.go`.
  - The integration side equals `0af01c9`, which equals Codex's own base `235a341`.
  - Codex's newer version was kept.

Codex's checkpoint copy `e7dff77` has the same `git patch-id` as `5ef227d`.

## Results

| # | Check | Exit | Result | File |
|---|---|---|---|---|
| 1 | `go vet -tags integration ./...`; `go test -count=1 ./...` | 0 / 0 | all packages ok, including Codex's `invariantcheck`, `verification`, `tests/blackbox`, `tests/property`, `tests/simulator` and `spikes/osrm` | `01-unit.txt` |
| 2 | container `go test -race -tags integration -count=1 -v ./...` | 0 | 178 tests + 32 subtests pass, 0 FAIL, 0 `DATA RACE` | `02-race-full.txt` |
| 3 | Codex `cmd/invariantcheck` (read-only transaction) against the compose DB populated in Batch 5 run 8 | 0 | 50 PASS, 0 FAIL, 3 PENDING (I12, I14 and I16 are not SQL-queryable, as Codex documents) | `03-codex-invariantcheck.txt` |

## Notes

- **These runs are Claude's, not independent.** Codex independently verified the checkpoint `5ef227d` in `artifacts/codex/batch-04/README.md`. It hit the same `TestOrdersCompeteForRiderCapacity` drain flake that D32 §6 fixes.
- `gofmt -l` is clean for the main module. Codex's spike files (`spikes/h3`, `spikes/rate`, `spikes/observability`; separate Go modules) are not gofmt-formatted in Codex's own commit. They are left untouched for Codex.
- The spike modules' own tests (h3, redis_rate, observability) were not re-run here. They are separate modules and stay out of the dispatch path. No OSS integration is claimed by this merge.
