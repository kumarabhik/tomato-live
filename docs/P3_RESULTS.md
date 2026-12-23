# P3 results (Batch 7, local)

These numbers were measured on one Windows 11 workstation (16 logical CPUs).
The stack ran on Docker Desktop with a 6-CPU / ~9.7 GiB Linux VM, shared with
other agents' stacks. Compose limits were API 2 CPU / 512 MiB and worker
1 CPU / 256 MiB; PostgreSQL 17.2 and Redis 7.4.2 were unlimited.

Read every number as "achieved here, at this rate, on this machine". None is
a capacity claim for a production deployment. No 50k orders/day claim is
made: nothing here measured a sustained day-scale workload.

Evidence: `artifacts/P3/batch-07/` (see its README.md).

## Simulator scenarios (P3-01, P3-03, P3-04)

The simulator is Codex's `internal/simulator` / `cmd/simulator`, extended in
this batch with:

- classified failure reasons and endpoint templates;
- asynchronous deliveries and one decision per offer, with a real decline;
- pooled transport and a drain timeout;
- separate reporting of requests it cancels itself at shutdown.

Riders move, and ping every 5 s. Default rates: accept 0.75, decline 0.10,
ignore (offer left to expire) 0.10, offline 0.05; capacity 2.

Every run used a fresh isolated stack at image db183615609e (7cf92bb, clean
tree) with a fixed seed. Flags are in `official/summary.json`.

- **A:** 100 riders, 200 orders over 120 s, 30 s deliveries.
- **B:** 100 riders, 300 orders over 120 s, 10 s deliveries.
- **C:** 100 riders (capacity 2 = 200 slots), 300 orders, no deliveries,
  every offer accepted.

| Run | Delivered / created | Queued at end | Live claims / capacity | Over capacity | Offers expired / declined | Failed ops | Cancelled at shutdown | Invariant violations | App ERROR | READY→first offer p50/p95/p99 (ms) | READY→assignment p50/p95 (ms) | Max CPU % API / PG / worker | Max due jobs / oldest (s) |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| a-run1 | 200 / 200 | 0 | 0 / 200 | 0 | 40 / 23 | 0 | 0 | 0 | 0 | 248 / 2990 / 4074 | 1491 / 34764 | 49 / 96 / 28 | 15 / 2 |
| a-run2 | 200 / 200 | 0 | 0 / 200 | 0 | 33 / 19 | 0 | 0 | 0 | 0 | 138 / 257 / 321 | 762 / 31156 | 54 / 41 / 17 | 2 / 0 |
| b-run1 | 300 / 300 | 0 | 0 / 200 | 0 | 59 / 44 | 0 | 99 | 0 | 0 | 204 / 571 / 772 | 1083 / 31873 | 63 / 96 / 20 | 4 / 0 |
| b-run2 | 300 / 300 | 0 | 0 / 200 | 0 | 43 / 34 | 0 | 0 | 0 | 0 | 138 / 255 / 289 | 770 / 31006 | 53 / 93 / 21 | 4 / 0 |
| c-run1 | 0 / 300 | 102 | 198 / 200 | 0 | 0 / 0 | 0 | 0 | 0 | 0 | 149 / 250 / 7640 | 691 / 1233 | 44 / 83 / 90 | 64 / 4 |
| c-run2 | 0 / 300 | 100 | 200 / 200 | 0 | 0 / 0 | 0 | 0 | 0 | 0 | 147 / 391 / 3679 | 740 / 1482 | 50 / 91 / 88 | 58 / 1 |

Every run paid, made READY and offered every created order. Every order was
assigned except C's waiting backlog (shown as "queued at end").

How to read the table:

- **CPU:** container percentages are of one CPU (API limit = 200%).
- **READY→assignment p95 (~31–35 s):** driven by the workload. 10% of offers
  are ignored and expire after 30 s, and 10% are declined. Either way the
  order is offered again.
- **b-run1's 99 "cancelled at shutdown":** offer polls the simulator itself
  cancelled after the last delivery. They are not failed operations.
- **c-run1 (198/200 live claims):** one rider went offline under the 5%
  offline rate before its two slots filled.
- **C's backlog** waited as expected. Over-capacity was 0 throughout, so 100
  capacity-2 riders never held more than 200 live claims.
- **A-run1's higher READY→first offer tail:** bounded rider-row lock
  contention. Analysis: `artifacts/P3/batch-07/scenarios/official/a-run1-lock-waits.md`.
- **The original Scenario A "191 failures"** were transport-level and did not
  reproduce on fresh stacks. The documented workload on the pre-fix
  simulator reproduced 46 `409 OFFER_EXPIRED` accepts. That was a simulator
  defect (a rider blocked by a synchronous delivery accepted only after
  expiry), and the backend was right to reject them. Details:
  `artifacts/P3/batch-07/scenarios/README.md`.

## Invariant checking (P3-02)

`docs/INVARIANT_MAP.md` maps I01–I18 to:

- the P0/P1 invariant SQL;
- Codex's read-only checker (`cmd/invariantcheck`);
- the behavioural tests.

I12 (location/SSE visibility), I14 (support grounding) and I16 (session
epochs) are not relational. They are covered by integration tests and
reported PENDING by the SQL checker; they are never counted as passed.

The checker ran after every scenario and after the chaos run: 0 violations.

## Recovery (P3-05)

See `docs/RECOVERY_MATRIX.md` (deterministic test for each failure mode) and
`artifacts/P3/batch-07/recovery/README.md`.

One B-shaped run took a worker graceful restart, two worker SIGKILLs, a
Redis FLUSHALL, a 14 s Redis outage and an API restart. Results:

- every SQL invariant passed;
- 300/300 orders were assigned and picked up, and 268 delivered;
- no job was left dead or unfinished, no outbox row unpublished, and no
  rider revoked.

The 32 undelivered orders are legal `PICKED_UP` orders. Their `DELIVERED`
calls fell inside the API restart, and the simulator does not retry status
transitions.

Two defects were found and fixed in this batch:

- **Graceful worker shutdown** cancelled in-flight jobs instead of draining
  them (00982ba).
- **OSRM** returned invented routes (even 0 s) for coordinates outside the
  loaded extract (aae8bf0).

## Performance (P3-06)

**Run 1** (`artifacts/P3/batch-07/perf/run1/`):

- **Stack:** fresh isolated project `tomato-p3-perf2`, image 0a825fd1dae9
  (code identical to aae8bf0).
- **Load:** k6 0.55.0, open-loop constant arrival rate, 60 s per step. It
  ran in-network as a container on the same VM, with the default seed of
  10 restaurants, 200 customers and 1000 riders (capacity 2).
- **Latency:** per operation, k6 `op_latency_ms`. Orders = create + signed
  webhook; gps = one location ping; offers = one poll; track_snapshot =
  `GET /api/orders/{id}`; support = `POST /api/support/ask` (deterministic
  mode, 5 grounded tool calls per answer).
- **Monitoring:** host and VM health logged every ~10 s
  (`run1-host-monitor.csv`). The Docker engine answered throughout. Minimum
  host free memory was 2.7 GB and maximum VM memory 5.0 GB.

| Phase | Target rate (/s) | Achieved (iterations / 60 s) | Dropped | Failed checks | p50 ms | p95 ms | p99 ms | max ms | Max CPU % API / PG / worker / Redis |
|---|---|---|---|---|---|---|---|---|---|
| orders | 10 | 600 (10.0/s) | 0 | 0 | 26 | 66 | 103 | 248 | 65 / 55 / 52 / 10 |
| orders | 25 | 1500 (25.0/s) | 0 | 0 | 28 | 161 | 319 | 723 | 42 / 66 / 42 / 4 |
| gps | 100 | 6000 (100.0/s) | 0 | 0 | 3 | 12 | 26 | 96 | 64 / 58 / 50 / 10 |
| gps | 250 | 14998 (250.0/s) | 0 | 0 | 5 | 134 | 377 | 1447 | 59 / 46 / 51 / 14 |
| offers | 100 | 6001 (100.0/s) | 0 | 0 | 3 | 17 | 43 | 122 | 76 / 53 / 56 / 14 |
| offers | 250 | 15000 (250.0/s) | 0 | 0 | 4 | 81 | 239 | 1305 | 61 / 54 / 48 / 13 |
| offers | 500 | 30000 (500.0/s) | 0 | 0 | 10 | 441 | 856 | 2507 | 78 / 70 / 50 / 15 |
| track_snapshot | 100 | 6001 (100.0/s) | 0 | 0 | 4 | 23 | 61 | 171 | 44 / 55 / 53 / 5 |
| support | 5 | 301 (5.0/s) | 0 | 0 | 12 | 39 | 87 | 107 | 29 / 46 / 54 / 5 |
| support | 10 | 601 (10.0/s) | 0 | 0 | 12 | 35 | 65 | 96 | 33 / 53 / 61 / 3 |

All ten steps hit their target rate, with 0 dropped iterations and 0 failed
checks. Server side, from the final metrics scrape (`metrics-final.prom`):

- 0 non-2xx responses on load routes;
- 26 498 GPS ingestions, all `good`;
- 2 270 orders created and 2 270 payment webhooks `APPLIED`;
- 902 support answers, all `deterministic`;
- app ERROR count 0;
- 3 Redis `evalsha` errors with no failed request.

The `evalsha` errors are consistent with NOSCRIPT on first use followed by
EVAL fallback; this wasn't confirmed further.

**Concurrent SSE:** 250 streams over 50 orders, all opened and held the full
60 s. Time to first frame p50/p95/p99/max: 259/318/345/352 ms; 0 errors
(`run1/sse.json`).

**Resources:** peak memory API 72 MiB, PostgreSQL 149 MiB, worker 10 MiB,
Redis 9 MiB. Final RSS: API 68 MB, worker 33 MB.

**Bottleneck signal (tuning item, not changed in this batch):** the API's
PostgreSQL pool (max 20) ran empty on 17 543 acquires, for 935 s of
cumulative acquire wait. The worker saw 8 empty acquires. Pool wait is the
likely cause of the p95/p99 growth at 250–500 req/s, when no container was
near its CPU limit. The counters are cumulative, so the wait can't be split
by step. Re-measure with a larger API pool (`pool_max_conns`, bounded by
PostgreSQL `max_connections` = 100 across both roles) before choosing a new
default.

**Dispatch latency** is not in this run: perf orders are paid but never
marked READY. READY→first offer and READY→assignment come from the scenario
table above. **ETA latency** is part of `track_snapshot` and the SSE first
frame (heuristic ETA; no OSRM in the perf stack).

**Ceiling evidence:** an earlier unintended 5-second probe at higher rates
(`artifacts/P3/batch-07/perf/aborted-5s-steps/`) degraded from 500/s and hung
the shared Docker Desktop engine during a 5000 offers/s step. So 1k GPS
writes/s, 1k SSE streams and 5k offer reads/s (the P3-06 upper targets)
were **not achieved here**. The environment did not permit them, and they
are not claimed.


## Known limits of this evidence

- One machine, a shared VM, and the load generator on the same VM as the
  stack. No horizontal scaling was tested.
- No public deployment, so there are no public latency or smoke numbers
  (P0-15/P0-16 remain BLOCKED).
- No real Anthropic call was made (no key). Support latency covers the
  deterministic/fallback path only.
