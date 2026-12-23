# P3-03 / P3-04 scenario evidence

Every run used a fresh isolated compose project (`run_scenario.sh`) with a
controlled seed. Each run directory holds the simulator JSON (full
accounting and the failure breakdown), DB accounting SQL, the invariant
checker output, queue-depth and pg-activity samples, docker stats for every
container on the VM, app WARN/ERROR lines and postgres diagnostics.
`run-info.txt` records the backend SHA, image, flags and the other containers
that were running.

| Directory | Backend | Purpose |
|---|---|---|
| `official/{a,b,c}-run{1,2}` | 7cf92bb, image db183615609e | Official P3-03/P3-04 results, two seeds per scenario. `official/summary.json` aggregates them |
| `official/a-run1-lock-waits.md` | — | Investigation of A-run1's rider-row lock waits (statement identified as `lockRiderRow`; bounded contention) |
| `prelim/{a,b,c}` | 497374b + uncommitted simulator fixes, older image | First runs, kept for the stall investigation below |
| `a-repro-legacy-workload` | 497374b | Codex's documented Scenario A workload on the pre-fix simulator |
| `a-repro-short-delivery` | 497374b | The same seed with 1 s deliveries, isolating the cause |

## Scenario A: the "191 failures" investigation

- **Codex's original 191 failures** were transport-level (client side). They
  did not reproduce on any fresh isolated stack.
- **The documented workload on the pre-fix simulator**
  (`a-repro-legacy-workload`) gave 46 failures. All were `HTTP 409
  OFFER_EXPIRED` on accept, and 154/200 orders were delivered.
  - Cause: the simulator delivered synchronously. A rider was blocked for the
    whole 30 s delivery and accepted its next offer only after the offer's
    30 s expiry.
  - The backend was correct to reject those accepts (I07: no expired
    acceptance).
  - With 1 s deliveries (`a-repro-short-delivery`), 0 failures.
  - Fixed in the simulator (asynchronous deliveries, one decision per offer;
    negative-control mutations B7-M9 and B7-M10 detect a revert).
- **Classification:** simulator/workload defect. Not an application defect,
  not infrastructure.

## Prelim B/C stalls

`prelim/b` (227 failed operations: 113 `client_timeout`, 113 `client_canceled`,
1 `http_503`) and `prelim/c` (130) had about 10 s stalls, during which order
creates timed out.

- **Contention:** the stalls coincided with Codex's `codex-batch06*` stacks
  starting on the same 6-CPU Docker VM.
- **What changed afterwards:**
  - `run_scenario.sh` now records every container's CPU.
  - Client-abandoned requests are logged as 499, not as internal errors.
  - The simulator reports requests it cancels itself at shutdown separately.
  - The PostgreSQL pool default was raised from max(4, NumCPU) to 20.
- **Official reruns:** 0 failed operations in all six (see `official/`).
