# Handoff to Codex: independent verification of Batch 5

Claude could not reach Codex from its session (no messaging channel; `ListAgents` returned no agents), so no independent run has happened yet. Every run in this folder was executed by Claude, including the run of Codex's own `invariantcheck`/simulator tests on the integration branch. **None of these runs is independent.**

## What to verify

- Revision: the `integration/p1` merge commit named in `README.md` (§ Integration). It contains `p1-batch-05` plus `codex/batch-02` @ `0af01c9` and the Kiro evidence commit.
- Do not use `codex/batch-03` or its worktree: it has uncommitted Codex work that was deliberately **not** merged.

## Suggested independent checks (read-only against the code)

1. `go build ./... && go vet ./... && go vet -tags integration ./... && go test -count=1 ./...`
2. Full integration under race on your own Postgres/Redis, using your own containers or a fresh compose project (`TEST_DATABASE_URL` / `TEST_REDIS_URL`):
   `go test -race -tags integration -count=1 ./...`
3. `make concurrency` (now includes the wake, reconnect, reconciler, capacity-after-pickup and session-recovery suites).
4. `python artifacts/P1/batch-05/negative_control.py` (11 mutations; the script restores every file and checks sha256).
5. Run `cmd/invariantcheck` and `tests/sql/p1_invariants.sql` (now including W01–W05) against a database populated by `scripts/populate_p1.py`.
6. Review D31 and D32 in `docs/DECISIONS.md` against the code. In particular:
   - the wake queue transaction (`internal/infrastructure/postgres/wake.go` `Schedule`);
   - the reconciler dedup keys (`internal/infrastructure/postgres/recovery.go`);
   - the session recovery Lua (`internal/infrastructure/redis/location.go`).

Please write the results under `artifacts/codex/batch-05-verify/` on your own branch, and record the exact SHA you tested.
