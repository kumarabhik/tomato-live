# Tomato Live — Implementation Roadmap

**Baseline:** docs/design_doc_v1.1.md (frozen).  
**Status:** All items initially NOT STARTED. The design is complete; no code, repository, deployment, benchmark or test is claimed.  
**Objective:** Deliver M1–M7, G1–G2 on a live public evaluator-compatible endpoint first; bonuses only after the baseline is demonstrably correct.  
**Authority:** Read AGENTS.md, SYSTEM.md, design, DECISIONS.md and EVAL_COMPATIBILITY.md before work.

## Operating rules

- Sequential gates P0 → P1 → P2 → P3 → P4 → P5. Independent subtasks may overlap only with assigned ownership and no integration conflict; gate cannot be passed on promised work.
- Each ticket: implement, unit/integration test as applicable, document route/flag, run exact checks, attach evidence. Never mark done on a generated stub.
- Real PostgreSQL and Redis for transactional and location integration; use deterministic fixtures/barriers, not mock-only race claims.
- Keep project buildable and deployed after each phase. Use small commits, migrations + compatibility tests, and update docs only for evidence-driven changes.
- No bonus that jeopardizes mandatory requirements. If time constrained, cut P5 first, then surge; protect G1/G2 and public deployment.
- Public GitHub repo must be created after brief unlock. Do not create/publish before actual authorization/unlock, and do not expose credentials. Live endpoint is a P0 deliverable; if hosting or credentials unavailable, disclose blocker, keep local reproducible and get user input rather than falsely mark deployed.
- Default eval auto-cancel disabled, offer TTL 30s, presence offline 60s, offline revoke grace 600s. Short test timers isolated; do not deploy them.

## Evidence and gate protocol

For each task record: ID, status (NOT STARTED / IN PROGRESS / BLOCKED / VERIFIED), owner, commit SHA, command, output summary, artifact path, unresolved issues. Maintain evidence in artifacts/<phase>/<run-id>/ (redact secrets and precise personal data), and link from a status table in the repo. All checkboxes below require verified evidence. Use test failure as signal, not reason to lower assertions. For each gate report failed/blocked checks and actual public URL only if verified.

```mermaid
flowchart LR
  P0[API auth payments and live deploy] --> P1[Dispatch and real races]
  P1 --> P2[SSE ETA and support]
  P2 --> P3[Simulator and evidence]
  P3 --> P4[Rate limit and H3 surge]
  P4 --> P5[Batching and optional matching]
```

## P0 — Contract-first foundation and public vertical slice

**Goal:** Live, reproducible API with order creation, authentication and signed payment flow. Do not delay deployment until final phase.  
**Requirements:** M1, M2 foundation, M6. I01/I02/I09/I18.  
**Critical dependencies:** confirm evaluator assumptions, repo unlock, hosting access or explicit blocker.

### P0.1 — Repository, tooling and contract
- [ ] P0-01 Read frozen design and compatibility appendix; map all exact required endpoints before writing code. Record only actual clarifications.
- [ ] P0-02 Initialize newly created public repo after unlock; Go module, .gitignore, license as appropriate, directory layout, gofmt/vet/CI, Docker multi-stage non-root image, Makefile targets, README quickstart.
- [ ] P0-03 Compose PostgreSQL + Redis noeviction + migrations + API; persistent DB volume, environment config validation, health probes, graceful shutdown. Build with pinned versions.
- [ ] P0-04 Write OpenAPI for exact brief routes, request examples, error envelopes, proposed aliases explicitly; /docs and /openapi.json; route/schema contract tests. Avoid exposing unimplemented mandatory endpoints as successfully working.
- [ ] P0-05 Structured logs/request IDs, body/timeouts, error mapper, auth middleware, resource ownership policy, secret handling.

### P0.2 — Identity and actor hook
- [ ] P0-06 Actor/restaurant/rider/customer/cohort migrations, provisioned user login, fixed JWT algorithm/claims, admin credentials separate. Actor token role tests and access denial.
- [ ] P0-07 EVAL_MODE hook exact request and response; counts, UUIDs, capacity physical slots, cohort, restaurant exactly near, deterministic customer/rider seeded positions, valid arbitrary global GEO. Redis initial presence setup with cleanup upon seed failure.
- [ ] P0-08 Verify public eval mode isolation, protected hook disabled normal, no admin minted from hook, no required hidden header, role-based ownership.

### P0.3 — Orders and payment
- [ ] P0-09 Migrations for orders/idempotency, exact decimal amount type, order events event_seq/public_version, outbox, payment events/receipts/refunds/rejections.
- [ ] P0-10 Normalization adapter: aliases, total/items, seeded location fallback, canonical hash. Strict semantic validation; eval trusted supplied total; no guessed currency conversion. Store prep estimate/promise.
- [ ] P0-11 Transactional create, GET, allowed state machine foundation, illegal transition/ownership tests. READY behavior must only enqueue when P1 installed; if not available yet return clear feature-not-ready error rather than fake assignment. P0 paid ACCEPTED path works.
- [ ] P0-12 Raw HMAC timestamp verification, event ID outcome, corrected invalid amount, first applied receipt, extra/cancelled receipts, mock refund durable processing. Verify no accepting unpaid.
- [ ] P0-13 Cancel before pickup, receipt refund; timeouts configurable and off eval. Include payment race and duplicate tests: same valid webhook, stale, forged, raw body mutation, wrong amount correction, three distinct successes, cancellation late payment.
- [ ] P0-14 100 concurrent create retries; same key diff request, normalized aliases/amounts; independent order/payment SQL checks.

### P0.4 — Deployment
- [ ] P0-15 Deploy public skeleton with TLS, docs, auth, actor hook, create/get/accept-paid, webhook, readiness. Env exact test secret and eval mode in isolated challenge server; no public DB/Redis.
- [ ] P0-16 Public smoke script verifies docs, exact hook, roles, duplicate order, forged/stale/fresh/duplicate payment. Record real URL + SHA + sanitized response codes; verify public from external client.
- [ ] P0-17 Document run commands, migrations, demo admin provisioning, EVAL_COMPATIBILITY; CI green.

**Gate G-P0:** live verified (or BLOCKED with exact hosting issue, not complete); local tests real deps; API/docs shape exact; idempotency/paid gate/receipt invariants zero violations. Output test evidence P0, route coverage table, deployment URL and caveats. No dispatcher in HTTP request.

## P1 — Correct dispatch and location under concurrency

**Goal:** M3/M4; transactional slot claims, 30s deadline, targeted wake, reconnect and recovery.  
**Requirements:** I03–I08, I10, I12–I13, I15–I17.  
**Write race tests alongside mechanisms, not after feature completion.**

### P1.1 — Schema and worker skeleton
- [ ] P1-01 Add offers, claims, job leases, wake events, route stops and indexes/check/FKs; complete physical slots migration. Partial unique constraints demonstrated with direct conflicting inserts.
- [ ] P1-02 SQL transaction helpers and fixed lock order; no network under business locks. Use-case interfaces; generation and exact claim IDs.
- [ ] P1-03 Durable queue leasing SKIP LOCKED, token conditional ack/retry, due jobs, poll fallback, bounded concurrency; expiry/refund jobs and reconciler.
- [ ] P1-04 READY writes dispatch generation + job + event atomically; HTTP returns after commit. Worker crash before/after create job tests.

### P1.2 — Location and sessions
- [ ] P1-05 Redis GEO/presence/latest location Lua atomic update, strict coordinates and server ingestion time; no per-ping SQL; bounded memory/noeviction.
- [ ] P1-06 Logical ONLINE/OFFLINE/UNKNOWN, 60s cutoff, compare-and-remove sweeper; retain known sample >600s; cache flush unknown tests.
- [ ] P1-07 Server session epoch durable SQL, authenticated rotate, monotone Redis activation/cache hydrate, strict sequence; legacy arrival-order path. Previous token after flush and rotate/hydration interleaving tests; no cache bootstrap from JWT.
- [ ] P1-08 GEO radius sorted search, batch availability query, candidate revalidation, cohort isolation and genuine-ping fallback for zero-rider cohort. Test nearest, full nearest farther free, ghost cohorts, global coords.
- [ ] P1-09 Poll GET exact offers response and actor ownership; index query inspect, read benchmark baseline.

### P1.3 — Offers and races
- [ ] P1-10 Reserve under order->rider->slot lock, unique live claims, pending offer + expiry job + audit event atomically; no-candidate retry same generation, untried priority and short reuse.
- [ ] P1-11 Accept exact offer, DB clock after locks, < deadline, same reservation becomes assignment, baseline plan stops; idempotent active/delivered replay; ended -> 409.
- [ ] P1-12 Expiry, decline, new generation, no old offer resurrection, durable event_seq/public_version split; three successive offers regression.
- [ ] P1-13 Pickup/delivery/cancellation release exact claim, stop plan mutations, assignment fence, revoke reason history; terminal replay safe, no stop leakage.
- [ ] P1-14 Race barriers: 50 jobs one order, 100 orders one capacity2 rider, 100 accepts same offer, accept vs expiry at boundary and lock wait, old offer vs new, cancellation vs accept/pickup, repeated delivery. Independently query invariants after each.
- [ ] P1-15 Offline recovery: known stale grace600s, READY exact claim only; no Redis UNKNOWN revoke or after pickup; legacy revoked rider not reoffered same order; race pickup vs revoke. Document physical custody assumption.

### P1.4 — Wake events and recovery
- [ ] P1-16 Durable wake written per release, lease and radius/scope-targeted oldest queued job SKIP LOCKED; mark consumed atomically after scheduled; any unfinished job check and capped retry; polling no-candidate <=~2s healthy.
- [ ] P1-17 Test 20 concurrent deliveries + 100 eligible waiting orders, no deadlocks in fixture and 20 slots refilled eventually; oldest outside radius not woken; worker mid-search release and RUNNING->QUEUED interleavings. Reconnect hint coalescing; no shared wake row.
- [ ] P1-18 Worker crash after reserve commit before ack, lease expiration, relay/wake failure, Redis failure. Reconciler missing/overdue work, dead job alert; old generation no effects.
- [ ] P1-19 Run real integration repeatedly and Go race detector; independent invariant checker initial cmd; record SQL queries/results and random seeds. Deploy P1 smoke: full paid READY -> offer -> accept -> pickup -> deliver, timeout and next rider.

**Gate G-P1:** zero live duplicate/capacity/terminal-slot violations across repeated tests; exact 30s deployment and DB deadline boundary; no ghost eval cohort; all required P1 test cases verified, public endpoint updated. This is the highest-value gate. Stop and fix if any invariant fails.

## P2 — Realtime, stop-aware ETA and grounded support

**Goal:** M5/M7 with secure tracking and useful explanation.  
**Requirements:** I11/I14/I17.

- [ ] P2-01 Confirm baseline plan for every assignment, ordered pickup/dropoff and route_version; legal out-of-order progress rebuilds plan atomically. Test second-order ETA includes preceding stops, cancellation removes stops.
- [ ] P2-02 Deterministic ETA by stage, Haversine/road factor/config speed/dwell, stable promise/prep_due, honest stale/null and confidence; unit tests on route lengths, stage, stationarity, stop change. Separate prediction snapshots from actual outcomes.
- [ ] P2-03 Outbox relay at-least-once, per-order event_seq/public_version, public events only replay; Redis pub/sub fanout, canonical snapshot, gap reconciliation, relay retry.
- [ ] P2-04 SSE authorization, bearer fetch streaming, snapshot/reconnect Last-Event-ID, keepalive, buffered subscribe-before-snapshot, real-time location coalescing and ETA; claim revalidation and old-assignment privacy fence.
- [ ] P2-05 SSE tests: status replay, pub/sub loss, old rider location, unauthorized stream, token expiry, terminal, slow subscriber, Redis flush; measure bounded memory/latency.
- [ ] P2-06 Implement typed get_order/get_assignment/get_tracking/get_timeline/classify_delay tools, server-scoped principal/order, missing ID/ambiguity resolution, no mutations.
- [ ] P2-07 Support intent and factual templates; optional configured LLM tool orchestration with timeout + validation fallback; actual tool_calls/evidence and as_of in response; false premises corrected, missing data unknown.
- [ ] P2-08 Delay taxonomy with observed evidence, stage threshold vs stable promise; ops aggregation; tests for fake accident/injection/cross-order, no unsupported status, no traffic hallucination. Test no model dependency path.
- [ ] P2-09 Public full M1–M7 smoke and README curl/SSE examples. Optional minimal HTML/CSS/JS tracker only after API solid.

**Gate G-P2:** public M1–M7 demonstrated from actor hook through delivery, live position/status/ETA, reconnect and grounded support. Real tests verify no status version regressions, wrong-rider GPS or invented status.

## P3 — Simulator, independent QA, operational evidence

**Goal:** Good-to-have G1/G2 and engineering scoring; quantify actual results, not targets.

- [ ] P3-01 Go simulator flags seed, actor counts/capacity, duration, ping interval, accept/timeout/decline/offline %, delivery duration/bursts/geoclusters. Sign payment raw body; stable idempotency; moving riders and legal progress.
- [ ] P3-02 Independent invariant checker all I01–I18 where queryable, cross-table pending/assignment/stop/payment checks, report zero or exact violations, no mutation. Property/reference model with seed reproduction.
- [ ] P3-03 Baseline 100 riders/200 moving orders, eligible cohorts and completions; report all endpoints/codes and latencies.
- [ ] P3-04 100 riders/300 orders/120s with accelerated legal deliveries; verify zero double assignment/oversubscription and actual completed vs queued. Saturation without deliveries <=200 live claims; waiting backlog expected.
- [ ] P3-05 Repeat crash after commit-before-ACK, expiry lag, Redis flush, relay restart, SSE disconnect, cancelled and extra receipts. Record actual failure evidence.
- [ ] P3-06 Separate capacity experiments up to 1k GPS writes/s, 1k SSE, 5k offer reads/s if environment permits, publish actual tested resources/limits and error rates; no performance fiction.
- [ ] P3-07 Metrics dashboard/logs/traces, runbook, alerts, health, config documentation, resource pool/timeout tuning informed by metrics.
- [ ] P3-08 README exact endpoints and schema examples, public URL, /docs, simulator, auth, webhook signer, diagram, known assumptions, security notes. Walkthrough script on lock order/deadline/location scaling.
- [ ] P3-09 Tag verified baseline, CI all green, public smoke repeated, final coverage/evidence table aligned scoring.

**Gate G-P3:** evaluator-ready baseline submission. All mandatory and G1/G2 working, actual benchmark + caveats, public repo created after unlock, reproducible deployment, no outstanding critical violation. Only now start optional bonus work.

## P4 — Rate limiting and H3 surge

- [ ] P4-01 FEATURE_RATE_LIMIT token buckets by actor/category, generous eval IP ceiling, bounded Redis fallback, 429 Retry-After. Test actor isolation, shared IP load, ping/poll budgets and stress.
- [ ] P4-02 H3 resolution8 zone demand/free slots aggregation with smoothing, freshness/cohort filtering, heatmap/admin JSON; FEATURE_SURGE default off baseline.
- [ ] P4-03 Optional bounded surge score/idle fairness and order age guard; baseline nearest preserved; no pricing changes. A/B same seeds, wait tails and distance/fairness metrics.
- [ ] P4-04 Public demonstrated rate-limit and surge separately with flags and evidence; rerun baseline tests flags off.

**Gate G-P4:** working bonuses independently toggled, no M regression or evaluator rate limit accidental block.

## P5 — Batching and optional backlog matching (time permitting)

- [ ] P5-01 Go pure route planner enumerate precedence-feasible two-order permutations, constraints/detour/promise and deterministic tie. Unit fixtures.
- [ ] P5-02 Versioned proposed route on B offer, sorted order locks, accept plan revalidation/recompute outside transaction, atomic plan+claim; fallback and deadline.
- [ ] P5-03 Feature flag, route race/cancel/pickup tests, A/B seeded distance/ETA/promise/wait metrics. Do not claim savings without measured comparison.
- [ ] P5-04 OPTIONAL backlog-only Hungarian slot duplication for additive costs, dummy unmatched age penalty, bounded time, independent revalidation, route interactions not silently treated independent.
- [ ] P5-05 Demonstrate bonus live and rerun all race/invariant tests. If no measurable gain, remove/disable optimizer without disturbing baseline. Defer ML/C#/Rust/C++.

**Gate G-P5:** only verified bonus claims; known unsupported scenarios disclosed.

## Submission evidence matrix (fill as implemented)

| Requirement | Phase | Evidence artifact | Status |
|---|---|---|---|
| M1 exact API/auth/docs | P0–P2 | pending | NOT STARTED |
| M2 FSM/idempotency | P0/P1 | pending | NOT STARTED |
| M3 location & age | P1 | pending | NOT STARTED |
| M4 concurrency/expiry | P1/P3 | pending | NOT STARTED |
| M5 tracking ETA | P2 | pending | NOT STARTED |
| M6 webhook | P0 | pending | NOT STARTED |
| M7 grounded support | P2 | pending | NOT STARTED |
| G1 race integration | P1/P3 | pending | NOT STARTED |
| G2 moving simulator | P3 | pending | NOT STARTED |
| Bonus flags | P4/P5 | pending | NOT STARTED |
| Live public validation | P0–P3 | pending | NOT STARTED |

**Next action:** P0-01 then P0-02. Do not launch all phases at once. After each gate run evidence review; record deviations in docs/DECISIONS.md.
