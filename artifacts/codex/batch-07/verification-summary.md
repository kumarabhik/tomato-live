# CODEX-63 through CODEX-72 summary

## Exact revision

`45c738b` (`integration/p1`, tag `p3-local-baseline`), including gated P3
merge `558572e`. Codex evidence/implementation commit is recorded after this
report is committed.

## Results

| Ticket | Status | Result |
|---|---|---|
| CODEX-63 | Verified | Claude's simulator failure-reason implementation adopted; conflicting raw-detail patch excluded. Combined simulator tests pass. |
| CODEX-64 | Verified | Five bounded retries, exponential backoff and GET reconciliation added. Permanent errors are not retried; duplicate status writes are prevented by test. |
| CODEX-65 | Verified | Fresh scheduled API/worker/Redis fault run recovered 300/300 delivered; zero final live claims and unfinished jobs. |
| CODEX-66 | Verified | Targeted race/recovery/P3 checks passed on exact SHA. |
| CODEX-67 | Verified | Actual Prometheus scrape contains bounded labels and DB/dispatch/GPS/HTTP metrics; no sensitive identifiers observed. OTel bounded-attribute unit test passed. |
| CODEX-68 | Verified measurement | Pool wait, active/idle pool, queue and lock-wait evidence captured. Optimization recommendation is reduced fan-out/row contention; no pool size change made. |
| CODEX-69 | Reused evidence | Existing achieved 250-stream/k6 evidence retained from P3; no concurrent heavy rerun was performed. |
| CODEX-70 | Handoff | H3 and Redis Rate remain isolated reusable components; no competing production implementation. |
| CODEX-71 | Verified spike | Official VROOM v1.15.0 container solved two capacity-constrained shipments with directed custom matrix; invalid and infeasible cases tested. Solver timeout remains pending. |
| CODEX-72 | Verified report | This report and `docs/CODEX_STATUS.md` updated; shared ROADMAP untouched. |

## Recovery denominator

First three-retry chaos attempt: 300 assigned/picked, 285 delivered, 15
PICKED_UP after API restart. Retry budget was insufficient for the restart
window. Second five-retry attempt: 300 assigned/picked/delivered, 0 waiting,
0 live claims, 0 unfinished/dead jobs, 0 unpublished outbox rows and 0 riders
over capacity. All supported SQL invariants passed; I12/I14/I16 remain
behaviorally pending.

## Blockers

VROOM solver timeout behavior was not executed in the bounded spike. Public
deployment/CI remain blocked by the previously documented authorization gate.
