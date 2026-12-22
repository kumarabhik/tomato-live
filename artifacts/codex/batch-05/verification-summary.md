# Executed verification summary

Target SHA: `3dfc67252dd2995e47ec4182f4afb485345573ab`

| Command/scenario | Observed result |
|---|---|
| `go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go vet -tags integration ./...` | exit 0 |
| `go test -count=1 ./...` | exit 0 |
| `go test -race -tags integration -count=1 ./...` | exit 0, 344.914s |
| wake/reconnect/reconciler race subset | exit 0, 58.429s |
| drain-arrival + capacity test | exit 0, 86.359s |
| Batch 5 negative control | 11/11 detected, hashes restored |
| invariant checker after API population | 0 supported violations; I12/I14/I16 pending |
| `tests/sql/p1_invariants.sql` | P1 and W01-W05 all zero |

Scenario metrics are in `artifacts/codex/batch-05-verify/`. The fresh Scenario
C run's metrics output path was mistyped; its database counts are recorded in
`docs/CODEX_STATUS.md` and were queried directly from the fresh disposable
PostgreSQL database.
