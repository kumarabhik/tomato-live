# CODEX-86/88/89/94 verification command record

All commands below ran in the isolated `codex/batch-09` worktree. The Compose
stack used PostgreSQL and Redis on ports 55491 and 56391. A pinned VROOM 1.15.0
container was exposed on port 13109. No credentials are recorded here.

```text
go test -race -tags integration -count=5 ./tests/integration -run '^TestBatching'
ok tomatolive/tests/integration 241.349s

go test -race -count=5 ./internal/infrastructure/vroom ./internal/application/batching
ok tomatolive/internal/infrastructure/vroom 69.456s
ok tomatolive/internal/application/batching 2.002s

python -I artifacts/P5/batch-09/negative_control.py
negative control: 11/11 mutations detected

BATCHBENCH=1 go test -run '^TestBatchingPolicyBenchmark$' -v ./internal/application/dispatch
PASS; 16.436s
```

`tests/sql/p1_invariants.sql` was piped to the isolated PostgreSQL container;
all violation columns were 0. The individual test output and seeded benchmark
tables are preserved in `artifacts/P5/batch-09/`.

