# Codex Batch 7 evidence

Verification target: `45c738b` (`integration/p1`, `p3-local-baseline`).

The work was performed in isolated branch `codex/batch-07`; Claude's active P4
worktree and shared `ROADMAP.md` were not modified.

Key evidence:

- `chaos-retry/`: real disposable PostgreSQL/Redis process-fault run and
  authoritative accounting/invariant/metrics output.
- `targeted-race.txt`: targeted P3 integration race verification.
- `unit-regression.txt`, `negative-p3.txt`, `negative-p2.txt`: build/test and
  mutation evidence.
- `vroom-output.json`: official VROOM Docker proof-of-concept output.
- `../P3/batch-07/perf/run1-summary.md`: existing achieved 250-stream/k6
  performance evidence reused without claiming a new heavy benchmark.
