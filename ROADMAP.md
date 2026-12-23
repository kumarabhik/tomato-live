# Tomato Live — Implementation Roadmap

**Baseline:** docs/design_doc_v1.1.md (frozen).  
**Status:** P0 batches 1–2 finished; P0 is implemented and verified **locally**. Batch 3 verified P1-01, P1-02 and P1-04 … P1-10 locally; Batch 4 verified P1-11 … P1-15 locally; Batch 5 verified P1-03 (reconciler), P1-16, P1-17 and P1-18 locally; P1-19 is verified locally but its public deploy smoke is BLOCKED, so gate G-P1 is **not** passed. Batch 6 verified P2-01 … P2-08 locally and the local part of P2-09; P2-09's public smoke is BLOCKED, so gate G-P2 is **not** passed. Public repository, public deployment and GitHub CI are **BLOCKED** pending authorization (see Progress record). No public URL or benchmark exists.  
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

## Progress record (resume point for any agent or new conversation)

| Field | Value |
|---|---|
| Current phase | P3 (P3-01 … P3-07 verified locally in batch 7; P3-08 partly done (public URL blocked); P3-09 BLOCKED: CI/public smoke). P0/P1/P2 public parts are still blocked, so G-P1/G-P2/G-P3 are not passed |
| Last completed batch | **Batch 7: P3-01 to P3-09 (local)**, branch `p3-batch-07` (code `7cf92bb`, `00982ba`, `aae8bf0`, `5361ee1`, `7779e2e`; docs/evidence `a435797`, `e3ba103`), merged into `integration/p1` as `558572e`. Evidence: `artifacts/P3/batch-07/README.md`; results `docs/P3_RESULTS.md`; Codex handoff `artifacts/P3/batch-07/CODEX_HANDOFF.md`. `codex/batch-06` @ `c4b8e6c` NOT merged (conflicts in Codex-owned simulator files) |
| Batch 5 | **Batch 5: checkpoint + P1-16 to P1-19 + P1-03 reconciler**, local branch `p1-batch-05` (code `5ef227d`, `e19a6b8`); integration branch `integration/p1` merges it with `codex/batch-02` @ `0af01c9` and the Kiro evidence. Evidence: `artifacts/P1/batch-05/README.md`. |
| Batch 4 | **P1-11 to P1-15**, local branch `p1-batch-04` (based on `p1-batch-03` @ `f5f2ba1`). Evidence: `artifacts/P1/batch-04/README.md`. Reuse decisions: `docs/OSS_INTEGRATION_MATRIX.md`. |
| Batch 3 | P1-01 to P1-10, code commit `c054f32` on `p1-batch-03`. Evidence: `artifacts/P1/batch-03/README.md`. |
| Previous batch | Batch 2: P0-11 to P0-17 (status **BLOCKED**: P0-15/P0-16 need an authorized hosting target and P0-17's "CI green" needs the GitHub repo; every executed check passed) |
| Code commit verified by the gate | Batch 7: `7779e2e` on `p3-batch-07` (full gate); `integration/p1` @ `558572e` has the identical tree (combined regression in `artifacts/P3/batch-07/combined/`). Batch 6: `38032e1` + `0ac627b` |
| Verified | P0-01, P0-03 … P0-14; P1-01 … P1-18 (batches 3–5); P2-01 … P2-08 and the local part of P2-09 (batch 6); P3-01 … P3-07 locally (batch 7) |
| In progress | — |
| Blocked | **P0-02** public GitHub repo (needs brief unlock + explicit authorization; no license chosen). **P0-15** public deployment (no hosting authorized). **P0-16** public smoke (needs P0-15). **P0-17** "CI green" (workflow never run on GitHub). **P1-19** and **P2-09** public smoke (need P0-15). **P3-08** public URL in README (needs P0-15). **P3-09** CI green + public smoke (needs P0-02/P0-15/P0-17); a local tag only. |
| Remaining in P0 | Only the externally blocked parts of P0-02, P0-15, P0-16, P0-17. |
| Remaining in P1 | Only the public part of P1-19 (deploy + public smoke), then gate G-P1. Codex independently verified batch 5 (`codex/batch-05`, `docs/CODEX_STATUS.md`). |
| Remaining in P2 | The public part of P2-09, then gate G-P2. Codex batch-06 verification evidence exists at `codex/batch-06` @ `c4b8e6c` but is not merged (simulator conflict). The optional HTML tracker was not built. |
| Evidence | `artifacts/P3/batch-07/` (batch 7); `artifacts/P2/batch-06/` (batch 6); `artifacts/P1/batch-05/` (batch 5); `artifacts/P1/batch-04/` (batch 4); `artifacts/P1/batch-03/` (batch 3); `artifacts/P0/batch-02/`; batch 1 in `artifacts/P0/batch-01/` |
| Latest results (batch 7) | gofmt/vet clean; `go mod verify` ok; unit 30 packages ok; host integration 31 packages ok; full race (container) 31 packages, 241 tests, 0 races (4 env-gated skips); concurrency ×5 under race 290/290 (58 tests) + 55 subtests, 0 races (after fixing a real apperr data race and a test-fixture connection leak found by the first run); migrations fresh/idempotent/advisory/edit-detect + upgrades from batch 1–5 schemas, compose DB `[1..7]`; compose smoke 122/0 (P0+P1+P2 M1–M7); P0 38 + P1 43 invariant checks 0 violations; negative control batch 7 15/15 and batch 6 12/12; Redocly 0 errors / 5 warnings; secret scan clean (eval webhook secret allowlisted); scenarios A/B/C ×2 seeds 0 failed ops / 0 violations; chaos run all SQL invariants pass; perf every step at target rate (orders 25/s, GPS 250/s, offers 500/s, reads 100/s, support 10/s, 250 SSE); real OSRM Monaco test pass after fix |
| Batch 6 results | gofmt/vet clean; `go mod verify` ok; unit 27 packages ok; host integration (with real OSRM v6.0.0) ok; concurrency ×5 under race 270/270 (54 tests), 0 races; mutation negative control 12/12 (after fixing 2 test gaps); migrations fresh `[1..7]`, upgrades from the batch 1–5 schemas and real compose DB `[7]`; compose smoke 122/0 including P2 M1–M7; P0/P1 invariant SQL 0 violations and the Codex checker 0 supported violations on API traffic; Redocly 0 errors / 5 warnings; full race in `combined/` |
| Batch 5 results | gofmt/vet clean; unit ok; race (container) 166 tests + 32 subtests pass, 0 data races; concurrency ×5 under race 220/220 (44 tests), 0 races; mutation negative control 11/11; invariant-SQL negative controls 9/9, 11/11, 4/4; migrations fresh `[1..6]`, upgrades from batch 1–4 schemas and real compose DB `[6]`; compose smoke 97/97; P0 38/0 and P1 43/0 invariants on API traffic (every wake final); Redocly 0 errors / 5 warnings |
| Batch 4 results | gofmt/vet clean; unit ok; race (container) 147 tests + 21 subtests pass, 0 data races; concurrency ×5 under race 155/155 (31 tests), 0 races; mutation negative control 9/9; invariant-SQL negative controls 9/9 and 11/11; migrations fresh `[1..5]`, upgrades from batch 1/2/3 schemas and real compose DB `[5]`; compose smoke 97/97 (real 30 s expiry, accept, pickup, delivery, decline); P0 38/0 and P1 38/0 invariants on API traffic with accepts/deliveries/declines; Redocly 0 errors / 5 warnings |
| Batch 3 results | gofmt/vet clean; unit ok; host integration ok; race (container) 129 tests + 21 subtests pass, 0 data races; P0+P1 concurrency ×5 under race 115/115, 0 races; mutation negative control 9/9 detected; invariant-SQL negative control 9/9; migrations fresh `[1 2 3 4]`, upgrades `[3 4]`/`[4]` and real compose DB `[4]`; compose smoke 74/74 (offer expired at 31 s); P0 invariants 38/0 and P1 invariants 24/0 on API-driven traffic (188 offers); Redocly 0 errors / 5 warnings |
| Batch 2 results | gofmt clean; vet clean; unit 45/45; unit+integration 91/91 (+13 subtests); race (linux/amd64 container) 91/91, 0 data races; concurrency/refund suites ×5 under race 75/75, 0 data races; migrations fresh `[1 2 3]` and existing-DB upgrade `[3]` then `[]`; Redocly 0 errors / 5 warnings; local compose smoke 52/52; prod-shaped TLS rehearsal smoke 52/52; invariant SQL 38 checks / 0 violations on 307 API-created orders, 365 payment events, 161 refunds (negative control detects 8/8 planted violations); batch-1 regression 50/50 tests still pass |
| Carried forward to P1 (from batch 2; resolved in batch 3 where noted) | READY dispatch wired in P1-04 (resolved); cancellation releases live claims and ends stops; delivery releases the exact claim (resolved in batch 4, P1-13); `dispatch_jobs` (0003) is the shared queue P1 extends (offer_id FK added with offers in P1-01). Worker has no health endpoint yet (process liveness only). The original challenge brief is not in the workspace (recorded in docs/EVAL_COMPATIBILITY.md §5; requested from the user). |
| Local dev facts | Docker Desktop must be running. The Windows host cgo toolchain fails `go test -race`, so run race suites in `golang:1.26.3-bookworm` on network `tomato_default` (command in `artifacts/P0/batch-02/README.md`). Windows curl is schannel: TLS rehearsal uses a curlrc with `cacert` + `ssl-no-revoke`. |
| Next recommended batch | Await user approval of batch 7. Then: Codex rebase of `codex/batch-06` onto `558572e` and independent verification; public repo/hosting/CI when authorized (P0-02/P0-15/P0-17 → P3-08/P3-09, G-P1…G-P3). P4/P5 must not start before G-P3. |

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
- [x] **VERIFIED** P0-01 Read frozen design and compatibility appendix; map all exact required endpoints before writing code. Record only actual clarifications.
  - Evidence: docs/ROUTE_MAP.md; route⇄spec contract test `TestOpenAPIMatchesRouteTable`. The original brief is not in the workspace; routes come from the frozen docs. No evaluator clarifications have been received.
- [ ] **BLOCKED** P0-02 Initialize newly created public repo after unlock; Go module, .gitignore, license as appropriate, directory layout, gofmt/vet/CI, Docker multi-stage non-root image, Makefile targets, README quickstart.
  - Done locally: git repo (branch `p0-batch-01`), Go module with pinned deps, .gitignore/.gitattributes (LF so migration checksums stay stable), layout per design §2.1, Dockerfile (multi-stage, digest-pinned, distroless nonroot, 5.1 MB), Makefile (lint/test/integration verified in container: artifacts/P0/batch-01/gate/06-makefile-targets.txt), CI workflow (YAML parses; **never run on GitHub**), README quickstart. **Blocked:** creating the public GitHub repo needs brief unlock plus user authorization; license not chosen (user decision).
- [x] **VERIFIED** P0-03 Compose PostgreSQL + Redis noeviction + migrations + API; persistent DB volume, environment config validation, health probes, graceful shutdown. Build with pinned versions.
  - Evidence: artifacts/P0/batch-01/gate/07-migration-and-image.txt, artifacts/P0/batch-01/operational-checks.txt (Redis outage gives degraded/200, invalid config exits 1, SIGTERM drain exits 0), artifacts/P0/batch-01/local-compose-smoke.txt. Redis noeviction asserted by the test harness. PG volume `pgdata`; DB/Redis ports bound to 127.0.0.1 only.
- [x] **VERIFIED** P0-04 Write OpenAPI for exact brief routes, request examples, error envelopes, proposed aliases explicitly; /docs and /openapi.json; route/schema contract tests. Avoid exposing unimplemented mandatory endpoints as successfully working.
  - Evidence: api/openapi.json served at /openapi.json and /docs; contract tests in internal/transport/http/openapi_test.go; Redocly lint 0 errors (artifacts/P0/batch-01/openapi-redocly-lint.txt). Unimplemented contract routes return 501 FEATURE_NOT_READY after auth (never fabricated success). /docs loads Swagger UI assets from the unpkg CDN (spec itself is self-hosted).
- [x] **VERIFIED** P0-05 Structured logs/request IDs, body/timeouts, error mapper, auth middleware, resource ownership policy, secret handling.
  - Evidence: `TestErrorEnvelopeAndAuthPolicy` and the HTTP stack integration tests. Covers per-request server UUID request IDs, JSON logs without headers/tokens, body limit (413), per-request timeout, panic recovery, the single envelope, Bearer-only auth (query tokens rejected), rider ownership, redacted config. Gap: CORS allowlist (design §15) not done.

### P0.2 — Identity and actor hook
- [x] **VERIFIED** P0-06 Actor/restaurant/rider/customer/cohort migrations, provisioned user login, fixed JWT algorithm/claims, admin credentials separate. Actor token role tests and access denial.
  - Evidence: migrations/0001_identity.sql (role-typed composite FKs, exact-slot deferred trigger, immutable capacity); HS256-only JWT with iss/aud/exp/sub/role/tv (`TestVerifyRejects`: alg none, HS512, tampering, expiry...); `TestAdminProvisionAndLogin` (operator CLI, bcrypt, token_version rotation, no escalation); `TestEvalTokensRoleAndOwnership`.
- [x] **VERIFIED** P0-07 EVAL_MODE hook exact request and response; counts, UUIDs, capacity physical slots, cohort, restaurant exactly near, deterministic customer/rider seeded positions, valid arbitrary global GEO. Redis initial presence setup with cleanup upon seed failure.
  - Evidence: `TestEvalHookEvaluatorScale` (100/10/200 → 310 actors, 200 slots, restaurants exactly at near, Redis GEO/presence with real_ping=0, offsets 300–1500 m, 24 h retention); cohort isolation and Delhi/London/Sydney/NYC near points; seed failure with Redis down or mid-seed → 503 with no DB rows or Redis keys; a SEEDING cohort's tokens are rejected.
- [x] **VERIFIED** P0-08 Verify public eval mode isolation, protected hook disabled normal, no admin minted from hook, no required hidden header, role-based ownership.
  - Evidence: `TestEvalHookDisabledIsPlain404`, `TestEvalHookDisabledInNormalMode`, `TestEvalHookExactShape` (no auth header needed, no admin token), ownership tests; the eval secret is refused at startup without EVAL_MODE (artifacts/P0/batch-01/operational-checks.txt). Deployment-level isolation is re-checked against the live URL in P0-15/P0-16.

### P0.3 — Orders and payment
- [x] **VERIFIED** P0-09 Migrations for orders/idempotency, exact decimal amount type, order events event_seq/public_version, outbox, payment events/receipts/refunds/rejections.
  - Evidence: migrations/0002_orders_payments.sql; direct conflicting-insert tests in internal/infrastructure/postgres/constraints_integration_test.go (idempotency PK + deferred FK, event_seq/public_version, applied receipt, refund per receipt with amount FK, paid gate, refund-only-cancelled, no cancel after pickup); migrations fresh/idempotent/concurrent/checksum-drift tests. Note: NUMERIC(18,2) rounds excess precision on input, so the 2-decimal rule is enforced in the money domain type (unit tested).
- [x] **VERIFIED** P0-10 Normalization adapter: aliases, total/items, seeded location fallback, canonical hash. Strict semantic validation; eval trusted supplied total; no guessed currency conversion. Store prep estimate/promise.
  - Evidence: internal/application/orders/normalize_test.go (aliases, contradiction 400, exact money, seeded dropoff fallback in eval only, eval-authoritative total with discrepancy flag, normal-mode sum check, canonical hash invariance and sensitivity, no geofence); promise formula in internal/domain/eta (design 1 km example = 260 s). Persisting prep/promise happens in transactional create and is asserted in **P0-11**. Fixed during testing: encoding/json accepts quoted strings into json.Number; replaced it with strict `jsonx.Number`.
- [x] **VERIFIED** P0-11 Transactional create (must persist and assert `prep_estimate_seconds`/`promised_at` carried from P0-10), GET, allowed state machine foundation, illegal transition/ownership tests. READY behavior must only enqueue when P1 installed; if not available yet return clear feature-not-ready error rather than fake assignment. P0 paid ACCEPTED path works.
  - Evidence: tests/integration/orders_test.go (`TestCreateOrderPersistsCanonicalOrder` asserts stored prep 900 s and promised_at = created_at + 900+120+60+travel+300 exactly; `TestCreateIdempotency` byte-identical replay, equivalent normalized body, 409 conflicts, customer-scoped keys, promised_at stable across retries; `TestCreateValidation` exact money incl. 3×0.10 = 0.30, 3 decimals 422, quoted 400; `TestCreateRollsBackOnFailure` injected trigger failure leaves 0 rows in all 5 tables then the same key succeeds; `TestGetOrderAuthorization` no existence leak; `TestStatusTransitionsAndPaidGate` paid gate, role matrix, no-op retry, READY 501 without change, versions 1..4 contiguous, outbox per event). Fixed during testing: prep_due_at now uses a single clock read. Gate: artifacts/P0/batch-02/gate/04, 05.
- [x] **VERIFIED** P0-12 Raw HMAC timestamp verification, event ID outcome, corrected invalid amount, first applied receipt, extra/cancelled receipts, mock refund durable processing. Verify no accepting unpaid.
  - Evidence: migrations/0003_jobs.sql (single durable queue `dispatch_jobs` + idempotent `mock_payment_provider_refunds` ledger; constraints proven in `TestDispatchJobConstraints`); tests/integration/payments_test.go (forged, modified body, whitespace change, stale ±window, malformed headers, JWT-not-a-substitute → 401 with no rows; fresh duplicate 200 no effect; same id different content 409; wrong amount 422 audited without consuming the id then corrected once; 3 distinct → 1 applied + 2 refunds, net 499.00, then cancel → net 0.00; provider failure ×2 then success with FAILED_RETRY recorded and 1 ledger row; crash after provider call + lease expiry → completed once, stale lease cannot ack; 5 duplicate jobs + 10 concurrent processors → 1 refund, 1 ledger row, 1 event). Unit: signature boundaries, parser, hash. Gate: gate/04, 05, 06.
- [x] **VERIFIED** P0-13 Cancel before pickup, receipt refund; timeouts configurable and off eval. Include payment race and duplicate tests: same valid webhook, stale, forged, raw body mutation, wrong amount correction, three distinct successes, cancellation late payment.
  - Evidence: tests/integration/cancel_test.go (owner/restaurant/admin cancel; others 404; repeat cancel no effects; cancel after pickup/delivery 409; paid cancel refunds once → REFUNDED, net 0; late payment → LATE_PAYMENT_CANCELLED, order stays CANCELLED, refund completed; guarded auto-cancel timers; no timer jobs in eval mode); config defaults 900/600 s and off in eval (`TestPolicyDurationsAndCORS`, `TestDefaults`). Race tests: see P0-14.
- [x] **VERIFIED** P0-14 100 concurrent create retries; same key diff request, normalized aliases/amounts; independent order/payment SQL checks.
  - Evidence: tests/integration/concurrency_test.go, barrier-released goroutines against the real HTTP stack + PostgreSQL: 100 same-key creates → 100×201, 1 order, 1 idempotency row, 1 event, 1 outbox, byte-identical bodies; 30/30 mixed payloads → 30×201 + 30×409, 1 order; 45 equivalent spellings → 1 order; 100 distinct keys → 100 orders; 50 duplicate webhooks → 1 fresh + 49 duplicates, 1 event, 1 receipt; 20 distinct events → 1 applied, 19 refunds completed, net 499.00; payment vs cancel ×25 and accept vs payment ×25 (both interleavings observed across ×5 repeats; 0 unpaid accepted, 0 nonzero net); 30 concurrent cancels → 1 transition, 1 refund. `TestDeterministicPaymentRaceOrderings` forces all four serializations by queueing on the row lock (pg_stat_activity barrier). Independent SQL: tests/sql/p0_invariants.sql, 38 checks, 0 violations on API-produced data (gate/10-invariants.txt), negative control 8/8 (invariants-negative-control.txt).

### P0.4 — Deployment
- [ ] **BLOCKED** P0-15 Deploy public skeleton with TLS, docs, auth, actor hook, create/get/accept-paid, webhook, readiness. Env exact test secret and eval mode in isolated challenge server; no public DB/Redis.
  - BLOCKED: no hosting target authorized and no paid hosting provisioned. Done locally: deploy/compose.prod.yaml (Caddy TLS, internal backend network, no DB/Redis ports, pinned digests, hardened containers), deploy/Caddyfile, deploy/prod.env.example, docs/DEPLOYMENT.md with exact infrastructure requirements; local rehearsal with `tls internal` passed (artifacts/P0/batch-02/prod-rehearsal-*.txt). Not verified: public reachability, ACME certificate, DNS.
- [ ] **BLOCKED** P0-16 Public smoke script verifies docs, exact hook, roles, duplicate order, forged/stale/fresh/duplicate payment. Record real URL + SHA + sanitized response codes; verify public from external client.
  - BLOCKED on P0-15. scripts/smoke.sh (52 checks incl. openssl-signed webhook, refund completion by the worker, late payment) passed 52/52 against the local compose stack and against the TLS rehearsal. No public URL has been checked.
- [ ] **BLOCKED** P0-17 Document run commands, migrations, demo admin provisioning, EVAL_COMPATIBILITY; CI green.
  - BLOCKED (CI part only): README (orders/payments curl, config, make targets), docs/DEPLOYMENT.md, docs/ROUTE_MAP.md and docs/EVAL_COMPATIBILITY.md §5 updated; .github/workflows/ci.yml extended (concurrency ×5, Redocly, compose/script checks). Every CI step ran locally (gate/01–08), but the workflow has never run on GitHub because no repository exists, so "CI green" is not claimed.

**Gate G-P0:** live verified (or BLOCKED with exact hosting issue, not complete); local tests real deps; API/docs shape exact; idempotency/paid gate/receipt invariants zero violations. Output test evidence P0, route coverage table, deployment URL and caveats. No dispatcher in HTTP request.

## P1 — Correct dispatch and location under concurrency

**Goal:** M3/M4; transactional slot claims, 30s deadline, targeted wake, reconnect and recovery.  
**Requirements:** I03–I08, I10, I12–I13, I15–I17.  
**Write race tests alongside mechanisms, not after feature completion.**

### P1.1 — Schema and worker skeleton
- [x] P1-01 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** Add offers, claims, job leases, wake events, route stops and indexes/check/FKs; complete physical slots migration. Partial unique constraints demonstrated with direct conflicting inserts.
- [x] P1-02 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** SQL transaction helpers and fixed lock order; no network under business locks. Use-case interfaces; generation and exact claim IDs.
- [x] P1-03 **VERIFIED (batch 3 + batch 5 reconciler, `artifacts/P1/batch-05`)** Durable queue leasing SKIP LOCKED, token conditional ack/retry, due jobs, poll fallback, bounded concurrency; expiry/refund jobs and reconciler.
- [x] P1-04 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** READY writes dispatch generation + job + event atomically; HTTP returns after commit. Worker crash before/after create job tests.

### P1.2 — Location and sessions
- [x] P1-05 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** Redis GEO/presence/latest location Lua atomic update, strict coordinates and server ingestion time; no per-ping SQL; bounded memory/noeviction.
- [x] P1-06 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** Logical ONLINE/OFFLINE/UNKNOWN, 60s cutoff, compare-and-remove sweeper; retain known sample >600s; cache flush unknown tests.
- [x] P1-07 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** Server session epoch durable SQL, authenticated rotate, monotone Redis activation/cache hydrate, strict sequence; legacy arrival-order path. Previous token after flush and rotate/hydration interleaving tests; no cache bootstrap from JWT.
- [x] P1-08 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** GEO radius sorted search, batch availability query, candidate revalidation, cohort isolation and genuine-ping fallback for zero-rider cohort. Test nearest, full nearest farther free, ghost cohorts, global coords.
- [x] P1-09 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** Poll GET exact offers response and actor ownership; index query inspect, read benchmark baseline.

### P1.3 — Offers and races
- [x] P1-10 **VERIFIED (batch 3, `artifacts/P1/batch-03`)** Reserve under order->rider->slot lock, unique live claims, pending offer + expiry job + audit event atomically; no-candidate retry same generation, untried priority and short reuse.
- [x] P1-11 **VERIFIED (batch 4, `artifacts/P1/batch-04`)** Accept exact offer, DB clock after locks, < deadline, same reservation becomes assignment, baseline plan stops; idempotent active/delivered replay; ended -> 409.
- [x] P1-12 **VERIFIED (batch 4)** Expiry, decline, new generation, no old offer resurrection, durable event_seq/public_version split; three successive offers regression.
- [x] P1-13 **VERIFIED (batch 4)** Pickup/delivery/cancellation release exact claim, stop plan mutations, assignment fence, revoke reason history; terminal replay safe, no stop leakage.
- [x] P1-14 **VERIFIED (batch 4; job/capacity races from batch 3)** Race barriers: 50 jobs one order, 100 orders one capacity2 rider, 100 accepts same offer, accept vs expiry at boundary and lock wait, old offer vs new, cancellation vs accept/pickup, repeated delivery. Independently query invariants after each.
- [x] P1-15 **VERIFIED (batch 4; custody assumption in DECISIONS D30 §9)** Offline recovery: known stale grace600s, READY exact claim only; no Redis UNKNOWN revoke or after pickup; legacy revoked rider not reoffered same order; race pickup vs revoke. Document physical custody assumption.

### P1.4 — Wake events and recovery
- [x] P1-16 **VERIFIED (batch 5, D32)** Durable wake written per release, lease and radius/scope-targeted oldest queued job SKIP LOCKED; mark consumed atomically after scheduled; any unfinished job check and capped retry; polling no-candidate <=~2s healthy.
- [x] P1-17 **VERIFIED (batch 5)** Test 20 concurrent deliveries + 100 eligible waiting orders, no deadlocks in fixture and 20 slots refilled eventually; oldest outside radius not woken; worker mid-search release and RUNNING->QUEUED interleavings. Reconnect hint coalescing; no shared wake row.
- [x] P1-18 **VERIFIED (batch 5; relay failure moves to P2 with the relay)** Worker crash after reserve commit before ack, lease expiration, relay/wake failure, Redis failure. Reconciler missing/overdue work, dead job alert; old generation no effects.
- [ ] P1-19 **BLOCKED (public deploy) — local part VERIFIED in batch 5** Run real integration repeatedly and Go race detector; independent invariant checker initial cmd; record SQL queries/results and random seeds. Deploy P1 smoke: full paid READY -> offer -> accept -> pickup -> deliver, timeout and next rider.

**Gate G-P1:** zero live duplicate/capacity/terminal-slot violations across repeated tests; exact 30s deployment and DB deadline boundary; no ghost eval cohort; all required P1 test cases verified, public endpoint updated. This is the highest-value gate. Stop and fix if any invariant fails.

## P2 — Realtime, stop-aware ETA and grounded support

**Goal:** M5/M7 with secure tracking and useful explanation.  
**Requirements:** I11/I14/I17.

- [x] P2-01 **VERIFIED locally (batch 6)**: route plan per assignment (pickup before dropoff, multi-order, completed history, route_version fence; cancellation/reassignment remove stops; capacity kept at pickup). Evidence artifacts/P2/batch-06 (TestRoutePlanETAWithTwoOrdersAndCancellation, TestSecondOrderIncludesPrecedingStops, mutation B6-M11). — Confirm baseline plan for every assignment, ordered pickup/dropoff and route_version; legal out-of-order progress rebuilds plan atomically. Test second-order ETA includes preceding stops, cancellation removes stops.
- [x] P2-02 **VERIFIED locally (batch 6)**: deterministic stop-aware ETA, stable promise, explicit UNKNOWN/STALE, predictions in `eta_predictions`; optional self-hosted OSRM Router (timeout, TTL cache, heuristic fallback, no call inside a transaction) verified against OSRM v6.0.0 on a synthetic grid only. — Deterministic ETA by stage, Haversine/road factor/config speed/dwell, stable promise/prep_due, honest stale/null and confidence; unit tests on route lengths, stage, stationarity, stop change. Separate prediction snapshots from actual outcomes.
- [x] P2-03 **VERIFIED locally (batch 6)**: atomic business write + outbox row, leased at-least-once relay, crash after publish before ack re-publishes, idempotent SSE consumer, Redis Pub/Sub notification only (TestOutboxRelayAtLeastOnceCrashAndRetry, TestOutboxConcurrentRelaysNeverDoubleLease, mutations B6-M3/B6-M12). — Outbox relay at-least-once, per-order event_seq/public_version, public events only replay; Redis pub/sub fanout, canonical snapshot, gap reconciliation, relay retry.
- [x] P2-04 **VERIFIED locally (batch 6)**: `GET /api/orders/:id/track` with JWT + ownership, snapshot, Last-Event-ID replay, heartbeats, reconcile, token-bounded lifetime, shutdown stream_end, stream caps, write deadlines, assignment privacy fence. — SSE authorization, bearer fetch streaming, snapshot/reconnect Last-Event-ID, keepalive, buffered subscribe-before-snapshot, real-time location coalescing and ETA; claim revalidation and old-assignment privacy fence.
- [x] P2-05 **VERIFIED locally (batch 6)**: TestTrack* integration suite (lifecycle, replay + duplicate publication, auth + multiple subscribers, revoked/superseded rider privacy, Redis outage, bounds + token expiry, shutdown) and slow-consumer unit test; reuses Codex `internal/verification/sse.go`. Resource bounds asserted (stream caps, zero streams after close); no load measurement claimed. — SSE tests: status replay, pub/sub loss, old rider location, unauthorized stream, token expiry, terminal, slow subscriber, Redis flush; measure bounded memory/latency.
- [x] P2-06 **VERIFIED locally (batch 6)**: read-only tools executed server-side with the authenticated principal and resolved order (cross-order 404 before any tool or model call). — Implement typed get_order/get_assignment/get_tracking/get_timeline/classify_delay tools, server-scoped principal/order, missing ID/ambiguity resolution, no mutations.
- [x] P2-07 **VERIFIED locally (batch 6)**: deterministic grounded templates (mode labelled), optional Anthropic provider (official `anthropic-sdk-go/v2` v2.26.0, strict tools, timeout, validation, fallback); tool_calls and as_of returned. No live model call was made (no API key): provider verified against a local fake Messages API only. — Support intent and factual templates; optional configured LLM tool orchestration with timeout + validation fallback; actual tool_calls/evidence and as_of in response; false premises corrected, missing data unknown.
- [x] P2-08 **VERIFIED locally (batch 6)**: `internal/domain/delay` classes from recorded evidence only; tests for injection, cross-order, false premises (accident/traffic/weather), missing evidence, provider failure (mutations B6-M8/M9/M10). Ops aggregation not built (deferred to P3-07). — Delay taxonomy with observed evidence, stage threshold vs stable promise; ops aggregation; tests for fake accident/injection/cross-order, no unsupported status, no traffic hallucination. Test no model dependency path.
- [ ] P2-09 **Local part VERIFIED (batch 6), public part BLOCKED**: local compose smoke 122/0 including the M1–M7 tracked-order section (SSE snapshot → live locations → DELIVERED, grounded support); README curl/SSE examples added. Public smoke needs P0-15. No HTML tracker built. — Public full M1–M7 smoke and README curl/SSE examples. Optional minimal HTML/CSS/JS tracker only after API solid.

**Gate G-P2:** public M1–M7 demonstrated from actor hook through delivery, live position/status/ETA, reconnect and grounded support. Real tests verify no status version regressions, wrong-rider GPS or invented status.

## P3 — Simulator, independent QA, operational evidence

**Goal:** Good-to-have G1/G2 and engineering scoring; quantify actual results, not targets.

- [x] P3-01 **VERIFIED locally (batch 7)**: Codex's simulator reused through adapters and extended with classified failure reasons, endpoint templates, async deliveries, one decision per offer with a real decline, pooled transport, drain timeout and shutdown-cancel accounting; full accounting (requested/created/paid/READY/offered/assigned/picked/delivered/cancelled/queued/failed); mutations B7-M9…M12. Evidence `artifacts/P3/batch-07/scenarios/`. — Go simulator flags seed, actor counts/capacity, duration, ping interval, accept/timeout/decline/offline %, delivery duration/bursts/geoclusters. Sign payment raw body; stable idempotency; moving riders and legal progress.
- [x] P3-02 **VERIFIED locally (batch 7)**: `docs/INVARIANT_MAP.md` maps I01–I18 to SQL, checker and behavioural tests (I12/I14/I16 non-SQL, reported PENDING, never counted as passed); checker 0 violations after all 6 scenarios and the chaos run; Codex property model in the unit suite. — Independent invariant checker all I01–I18 where queryable, cross-table pending/assignment/stop/payment checks, report zero or exact violations, no mutation. Property/reference model with seed reproduction.
- [x] P3-03 **VERIFIED locally (batch 7)**: 2 seeds × 200/200 delivered, 0 failed ops, 0 violations; Scenario A "191 failures" classified (transport-level, not reproducible; pre-fix simulator reproduced 46 `409 OFFER_EXPIRED` = simulator defect). `artifacts/P3/batch-07/scenarios/README.md`, `docs/P3_RESULTS.md`. — Baseline 100 riders/200 moving orders, eligible cohorts and completions; report all endpoints/codes and latencies.
- [x] P3-04 **VERIFIED locally (batch 7)**: B 2 seeds × 300/300 delivered; C 2 seeds: 198/200 and 200/200 live claims, 0 over capacity, 102/100 queued, 0 violations. — 100 riders/300 orders/120s with accelerated legal deliveries; verify zero double assignment/oversubscription and actual completed vs queued. Saturation without deliveries <=200 live claims; waiting backlog expected.
- [x] P3-05 **VERIFIED locally (batch 7)**: `docs/RECOVERY_MATRIX.md` (deterministic test per failure mode) + chaos run (worker restart/2× SIGKILL, Redis flush + 14 s outage, API restart): all SQL invariants pass, 300/300 assigned and picked up, 268 delivered (32 legal PICKED_UP: simulator does not retry status after the API restart), no dead job/outbox/revocation. Found and fixed: worker drain (00982ba), OSRM out-of-extract snapping (aae8bf0). `artifacts/P3/batch-07/recovery/`. — Repeat crash after commit-before-ACK, expiry lag, Redis flush, relay restart, SSE disconnect, cancelled and extra receipts. Record actual failure evidence.
- [x] P3-06 **VERIFIED locally within environment limits (batch 7)**: stepped open-loop k6 + SSE on a fresh stack; every step met its rate with 0 drops/failed checks: orders 25/s, GPS 250/s, offer polls 500/s, order reads 100/s, support 10/s, 250 SSE streams 60 s; p50/p95/p99 and resources in `docs/P3_RESULTS.md`. API DB-pool wait identified as the tail driver (tuning item). The 1k GPS/s, 1k SSE and 5k offers/s targets were **not achieved here** (a 5000/s probe hung the shared Docker VM; `artifacts/P3/batch-07/perf/aborted-5s-steps/`); no 50k/day claim. — Separate capacity experiments up to 1k GPS writes/s, 1k SSE, 5k offer reads/s if environment permits, publish actual tested resources/limits and error rates; no performance fiction.
- [x] P3-07 **VERIFIED locally (batch 7)**: Prometheus metrics on a private port (low-cardinality labels, tested), OTel tracing with only method/route/status, PromQL rules (promtool OK), `docs/OBSERVABILITY.md`, `docs/RUNBOOK.md`, ops delay aggregation (deferred from P2-08), pool size fixed from metrics evidence (6→20). — Metrics dashboard/logs/traces, runbook, alerts, health, config documentation, resource pool/timeout tuning informed by metrics.
- [ ] P3-08 **IN PROGRESS / partly BLOCKED (batch 7)**: README P3 section (observability, scenarios, perf, runbook links), simulator instructions, config, OSS/notices updated; public URL BLOCKED (P0-15). — README exact endpoints and schema examples, public URL, /docs, simulator, auth, webhook signer, diagram, known assumptions, security notes. Walkthrough script on lock order/deadline/location scaling.
- [ ] P3-09 **BLOCKED (batch 7)**: local baseline tag created after the combined regression (see progress record); CI green and public smoke need the GitHub repo and hosting (P0-02/P0-15/P0-17). — Tag verified baseline, CI all green, public smoke repeated, final coverage/evidence table aligned scoring.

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

## Codex work reconciliation (CODEX-11 … CODEX-42, reviewed in batch 6)

Sources: `artifacts/codex/batch-02/README.md`, `artifacts/codex/batch-03/README.md`, `artifacts/codex/batch-04/README.md`, and Codex's `docs/CODEX_STATUS.md` (from `codex/batch-05` @ `bfdec60`, merged into `integration/p1` in batch 6). Categories: **IMPL-LOCAL** implemented and locally verified by Codex; **INDEP** independent verification of Claude's backend; **INTEGRATED** used by the application or its test suite; **ISOLATED** standalone OSS spike, not application code; **PENDING**; **EXT-BLOCKED** externally blocked.

| Item | Work | Category | Notes |
|---|---|---|---|
| CODEX-11 | Repository/ownership audit | INDEP | |
| CODEX-12, 13 | Read-only invariant checker `cmd/invariantcheck` with population counts; pending is never proof | IMPL-LOCAL + INTEGRATED | Run in the Claude gate in batch 6 ( 0 supported violations; I12/I14/I16 pending as non-relational) |
| CODEX-14 | Seeded 2,000-sequence reference-model property test | IMPL-LOCAL + INTEGRATED | `tests/property`, runs in the unit suite. A model, not backend proof |
| CODEX-15 | Env-gated black-box race entry points | IMPL-LOCAL + INTEGRATED | `tests/blackbox` |
| CODEX-16, 21, 33, 37 | Simulator (`tests/simulator`, metrics); Scenario C accounting fix | IMPL-LOCAL + INTEGRATED (batch 7) | Reused and extended by Claude in batch 7; P3-01…P3-04 verified by Claude's own runs (`artifacts/P3/batch-07/scenarios/`). Codex's later `RecordFailure` change (`c4b8e6c`) conflicts and is pending rebase |
| CODEX-17 | k6 profiles (GPS, burst, SSE) | IMPL-LOCAL | Unchanged. P3-06 uses Claude's own `tests/load/k6/p3-perf.js` and evidence (`artifacts/P3/batch-07/perf/`) |
| CODEX-18 | Bounded SSE parser `internal/verification/sse.go` | INTEGRATED | Reused by the batch 6 SSE integration tests |
| CODEX-19 | Fault injection / recovery | INDEP (partial) | `tests/blackbox/race_harness_test.go` is a placeholder (health fan-out only). P3-05 evidence is Claude's recovery matrix + chaos run (`artifacts/P3/batch-07/recovery/`) |
| CODEX-20 | Security test review | INDEP (P0) / PENDING (SSE, support) | SSE/support security now testable: see CODEX-50/51 |
| CODEX-22, 34, 35, 36 | Independent verification of batches 4 and 5 (`integration/p1` @ `3dfc672`) | INDEP | Full race, negative control 11/11, invariants, drain-liveness test (`TestDrainLivenessWithWorkArrivingDuringDrain`, now in the suite) |
| CODEX-23 … 32 | — | not labeled | No Codex artifact names these IDs. Codex batch-03 content (backend verification, simulator A/B/C, k6, fault recovery) is covered by the rows above by topic only |
| CODEX-38 … 41 | OSRM, H3, rate-limit, observability spikes (`spikes/*`) | ISOLATED (observability: metric names reused in batch 7; wrapper not imported) | Not imported by the application. Batch 6 integrated routing with its own `internal/infrastructure/osrm` client (verified against self-hosted OSRM v6.0.0 on a synthetic grid). H3/rate/observability remain P4/P3 candidates; P4/P5 are **not** started |
| CODEX-42 | — | not labeled | No Codex artifact names this ID |
| CODEX-49 … 51 (beyond range, for context) | OSRM provider review, SSE and support verification | EVIDENCE ON `codex/batch-06` @ `c4b8e6c` (not merged; conflicts) | Waiting for Codex to verify the batch 6 commit: `artifacts/P2/batch-06/CODEX_HANDOFF.md` |
| Public repo, deployment, CI | — | EXT-BLOCKED | Needs user authorization (P0-02, P0-15, P0-16, P0-17, P1-19 public part) |

## Submission evidence matrix (fill as implemented)

| Requirement | Phase | Evidence artifact | Status |
|---|---|---|---|
| M1 exact API/auth/docs | P0–P2 | artifacts/P0/batch-01, batch-02, P1/batch-04, P2/batch-06 (every route implemented; OpenAPI 0.4.0-p2) | IN PROGRESS |
| M2 FSM/idempotency | P0/P1 | artifacts/P0/batch-02 (P0 transitions, paid gate, idempotent create incl. 100-way race); artifacts/P1/batch-04 (accept/pickup/delivery, replays, fence) | IN PROGRESS |
| M3 location & age | P1 | artifacts/P1/batch-03 (ingest, freshness split, sessions, sweeper, Redis flush/down) | IN PROGRESS (public check pending) |
| M4 concurrency/expiry | P1/P3 | artifacts/P1/batch-03 (reservation races, 30 s expiry + redispatch); artifacts/P1/batch-04 (100 accepts one offer, accept vs expiry boundary, old vs new offer, cancel/pickup/revoke races) | IN PROGRESS |
| M5 tracking ETA | P2 | artifacts/P2/batch-06 (SSE lifecycle/replay/privacy/outage tests, stop-aware ETA, local smoke M1–M7) | IN PROGRESS (local verified; public check pending) |
| M6 webhook | P0 | artifacts/P0/batch-02 (HMAC/freshness/dedup/receipts/refunds verified locally; public check pending P0-15) | IN PROGRESS |
| M7 grounded support | P2 | artifacts/P2/batch-06 (tools, delay taxonomy, false premise/injection/cross-order tests, local smoke) | IN PROGRESS (local verified; no live model call; public check pending) |
| G1 race integration | P1/P3 | artifacts/P1/batch-03, batch-04, batch-05, P3/batch-07 (race ×5, invariants, mutation control, wake/refill/reconcile, apperr race fix) | IN PROGRESS |
| G2 moving simulator | P3 | artifacts/P3/batch-07 (scenarios A/B/C ×2 seeds, chaos run, perf; docs/P3_RESULTS.md) | IN PROGRESS (local verified; public run pending) |
| Bonus flags | P4/P5 | pending | NOT STARTED |
| Live public validation | P0–P3 | pending | NOT STARTED |

**Next action:** Batch 7 (P3-01 … P3-09, local) is finished and waiting for user approval. Do not start P4/P5 before G-P3. Still awaiting authorization for the public repo (P0-02), a hosting target (P0-15/P0-16) and GitHub CI (P0-17), plus the original challenge brief. Codex should rebase `codex/batch-06` (`c4b8e6c`) onto `integration/p1` @ `558572e` and run the requested independent checks.
