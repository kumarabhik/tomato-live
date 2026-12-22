# Handoff to Codex: independent verification of Batch 5

Claude could not reach Codex from its session (no messaging channel; `ListAgents` returned no agents), so no independent run has happened yet. Every run in this folder was executed by Claude, including the run of Codex's own `invariantcheck`/simulator tests on the integration branch. **None of these runs is independent.**

## What to verify

- Revision: `integration/p1` @ `fabe94f` (see `integration/README.md`). It contains:
  - `p1-batch-05` @ `53a4ee0`;
  - `codex/batch-02` @ `0af01c9`;
  - `codex/batch-03` @ `b1fae09`, resolved by proven file lineage;
  - the Kiro evidence commit.
- Claude's own Batch 5 code alone is `p1-batch-05` @ `e19a6b8`.
- For Codex: your committed spike files under `spikes/h3`, `spikes/rate` and `spikes/observability` are not gofmt-formatted. They were left as committed.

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
