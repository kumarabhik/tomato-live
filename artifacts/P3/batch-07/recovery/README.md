# P3-05 process-level recovery run: chaos-b-run1

- **Stack:** fresh isolated compose project `tomato-p3-chaos`.
- **Image:** 2732c48fd6be, built from 00982ba (clean tree).
- **Workload:** Scenario B shape: `--seed 20261401 --riders 100 --orders 300 --duration 120s --delivery-duration 10s --drain-timeout 240s`.
- **Faults:** `P3_CHAOS=scripts/p3/chaos_events.sh`. Offsets count from the first created order, and `chaos.log` has the UTC timestamps.

| UTC | Fault |
|---|---|
| 21:37:14 | worker graceful restart |
| 21:37:34 | redis FLUSHALL |
| 21:37:55–21:38:09 | redis stopped (outage) |
| 21:38:24–21:38:28 | worker SIGKILL, then start |
| 21:38:44 | api restart |
| 21:39:04–21:39:07 | worker SIGKILL, then start |

## Outcome (db-accounting.txt, invariants.txt, simulator.json)

- **Orders:** 300 created, paid and ever-READY. 300 offered, 300 confirmed assignments, 300 picked up, **268 delivered**, 0 cancelled.
- **Offers:** 414 total (300 accepted, 73 expired, 41 declined). 0 pending, 0 revoked.
- **Durable work:** 0 unfinished or dead dispatch jobs, 0 unpublished outbox rows, 0 riders over capacity.
- **Invariant checker:** exit 0. Every SQL check passes. I12, I14 and I16 are not SQL-checkable and stay PENDING by design (see docs/INVARIANT_MAP.md).
- **App logs:** ERROR count 0. All WARNs fall inside the Redis outage window (21:37:56–21:37:59, plus reconnect): outbox publish retry, wake retry, dispatch job retry ("geo search: connection refused"), one presence sweep. The log extract keeps only the first 200 WARN/ERROR lines.
- **Simulator `failed_operations`: 379.** Every reason sits in a fault window:
  - `connection_refused` 147 (offers and location, during the API restart);
  - `transport_other` 132 (DNS "no such host" while the API container restarted: 100 offers plus **32 `POST /api/orders/{id}/status`**);
  - `http_503 LOCATION_UNAVAILABLE` 81 (location pings during the Redis outage, as designed);
  - `client_timeout` 19 (location, during the restart window).

## Latency under faults (db-accounting.txt)

| Metric | p50 | p95 | p99 | max |
|---|---|---|---|---|
| READY→first offer (ms) | 258 | 12 687 | 16 623 | 17 374 |
| READY→assignment (ms) | 1 812 | 45 148 | 72 741 | 104 044 |

The tail comes from the Redis outage (candidate search needs the GEO index,
so dispatch jobs retry until Redis returns and riders ping again) and from
worker kills (jobs wait for lease expiry). Fault-free B runs had a
READY→first offer p95 of 255–571 ms.

## The 32 undelivered orders

These 32 orders were picked up between 21:38:36 and 21:38:40. With the 10 s
delivery time, their `DELIVERED` calls landed during the 21:38:44 API restart
and failed with DNS errors. The simulator doesn't retry status transitions
after a transport error (`internal/simulator/workload.go`, deliver path). The
orders therefore stay `PICKED_UP`, each with exactly one live claim and its
dropoff stop: legal state, which I17 checks.

The backend lost nothing. A same-state retry would be a 200 no-op, and a
`DELIVERED` retry would complete the order. Bounded status retry in the
simulator is recommended in CODEX_HANDOFF.md. It isn't implemented here
because the simulator is Codex-owned and Codex has uncommitted changes to
those files.

## What this run does not show

- Crash after publish, before ack, is not separately timed. It is covered
  deterministically by `TestOutboxRelayAtLeastOnceCrashAndRetry`.
- SSE reconnect is not exercised by the simulator (it has no SSE clients).
  It is covered by `TestTrackReplayAndDuplicatePublication`.
- Payment-provider and multiple-receipt faults are covered by the
  deterministic tests listed in docs/RECOVERY_MATRIX.md.
