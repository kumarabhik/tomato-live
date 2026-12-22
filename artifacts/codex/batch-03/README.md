# Codex Batch 3 verification evidence

Date: 2026-12-22. Backend tested: Claude Batch 4 commit `742d11c`.
Combined isolated branch: `codex/batch-03`, including Codex Batch 2 tooling
(`324c24c`) and the simulator (`235a341`). No Claude branch was merged or
modified. The disposable stack used PostgreSQL on port 55442, Redis on 56389,
and the API on 18080.

## Integration and dependencies

The isolated worktree contains Claude's committed backend plus Codex's verified
checker, black-box harness, simulator, and spikes. Actual migrations were
applied by the API container. `go test -tags integration -count=1 ./...`
passed; the targeted race/recovery integration runs also passed.

The independent SQL checker reported zero violations for every supported check.
It checked live claim uniqueness/capacity, offer/claim matching, assignment
legality, expiration, terminal cleanup, durable expiry/wake work, generation
fences, revoke rules, and route-stop completion. Pending are only I12 (location
freshness/SSE is Redis/stream-backed), I14 (support evidence is not relational),
and I16 (full session-epoch behavior needs Redis/API checks).

## Black-box and recovery checks

The real integration suite passed duplicate assignment, capacity, simultaneous
acceptance, expiry acceptance, cancellation, pickup/revocation, duplicate
delivery, Redis flush, session rotation, old-sequence replay, stationary pings,
known-offline versus UNKNOWN, and fresh reconnection recovery. Pickup/delivery
released the exact claim only after the terminal transition; the capacity-2
scenario also confirmed no early release.

## Simulator

The JSON files in this directory are the raw sanitized simulator outputs.

| Scenario | Created | Assigned | Delivered | Failures | Result |
|---|---:|---:|---:|---:|---|
| A: 100 riders, 200 orders | 200 | 200 | 200 | 0 | completed |
| B: 100 riders, 300 orders / 120s | 300 | 300 | 300 | 0 | completed |
| C: 100 riders, capacity 2, no delivery | 299 | 200 | 0 | 0 | 200 live claims, 0 capacity violations |

Scenario C exposed one missing create from the requested 300-order workload;
the runner did not classify it as an HTTP failure. It is reported rather than
silently treated as 300. Direct PostgreSQL inspection found exactly 200 live
claims and zero capacity violations.

## Fault recovery

Available disposable fault-injection tests executed successfully for worker
crash/restart, Redis failure in location handling, duplicate work, expired
leases, delayed expiry, and interrupted/idempotent refunds. No fault was
injected into Claude's shared development services.

## k6

Using `grafana/k6:0.55.0` against the isolated API:

* Burst: 1,000 order iterations, 1,000/1,000 checks, 0 failed requests,
  approximately 290.38 requests/s, average 326.68 ms, p95 495.01 ms.
* GPS: 29,181 completed requests, 819 dropped iterations, 0 failed requests,
  achieved 970.87 requests/s, median 51.93 ms, p95 281.53 ms, max 439.70 ms.
* A point-in-time `docker stats` snapshot during GPS showed API 14.45 MiB,
  worker 10.29 MiB / 72.10% CPU, PostgreSQL 137.6 MiB / 80.40% CPU, and
  Redis 5.28 MiB / 22.36% CPU. This is not a production capacity claim.
* SSE load was not run: the tested backend returned HTTP 501 for the track
  route, so the profile is an outstanding dependency rather than a result.

## Open-source spikes

`spikes/osrm` is an isolated standard-library proof of concept. Against the
public OSRM service it verified Route and Table, `longitude,latitude` ordering,
meters/seconds units, and deterministic Haversine fallback code. The official
container pull did not complete within the spike window, so local-container
timeout/unreachable execution was not claimed. OSRM documents the API contract
in its [HTTP API documentation](https://project-osrm.org/docs/v26.6.1/http); the
official package is tracked in the [OSRM container package](https://github.com/project-osrm/osrm-backend/pkgs/container/osrm-backend).

`spikes/h3` built and ran with pinned `h3-go/v4@v4.6.0` and produced geographic
resolution-8 cells for four locations. `spikes/rate` built and ran against the
isolated Redis with `redis_rate/v10@v10.0.1`; 20 concurrent requests produced
5 allowed requests under a 5-per-second limit. Local fallback and Redis outage
behavior were not integrated into the application and remain pending.

## Outstanding defects/dependencies

* Scenario C has the one-create shortfall described above and should be
  reproduced before treating the simulator as a strict 300-order gate.
* SSE/tracking is still unavailable (501), leaving I12 and the SSE k6 profile
  pending.
* Support tools and full session-epoch evidence remain P2 integration work.
* No public deployment or public smoke result was claimed.
