# Tomato Live — Architecture Decision Record

**Baseline:** design_doc_v1.1.md, FROZEN.  
**Date:** 22 December 2026.  
**Purpose:** Capture accepted decisions, review changes, tradeoffs; future deviations only supported by reproducible implementation/evaluator evidence. This is not a benchmark report. The source v1 document and subsequent discussion were available; the other reviewer's separately reported v1.1 files were not available for direct inspection. Reconstructed accepted decisions from the review transcript, not claimed independent test reproduction.

## Frozen ADRs

| ID | Decision | Reason and tradeoff | Verification / revisit trigger |
|---|---|---|---|
| D01 | Go modular monolith with API/worker/relay subcommands | One transaction domain, simpler deployment; independent resource pools without microservices | Actual sustained scaling need |
| D02 | PostgreSQL durable queue and outbox | Atomic READY/job and commit-derived events; avoids broker dual-write | Measured queue/poll/retention bottleneck |
| D03 | Physical capacity slots, unique live order/slot and pending offer | DB safety under races, reservations count capacity; more rows than counters but inspectable | Real invariant failure (never weaken) |
| D04 | One pending offer/order, 30s DB deadline | Simple exclusive reservation; ignored offers cost waiting but no speculative slot hoarding | Measured acceptance/timeout issue; baseline contract fixed |
| D05 | Universal order->rider->slot->offer lock discipline; queue leases separate | Prevent lock inversion, DB constraints guard final effects | Reproducible deadlock; add test before change |
| D06 | event_seq vs public_version | Fix repeated offer event duplicate keys; audit independent of public status | Three-offer expiry regression and SSE replay test |
| D07 | Redis GEO nearest known fresh; bulk SQL free-slot filter and lock revalidation | Efficient pings and proximity; no H3 ring correctness claim, no cross-store atomic freshness | Measured candidate miss or load issue |
| D08 | Eval actor cohort, restaurants exactly near, no eval geofence | Avoid ghost riders across test batches; same-cohort priority, zero-rider fallback only genuinely pinging fresh | Actual evaluator fixture behavior |
| D09 | Targeted durable wake event per release, no shared counter | Shared counter hot row and check/reschedule race; oldest eligible within radius, one job SKIP LOCKED, any unfinished job retain, poll fallback | Mid-search/queued-running race and 20 deliveries |
| D10 | Short retry for no candidates and prior expired/declined rider reuse | Prevent one-rider indefinite cooldown; no global optimizer delay | One nearby rider timeout/reoffer |
| D11 | Durable session epoch + monotone cache, SQL hydrate on miss; legacy arrival order | Prevent reset and Redis flush granting old JWT; tradeoff cold reads and explicit activation coordination | Restart, stale token, flush/rotate tests |
| D12 | ONLINE/OFFLINE/UNKNOWN, noeviction, retain presence evidence > grace | Redis loss not proof every rider offline; memory/cleanup design | Redis flush and sweeper race |
| D13 | Known offline 60s; auto revoke only READY after 600s grace and exact claim | Recover stuck pre-pickup orders; prevents premature evaluator reassignment. No handover until server pickup, never after pickup; revoked same rider excluded from auto reoffer | Pickup/revoke race, stale JWT/legacy action |
| D14 | Active/delivered accepted replay 200; cancelled/revoked -> 409 ASSIGNMENT_ENDED | Historical idempotent effect does not imply still authorized collection | Accept/cancel/accept regression |
| D15 | Exact decimal mock amount, controlled aliases; eval supplied total trusted | Taxes/fees unknown; no rupee/paise guessing, no floating money; strict production computed total | Actual evaluator schema/amount fixture |
| D16 | Raw HMAC + timestamp + idempotent event outcomes | Forgery/stale rejected, fresh duplicate 200/no effects, processed ID hash conflict 409 | Webhook signature/raw/replay test |
| D17 | Payment events, separate receipts and refund per receipt; one applied/order | Extra receipts refunded individually, no double applied payment. Mock event ID = charge assumption due brief omits real charge ID | Three-payment net and cancellation tests |
| D18 | Invalid amount separate rejection audit; not processed-ID consumption | Corrected valid signed event can succeed if prior invalid had no effects | Wrong amount then corrected same ID |
| D19 | Stable promise/prep baseline and stop list even batching off | ETA includes earlier stops, false delay premise handled; route mutations serialized, actual order progress rebuilds plan | Second-order ETA and out-of-order completion |
| D20 | SSE public_version replay, Redis notifications best effort, claim recheck | Durable canonical snapshot and privacy despite lossy bus; bounded DB read cost | Stream latency/load and old-claim regression |
| D21 | Read-only support typed evidence with optional constrained LLM, deterministic fallback | No hallucinated status, no prompt-driven unauthorized changes; provider optional | Tool trace/false premise tests |
| D22 | Timeout policies 15m unpaid/10m paid unaccepted normal, disabled eval by default | Avoid indefinite abandoned order in real policy while preserving unspecified test flow | Evaluator guidance/customer confirmation |
| D23 | P0 public deployment, P1 race tests alongside dispatch | Live URL mandatory; avoid late integration surprise | Actual deploy smoke and CI |
| D24 | Rate limit actor-scoped first bonus; H3 resolution8 surge second | Strong useful extras with low risk; shared IP tests; no dynamic pricing | Feature-flag A/B and baseline no regression |
| D25 | Route-aware batch Go third bonus; baseline plan FIFO | Small precedence permutation search; revalidate route version; no new language service | Actual route/detour evidence |
| D26 | Optional backlog-only Hungarian in Go, age penalty for unmatched | Matching normal low-rate orders not worth extra delay; independent additive costs only; route interaction caveat | Measured wait/distance/fairness benefit |
| D27 | Defer Rust/C++/C#/ONNX and real ML training | No dataset, unnecessary failure surface; ML future with prediction-time features and honest metrics | Genuine measured need + labeled data |
| D28 | Evidence-driven freeze | Paper reviews converged; real Go tests next, not synthetic claims | Implementation repro/evaluator clarification only |

## Review evidence disposition

- Review 1 reported small PostgreSQL slot-race tests (100 orders capacity2 -> 2 reservations; 50 jobs same order ->1), event collision, wake deadlock and synthetic ghost/H3 examples. Treated as rationale, not independently verified Go evidence.
- Review 2 refined custody, session, wake and receipt logic. Discussed synthetic matching benefit mainly backlog, no Rust/C++ necessity; Poisson windows vs order share distinguished.
- Final review reported reproduced wake interleavings, payment sketch net and diagrams, and closed UNKNOWN presence, offline grace and corrected invalid ID. Those scripts/results were not materialized here; repeat against Go integration and database.
- No benchmark numbers, public repo/deployment or model quality claimed prior to implementation. All SLOs prospective.

## Change template (append only)

```text
ADR / date / author:
Status: PROPOSED | ACCEPTED | REJECTED | SUPERSEDED
Affected design section and invariant IDs:
Trigger: exact failing test/evaluator clarification/measurement (link artifact)
Current expected vs observed:
Options, trade-offs:
Decision (smallest necessary change):
Compatibility/security effect:
Migration / rollback plan:
Regression test and actual result:
Affected docs/roadmap tickets:
```

Do not use ADR to retroactively justify an untested shortcut. Verify actual failure and fix; preserve external contract/hard invariants. If no evidence, keep baseline.
