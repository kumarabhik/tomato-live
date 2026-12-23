# Combined regression on `integration/p1` @ `063b3df`

`063b3df` = `45c738b` (p3-local-baseline) + `d475c9a` (merge of `p4-batch-08` @ `a9d5328`) + `063b3df` (merge of `codex/batch-07` @ `c801621`). The Codex merge shares no files with batch 8.

| File | Result |
|---|---|
| `01-gofmt-vet.txt` | gofmt clean; vet ok with and without the integration tag |
| `02-unit.txt` | 35 packages ok, exit 0 |
| `03-integration-host.txt` | 36 packages ok, exit 0 (real PostgreSQL/Redis; includes Codex `tests/simulator/recovery_test.go`) |
| `04-race-integration.txt` | 36 packages ok, **0 data races**, exit 0 |
| `05-*` | image rebuilt from this tree; dev stack recreated (volumes preserved) |
| `06-smoke-local.txt` | M1–M7 smoke, flags off: 122/122 |
| `07-invariants.txt` | P0/P1 invariant SQL: all 0 |

`codex/batch-06` @ `c4b8e6c` is still not merged: its simulator conflicts are superseded by Codex's own reconciliation in batch 07 (CODEX-63).
