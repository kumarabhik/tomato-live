# CODEX-53 through CODEX-62 verification summary

## Exact backend

`497374b10e3d62a00375880966ace6a6d651df39` on `integration/p1`.

## Results

| Ticket | Status | Actual result |
|---|---|---|
| CODEX-53 | Partial | Build, vet, normal tests and the initial P2 integration subset passed on disposable PostgreSQL/Redis. A later rerun failed only because the OSRM container had stopped and the route test correctly fell back to heuristic; the focused rerun passed after OSRM restart. One full race-suite wake test failed once; three isolated reruns passed. |
| CODEX-54 | Partially verified | Fresh A completed 200/200 with zero failures. Fresh B completed 295/300 by the 120s cutoff; all 84 recorded failures were status-0 `context canceled` cutoff effects, not API responses. |
| CODEX-55 | Partial | Existing P2 tracking/support/reconnect integration subset passed; no new full independent execution is claimed after interruption. |
| CODEX-56 | Pending | No achieved concurrent SSE load denominator is claimed. |
| CODEX-57 | Partial | Existing support behavioral tests and 12/12 negative controls passed; no live external model call was claimed. |
| CODEX-58 | Partial | Existing relay/outbox integration subset passed; fresh fault-recovery rerun is pending. |
| CODEX-59 | Partial | Real OSRM v6.0.0 synthetic grid Route/Table calls passed: 488.2 m, 70.2 s. Integrated route test passed for OSRM and unreachable-engine heuristic fallback. Regional OSM and timeout cases remain pending. |
| CODEX-60 | Pending | No new application observability integration was performed. |
| CODEX-61 | Handoff | H3 and Redis Rate remain isolated, pinned spike components; no production wiring claimed. |
| CODEX-62 | In progress | Status and evidence were updated without changing shared ROADMAP.md. |

## Known limitation

Docker Desktop became unavailable after the interrupted run: the
`dockerDesktopLinuxEngine` named pipe was missing. Container-dependent tests
were stopped rather than converted into claims.
