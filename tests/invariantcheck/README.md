# Independent invariant checker tests

The checker is intentionally read-only and schema-aware. Against the committed
P0 backend (`51fec26`) it evaluates applicable identity, slot, order, payment,
outbox, version and durable-job checks, while reporting dispatch/location/route/
SSE/support invariants as `PENDING` because their tables do not yet exist.

Run against an explicitly disposable database:

```text
go run ./cmd/invariantcheck --database-url "$DATABASE_URL" --json
```

Exit codes: `0` means no supported violations, `3` means one or more supported
violations, and `1` means the database could not be checked. Pending checks do
not become passes. The command sets a PostgreSQL read-only transaction and never
executes DDL/DML.

The existing `tests/sql/p0_invariants.sql` and its recorded negative control in
`artifacts/P0/batch-02/invariants-negative-control.txt` are the current planted-
violation evidence. No new corruption is planted by this command.
