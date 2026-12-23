# A-run1: slow statement, `riders` row-lock waits and two lock timeouts

## What the evidence shows (a-run1/pg-diagnostics.log)

- One prepared statement (`stmtcache_60627c8c…`) logged 17 times at 0.5–1.8 s
  between 21:04:46 and 21:06:14 UTC.
- At 21:05:31, backend 585 waited more than 1 s for a ShareLock on a
  transaction held by backend 571, `while locking tuple (0,117) in relation "riders"`.
- Two statements were cancelled by the 5 s pool default `lock_timeout`
  (21:05:31 and 21:05:47), both while locking a `riders` tuple.
- pg-activity.csv shows `Lock/tuple` and `Lock/transactionid` waits and up to
  7 sessions `idle in transaction` at 21:05:33–21:05:49.

## What could not be determined

The statement text is missing. The `run_scenario.sh` filter kept only lines
that matched a keyword, so it dropped the continuation lines that carry
multi-line SQL text. The ephemeral stack was torn down, so the text can't be
recovered. We are not guessing which statement it was. The only rider-row lock
in the codebase is `lockRiderRow` (`internal/infrastructure/postgres/locks.go`,
lock level 2, `SELECT … FROM riders … FOR UPDATE OF r`). The two cancelled
statements were therefore rider-row locks inside a business transaction:
accept, decline, pickup, deliver, revoke or dispatch reservation.

## Impact

- Simulator: failed_operations 0. 200/200 delivered.
- Invariant checker: 0 violations. App log ERROR count: 0.
- No client-visible failure was counted. In dispatch reservation, a lock
  timeout is classified as `contended` and dispatch moves to the next
  candidate (`internal/infrastructure/postgres/dispatch.go:198`). In worker
  jobs, it becomes a job retry. Because the statement text is missing, we
  can't tell which path these two were on.
- Latency: A-run1 READY→first offer p95/p99 were 2990/4074 ms, against
  257/321 ms in A-run2 with the same workload shape and image.

## Reproducibility

| Run | Slow statements | Lock timeouts | Lock waits >1 s |
|---|---|---|---|
| a-run1 | 17 | 2 | 1 |
| a-run2 | 2 | 0 | 0 |
| b-run1 | 1 | 0 | 0 |
| b-run2 | 0 | 0 | 0 |
| c-run1 | 1 | 0 | 0 |
| c-run2 | 3 | 0 | 0 |

Every official run shared the 6-CPU Docker VM with the same 16 long-running
containers (Codex `codex-batch0*` stacks and the shared `tomato-*` dev stack);
`run-info.txt` lists them. During the A-run1 lock-wait window
(21:05:24–21:05:42), those containers used 138–226% CPU, out of 600%. This
scenario's postgres used 56–77%. A-run2 saw similar background load (up to
245%) without the waits. Background load is real but doesn't explain the
difference on its own, so the cause is **undetermined**.

## Follow-up taken

`run_scenario.sh` (commit 00982ba) now keeps continuation lines plus
DETAIL/CONTEXT/STATEMENT records, so later runs identify slow and
lock-timed-out statements.

## Classification

Open performance observation, not a correctness failure. It is not
reproduced in 5 of 6 official runs.

## Update: statement identified (recovery/chaos-b-run1, image 2732c48fd6be @ 00982ba)

With the fixed log capture, the chaos run logged the same prepared statement
(`stmtcache_60627c8c…`) with its text. pgx names cached statements by a hash
of their SQL, so this is the A-run1 statement:

```sql
SELECT a.enabled AND r.service_enabled AND (c.id IS NULL OR c.status = 'READY'), a.cohort_id
FROM riders r JOIN actors a ON a.id = r.actor_id LEFT JOIN eval_cohorts c ON c.id = a.cohort_id
WHERE r.actor_id = $1 FOR UPDATE OF r
```

This is `lockRiderRow`, lock level 2. Its logged "duration" is mostly time
spent waiting for the rider row lock. It is not a slow plan.

- The chaos run logged one lock-timeout cancellation on this statement
  (21:36:46, 2 s into traffic, during the initial burst). It left no app
  WARN/ERROR, no job retry and no client failure.
- That fits the reservation path. It bounds lock waits to 500 ms
  (`DispatchStore.ReserveLockWait`), reports a timeout as `contended` and
  tries the next candidate (`TestReservationLockWaitFallsThroughToNextRider`).
- PostgreSQL doesn't log which timeout value fired, so this attribution is an
  inference from the absence of any other effect.

**Revised classification:** expected, bounded rider-row contention under
burst dispatch. It is not a correctness issue and needs no tuning change in
this batch. A-run1's 1.8 s wait (no cancellation) most likely came from a path using the
5 s default (accept or status) and was absorbed. A-run1's higher
READY→first-offer tail is consistent with more such contention in that run.
