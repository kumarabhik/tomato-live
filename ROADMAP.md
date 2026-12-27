# Tomato Live — Implementation Roadmap

**Baseline:** docs/design_doc_v1.1.md (frozen).  
**Status:** P0 batches 1–2 finished; P0 is implemented and verified **locally**. Batch 3 verified P1-01, P1-02 and P1-04 … P1-10 locally; Batch 4 verified P1-11 … P1-15 locally; Batch 5 verified P1-03 (reconciler), P1-16, P1-17 and P1-18 locally; P1-19 is verified locally but its public deploy smoke is BLOCKED, so gate G-P1 is **not** passed. Batch 6 verified P2-01 … P2-08 locally and the local part of P2-09; P2-09's public smoke is BLOCKED, so gate G-P2 is **not** passed. Batch 7 verified P3 locally; Batch 8 verified P4-01 … P4-03 and the local part of P4-04; Batch 9 verified P5-01 … P5-03 and the local part of P5-05 (route-aware batching behind `FEATURE_BATCHING`, off by default). P5-04 is documented future work. Public repository, public deployment and GitHub CI are **BLOCKED** pending authorization (see Progress record). No public URL exists; every benchmark is local.  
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
| Current phase | P5 (batch 9: P5-01 … P5-03 and the local part of P5-05 verified locally; P5-04 documented future work), on explicit user authorization while G-P3 stays externally blocked. P3-08/P3-09 and the public parts of P0–P2 and P4-04 remain blocked, so G-P1 … G-P5 are not passed |
| Public deployment | **Live since 2026-12-27**, evaluator profile, commit `d3c9924`: web app https://tomato-live-weld-ten.vercel.app, API https://devoted-generosity-production-e9f378e2.up.railway.app. Bounded checks only (`artifacts/release/PUBLIC/README.md`). Older rows and tickets that say "no hosting" describe the state before this date; their public parts stay open until FINAL-09 closes. |
| Final candidate | **FINAL-01 … 08 (local), 2026-12-26**, branch `release/final-candidate` from `ml/batch-01` @ `ee9c53d`: `2975d06` (FINAL-02 frontend research page), `f2fe34e` (ML-09 … 12 closure), `8034112` (FINAL-05 gate evidence, FINAL-06 docs), local annotated tag **`v1.1.0-rc1`** → `8034112`, then the evidence index commit. The application tree is identical to `f2fe34e`. No model adopted; Groq is demo-host only and off in the evaluator profile; restaurant and rider copilots and H3 forecasting deferred. Evidence: `artifacts/release/final-candidate/README.md`. **Stopped before FINAL-09/10**: nothing pushed, published or deployed; awaiting owner approval |
| Last completed batch | **Batch 9: P5 (local)**, branch `p5-batch-09` from `integration/p1` @ `de90fcf`. Commits: `6502231` (Codex batch-6 evidence preserved), `751abaa` and `ec5a6e0` (planner, VROOM adapter, dispatch integration, migration 0009), `0f0f0e3` (P4 hardening, D39), `ba0cbc7` (LaDe experiment, not integrated), `5e28a2c` (offline benchmark), `cabb3e1` (docs, D38), `372587f`, `47f2269` (negative-control gap tests), plus the evidence commit. Evidence: `artifacts/P5/batch-09/README.md`; research audit `docs/RESEARCH_REFERENCES.md`; Codex handoff `artifacts/P5/batch-09/CODEX_HANDOFF.md`; checklist `docs/SUBMISSION_CHECKLIST.md`. |
| Frontend F1 | **Frontend batch F1 (local)**, branch `frontend/f1` from `integration/p1` @ `e84ec41` (backend unchanged). Optional web app in `frontend/`: auth, customer journey, demo payment, live tracking. Evidence: `artifacts/frontend/F1/README.md`; coverage `FRONTEND_COVERAGE.md`; guide `FRONTEND_README.md`. Approved and merged into `integration/p1` (`3eaea4c`, fast-forwarded to `5148e0a` in F2-01). |
| Frontend F2 | **Frontend batch F2 (local)**, branch `frontend/f2` from `integration/p1` @ `5148e0a`. Backend: role-scoped read APIs (ADR D40), signed request-bound page cursors and strict query parsing (D42). Frontend: kitchen, rider and operations workspaces, H3 surge, support chat, observability (D41). Deployment packaging prepared, not deployed (D42). Evidence: `artifacts/frontend/F2/README.md`. Approved; merged into `integration/p1` (`2679d2a`). |
| Frontend F3 | **Frontend batch F3 (local)**, branch `frontend/f3` from `integration/p1` @ `2679d2a`, with Codex's F1/F2 verification branches merged first. Backend: one addition, off by default: the owner-only server-signed mock payment route `POST /api/demo/orders/{id}/pay` (`DEMO_PAYMENTS`, requires `EVAL_MODE`; ADR D43). Frontend: public `/showcase` (12-step guided journey, live feature scenarios, labelled engineering evidence, research and OSS); evaluator and bonus demo compose profiles; visual and accessibility QA; full regression in both flag profiles; security review and secret scans; rollback procedure. Evidence: `artifacts/frontend/F3/README.md`. **Stopped after F3; waiting for owner approval.** Deployment, publication, LaDe ML and FoodMatch changes not started. |
| Batch 8 | **Batch 8: P4-01 to P4-04 (local)**, branch `p4-batch-08` (`b9b5f2e` implementation, `493ddc6` docs/harness, plus the evidence commit), merged into `integration/p1` as `d475c9a`; `codex/batch-07` @ `c801621` merged after it as `063b3df` (no overlap). Combined regression in `artifacts/P4/batch-08/combined/`. Evidence: `artifacts/P4/batch-08/README.md`; ADRs D35/D36; Codex handoff `artifacts/P4/batch-08/CODEX_HANDOFF.md`. |
| Batch 7 | **Batch 7: P3-01 to P3-09 (local)**, branch `p3-batch-07` (code `7cf92bb`, `00982ba`, `aae8bf0`, `5361ee1`, `7779e2e`; docs/evidence `a435797`, `e3ba103`), merged into `integration/p1` as `558572e`. Evidence: `artifacts/P3/batch-07/README.md`; results `docs/P3_RESULTS.md`; Codex handoff `artifacts/P3/batch-07/CODEX_HANDOFF.md`. `codex/batch-06` @ `c4b8e6c` NOT merged (conflicts in Codex-owned simulator files) |
| Batch 5 | **Batch 5: checkpoint + P1-16 to P1-19 + P1-03 reconciler**, local branch `p1-batch-05` (code `5ef227d`, `e19a6b8`); integration branch `integration/p1` merges it with `codex/batch-02` @ `0af01c9` and the Kiro evidence. Evidence: `artifacts/P1/batch-05/README.md`. |
| Batch 4 | **P1-11 to P1-15**, local branch `p1-batch-04` (based on `p1-batch-03` @ `f5f2ba1`). Evidence: `artifacts/P1/batch-04/README.md`. Reuse decisions: `docs/OSS_INTEGRATION_MATRIX.md`. |
| Batch 3 | P1-01 to P1-10, code commit `c054f32` on `p1-batch-03`. Evidence: `artifacts/P1/batch-03/README.md`. |
| Previous batch | Batch 2: P0-11 to P0-17 (status **BLOCKED**: P0-15/P0-16 need an authorized hosting target and P0-17's "CI green" needs the GitHub repo; every executed check passed) |
| Code commit verified by the gate | Batch 8: `a9d5328` on `p4-batch-08` (gate); `integration/p1` @ `063b3df` (with `codex/batch-07`) passed the combined regression (vet, unit, host integration, full race 0 races, smoke 122/0, invariants 0). Batch 7: `7779e2e` on `p3-batch-07` (full gate); `integration/p1` @ `558572e` has the identical tree (combined regression in `artifacts/P3/batch-07/combined/`). Batch 6: `38032e1` + `0ac627b` |
| Verified | P0-01, P0-03 … P0-14; P1-01 … P1-18 (batches 3–5); P2-01 … P2-08 and the local part of P2-09 (batch 6); P3-01 … P3-07 locally (batch 7); P4-01 … P4-03 and the local part of P4-04 (batch 8) |
| In progress | — |
| Blocked | **P0-02** public GitHub repo (needs brief unlock + explicit authorization; no license chosen). **P0-15** public deployment (no hosting authorized). **P0-16** public smoke (needs P0-15). **P0-17** "CI green" (workflow never run on GitHub). **P1-19**, **P2-09** and **P4-04** public parts (need P0-15). **P3-08** public URL in README (needs P0-15). **P3-09** CI green + public smoke (needs P0-02/P0-15/P0-17); a local tag only. |
| Remaining in P0 | Only the externally blocked parts of P0-02, P0-15, P0-16, P0-17. |
| Remaining in P1 | Only the public part of P1-19 (deploy + public smoke), then gate G-P1. Codex independently verified batch 5 (`codex/batch-05`, `docs/CODEX_STATUS.md`). |
| Remaining in P2 | The public part of P2-09, then gate G-P2. Codex batch-06 verification evidence exists at `codex/batch-06` @ `c4b8e6c` but is not merged (simulator conflict). The optional HTML tracker was built after batch 8 (`/track`, ADR D37); public URL blocked like the rest. |
| Evidence | `artifacts/P4/batch-08/` (batch 8); `artifacts/P3/batch-07/` (batch 7); `artifacts/P2/batch-06/` (batch 6); `artifacts/P1/batch-05/` (batch 5); `artifacts/P1/batch-04/` (batch 4); `artifacts/P1/batch-03/` (batch 3); `artifacts/P0/batch-02/`; batch 1 in `artifacts/P0/batch-01/` |
| Latest results (batch 9) | gofmt/vet/build clean; `go mod verify` ok; unit 38 packages ok; host integration 39 packages ok (with real VROOM); full race (container) 39 packages, 339 tests, 0 races; P5/P4-hardening ×5 under race 130/130, 0 races; negative control 11/11 (first run 9/11: one real gap closed with a new test, one equivalent mutant retargeted); compose DB `[9]`; dev smoke flags off 124/0; invariants 84 checks 0; isolated flags-on smoke (rate limit + surge + batching with real VROOM) 124/0 plus a live batching demo 18/0 with a VROOM proposal APPLIED; Redocly 0 errors / 6 warnings; secret scan 0 hits. VROOM vs exact: 200 problems, 0 disagreements. Offline benchmark: batching −11…−15% mean click-to-door with slack, neutral or worse under saturation. Rate-limit fallback fresh-burst defect fixed (5/20 → 0/20); bcrypt bounded |
| Batch 8 results | gofmt/vet clean; `go mod verify` ok; unit 35 packages ok; host integration 35 packages ok; full race (container) 35 packages, 0 races; P4 tests ×5 under race, 0 races; negative control 17/17 (one gap found and closed); Redocly 0 errors / 5 warnings; compose DB `[8]`; dev smoke flags off 122/0; isolated smoke flags on 122/0 with live 429 and admin heatmap; invariants 0 everywhere; A/B 10 runs, 0 violations, 0 × 429 on evaluator-like load; surge trades +88…108 m pickup distance for a −0.16…−0.19 Gini, with no consistent wait change; rate limiting adds ~90 ms to location p50 under scenario B; real OTel spans and Prometheus P4 series; secret scan clean |
| Batch 7 results | gofmt/vet clean; `go mod verify` ok; unit 30 packages ok; host integration 31 packages ok; full race (container) 31 packages, 241 tests, 0 races (4 env-gated skips); concurrency ×5 under race 290/290 (58 tests) + 55 subtests, 0 races (after fixing a real apperr data race and a test-fixture connection leak found by the first run); migrations fresh/idempotent/advisory/edit-detect + upgrades from batch 1–5 schemas, compose DB `[1..7]`; compose smoke 122/0 (P0+P1+P2 M1–M7); P0 38 + P1 43 invariant checks 0 violations; negative control batch 7 15/15 and batch 6 12/12; Redocly 0 errors / 5 warnings; secret scan clean (eval webhook secret allowlisted); scenarios A/B/C ×2 seeds 0 failed ops / 0 violations; chaos run all SQL invariants pass; perf every step at target rate (orders 25/s, GPS 250/s, offers 500/s, reads 100/s, support 10/s, 250 SSE); real OSRM Monaco test pass after fix |
| Batch 6 results | gofmt/vet clean; `go mod verify` ok; unit 27 packages ok; host integration (with real OSRM v6.0.0) ok; concurrency ×5 under race 270/270 (54 tests), 0 races; mutation negative control 12/12 (after fixing 2 test gaps); migrations fresh `[1..7]`, upgrades from the batch 1–5 schemas and real compose DB `[7]`; compose smoke 122/0 including P2 M1–M7; P0/P1 invariant SQL 0 violations and the Codex checker 0 supported violations on API traffic; Redocly 0 errors / 5 warnings; full race in `combined/` |
| Batch 5 results | gofmt/vet clean; unit ok; race (container) 166 tests + 32 subtests pass, 0 data races; concurrency ×5 under race 220/220 (44 tests), 0 races; mutation negative control 11/11; invariant-SQL negative controls 9/9, 11/11, 4/4; migrations fresh `[1..6]`, upgrades from batch 1–4 schemas and real compose DB `[6]`; compose smoke 97/97; P0 38/0 and P1 43/0 invariants on API traffic (every wake final); Redocly 0 errors / 5 warnings |
| Batch 4 results | gofmt/vet clean; unit ok; race (container) 147 tests + 21 subtests pass, 0 data races; concurrency ×5 under race 155/155 (31 tests), 0 races; mutation negative control 9/9; invariant-SQL negative controls 9/9 and 11/11; migrations fresh `[1..5]`, upgrades from batch 1/2/3 schemas and real compose DB `[5]`; compose smoke 97/97 (real 30 s expiry, accept, pickup, delivery, decline); P0 38/0 and P1 38/0 invariants on API traffic with accepts/deliveries/declines; Redocly 0 errors / 5 warnings |
| Batch 3 results | gofmt/vet clean; unit ok; host integration ok; race (container) 129 tests + 21 subtests pass, 0 data races; P0+P1 concurrency ×5 under race 115/115, 0 races; mutation negative control 9/9 detected; invariant-SQL negative control 9/9; migrations fresh `[1 2 3 4]`, upgrades `[3 4]`/`[4]` and real compose DB `[4]`; compose smoke 74/74 (offer expired at 31 s); P0 invariants 38/0 and P1 invariants 24/0 on API-driven traffic (188 offers); Redocly 0 errors / 5 warnings |
| Batch 2 results | gofmt clean; vet clean; unit 45/45; unit+integration 91/91 (+13 subtests); race (linux/amd64 container) 91/91, 0 data races; concurrency/refund suites ×5 under race 75/75, 0 data races; migrations fresh `[1 2 3]` and existing-DB upgrade `[3]` then `[]`; Redocly 0 errors / 5 warnings; local compose smoke 52/52; prod-shaped TLS rehearsal smoke 52/52; invariant SQL 38 checks / 0 violations on 307 API-created orders, 365 payment events, 161 refunds (negative control detects 8/8 planted violations); batch-1 regression 50/50 tests still pass |
| Carried forward to P1 (from batch 2; resolved in batch 3 where noted) | READY dispatch wired in P1-04 (resolved); cancellation releases live claims and ends stops; delivery releases the exact claim (resolved in batch 4, P1-13); `dispatch_jobs` (0003) is the shared queue P1 extends (offer_id FK added with offers in P1-01). Worker has no health endpoint yet (process liveness only). The original challenge brief is not in the workspace (recorded in docs/EVAL_COMPATIBILITY.md §5; requested from the user). |
| Local dev facts | Docker Desktop must be running. The Windows host cgo toolchain fails `go test -race`, so run race suites in `golang:1.26.3-bookworm` on network `tomato_default` (command in `artifacts/P0/batch-02/README.md`). Windows curl is schannel: TLS rehearsal uses a curlrc with `cacert` + `ssl-no-revoke`. |
| Release R1 | **Release Preparation R1 (local)**, branch `release/r1` from `integration/p1` @ `bac07a9`, with `codex/batch-11` merged (`68f815d`). RC tag `v1.0.0-rc1` (local). Evidence: `artifacts/release/R1/README.md`. **Stopped after R1; waiting for owner approval.** No deployment or publication. |
| Release R2 | **Release Preparation R2 (local)**. `integration/p1` fast-forwarded `bac07a9` → `6697d7f` (`v1.0.0-rc1`) with owner approval, after checking ancestry and a clean tree. Branch `release/r2` from `de5ac6a`; R2 candidate tag `v1.0.0-rc2` (local; SHA in `artifacts/release/R2/README.md`). One evidence-driven backend change: D44, webhook hex case. Codex was unavailable, so every R2 check is Claude-executed. Evidence: `artifacts/release/R2/README.md`. **Stopped after R2; waiting for owner approval.** No deployment or publication. |
| Publication prep | **Publication Preparation (local)**. R2 approved; `integration/p1` fast-forwarded `6697d7f` → `0f4f342` (`v1.0.0-rc2`) with owner approval, after checking ancestry and a clean tree; `release/r2` @ `b95b50b` preserved. Branch `release/publication` from `b95b50b`. Source maps disabled (build plus Caddy). Publication-scope secret scan clean. Email/path sanitization and MIT licence proposed, not applied. Exact deployment runbook. Claude-executed; Codex unavailable. Evidence: `artifacts/release/PUB/README.md`. **Stopped; waiting for the owner's decisions** (`artifacts/release/PUB/OWNER_CHECKLIST.md`). |
| Next recommended batch | (2026-12-25: the LaDe ML phase is DEFERRED until the public submission is ready.) After the owner decides `OWNER_CHECKLIST.md` items 1–6: apply the approved sanitization (P1, E1 or E2) and licence, fast-forward `integration/p1`, tag the release, create `tomato-live` and push (`sanitization-proposal.md` §3). Then, when authorized, hosting and DNS and the public checks (`docs/DEPLOY_RUNBOOK.md`). The isolated LaDe ML batch only when separately approved. |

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
- [ ] P2-09 **Local part VERIFIED (batch 6), public part BLOCKED**: local compose smoke 122/0 including the M1–M7 tracked-order section (SSE snapshot → live locations → DELIVERED, grounded support); README curl/SSE examples added. Public smoke needs P0-15. Minimal HTML/CSS/JS tracker built after batch 8 at the user's request (`/track`, ADR D37, branch `web-tracker`, evidence `artifacts/P2/tracker/`): JS unit 10/10, real-stack e2e 28/28, smoke 124/124; browser rendering not automated. — Public full M1–M7 smoke and README curl/SSE examples. Optional minimal HTML/CSS/JS tracker only after API solid.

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

- [x] P4-01 **VERIFIED locally (batch 8)**: `FEATURE_RATE_LIMIT` (default off). Distributed GCRA via redis_rate v10.0.1, imported unmodified (ADR D35 refines the design's "token bucket"). Budgets are per actor and endpoint category; only login, eval hook and webhook are per IP (the TCP peer). `429 RATE_LIMITED` carries `Retry-After`. Bounded LRU fallback (x/time/rate) with idle sweep and a 3-failure breaker; the fallback is not a global limit. Tests: unit, transport and real-Redis integration (two instances under 200-way concurrency admitted exactly the burst; outage and recovery; shared evaluator IP 0 × 429; abuser isolated), race 0. Flags-on smoke 122/122; live 429 (15 × 200, 45 × 429). Evidence `artifacts/P4/batch-08/`. Public demonstration BLOCKED (P0-15). — FEATURE_RATE_LIMIT token buckets by actor/category, generous eval IP ceiling, bounded Redis fallback, 429 Retry-After. Test actor isolation, shared IP load, ping/poll budgets and stress.
- [x] P4-02 **VERIFIED locally (batch 8)**: `FEATURE_SURGE_HEATMAP` (default off). h3-go v4.6.0 (pure Go) with the Codex spike aggregation moved to `internal/domain/surge`. Demand is waiting READY+PAID orders with no live claim; supply is free slots of dispatchable riders (exclusions counted). Zones are (cohort scope, cell), resolution configurable (default 8). EWMA smoothing with hysteresis, decay and a zone bound; zero supply flagged. One worker per tick via Redis NX. `GET /api/admin/surge` is admin-only. Metrics `tomato_surge_*`. Real-DB integration covers exclusions, cohort isolation, a second worker and saturation. Public demonstration BLOCKED (P0-15). — H3 resolution8 zone demand/free slots aggregation with smoothing, freshness/cohort filtering, heatmap/admin JSON; FEATURE_SURGE default off baseline.
- [x] P4-03 **VERIFIED locally (batch 8)**: `FEATURE_SURGE` (default off). Bounded score in equivalent metres: load, zone pressure, idle bonus. 1500 m window, untried riders before tried, 90 s age guard back to nearest, degrades to nearest on any failure; no price or payment changes. PostgreSQL reservation unchanged. Off means strict nearest with byte-identical evidence (unit and integration). A/B on identical seeds (`artifacts/P4/batch-08/ab/`): fairness improves (Gini −0.16…−0.19, assignments to already-loaded riders −55…66%) at +88…108 m mean pickup distance; no consistent wait or throughput change; saturation identical. — Optional bounded surge score/idle fairness and order age guard; baseline nearest preserved; no pricing changes. A/B same seeds, wait tails and distance/fairness metrics.
- [ ] P4-04 **Local part VERIFIED (batch 8), public part BLOCKED (P0-15)**: each flag tested off and on, separately and together.
  - Smoke 122/122: flags off on the dev stack; flags on, isolated.
  - A/B suite with surge off/on and rate limit off/on: 10 runs, 0 invariant violations, 0 × 429 on evaluator-like load.
  - Redis outage and recovery, two instances and two workers, shared evaluator IP, fresh vs stale riders, geographic boundaries, saturation, cohort isolation, starvation guard.
  - Negative control 17/17 (after closing one gap); P4 concurrency ×5 under race 0 races.
  - Real OTel spans (48 × 429, admin heatmap) and Prometheus series in `artifacts/P4/batch-08/observability/`.
  - Public demonstration needs hosting. — Public demonstrated rate-limit and surge separately with flags and evidence; rerun baseline tests flags off.

**Gate G-P4:** working bonuses independently toggled, no M regression or evaluator rate limit accidental block.

## P5 — Batching and optional backlog matching (time permitting)

- [x] P5-01 (VERIFIED locally, batch 9: `internal/domain/batch`, ADR D38) Go pure route planner enumerate precedence-feasible two-order permutations, constraints/detour/promise and deterministic tie. Unit fixtures.
- [x] P5-02 (VERIFIED locally, batch 9, with an evidence-driven deviation: a `route_version` fence instead of locking other orders, ADR D38) Versioned proposed route on B offer, sorted order locks, accept plan revalidation/recompute outside transaction, atomic plan+claim; fallback and deadline.
- [x] P5-03 (VERIFIED locally, batch 9: `FEATURE_BATCHING`, `tests/integration/batching_test.go`, offline seeded benchmark `artifacts/P5/batch-09/benchmark/`; no live A/B claim, because the HTTP simulator uses a fixed delivery time) Feature flag, route race/cancel/pickup tests, A/B seeded distance/ETA/promise/wait metrics. Do not claim savings without measured comparison.
- [ ] P5-04 (NOT IMPLEMENTED: benchmark-only, windowed arm in batch 9; documented future work in `docs/RESEARCH_REFERENCES.md`) OPTIONAL backlog-only Hungarian slot duplication for additive costs, dummy unmatched age penalty, bounded time, independent revalidation, route interactions not silently treated independent.
- [ ] P5-05 (local part VERIFIED, batch 9: flags-on smoke with a live VROOM proposal APPLIED, all race/invariant suites rerun; public demonstration BLOCKED with the deployment) Demonstrate bonus live and rerun all race/invariant tests. If no measurable gain, remove/disable optimizer without disturbing baseline. Defer ML/C#/Rust/C++.

**Gate G-P5:** only verified bonus claims; known unsupported scenarios disclosed.

## Frontend (optional web app; backend frozen except for agreed fixes)

The frontend is optional: the evaluator uses the backend on its own. It never weakens backend authorization. Evidence lives under `artifacts/frontend/<batch>/`.

### F1 — foundation, customer journey, live tracking (local)

- [x] F1-01 (VERIFIED) Repository and API audit. Gaps recorded in `FRONTEND_COVERAGE.md`: no catalogue, no order lists, no route geometry, no self-signup, no runtime flag API.
- [x] F1-02 (VERIFIED) Vite + React (JavaScript) app in `frontend/`, pinned dependencies, license allowlist check, same-origin proxy.
- [x] F1-03 (VERIFIED) Original design system: tokens, light/dark, Inter/Fraunces, licensed photography.
- [x] F1-04 (VERIFIED) Responsive shell, role navigation, account sheet (1440/1024/390 captures, no horizontal overflow).
- [x] F1-05 (VERIFIED) Real admin login, evaluator demo access with real tokens, sessionStorage sessions, expiry and 401 recovery, guards.
- [x] F1-06 (VERIFIED) Labelled demo catalogue bound to real restaurant actors; search and filters.
- [x] F1-07 (VERIFIED) Basket and checkout in integer cents; one idempotency key per logical checkout, reused on retry (E2E with a dropped response).
- [x] F1-08 (VERIFIED) Order details, operator-side demo payment signer (secret never in the browser; PAID only from the backend), cancel and refund, history from this browser.
- [x] F1-09 (VERIFIED) MapLibre map with OpenFreeMap tiles, kitchen/drop-off/rider markers, illustrative straight line, text fallback.
- [x] F1-10 (VERIFIED) Authenticated fetch-stream SSE: snapshot, monotone versions, `Last-Event-ID`, bounded backoff, offline pause/resume, real API restart survived, terminal handling, assignment fencing, estimated/rough/stale ETA.
- [x] F1-11 (VERIFIED) Vitest unit/component suite plus a Playwright suite against an isolated real backend (`tomato-fe`, flags off).
- [x] F1-12 (VERIFIED locally) Visual QA captures inspected and fixed; docs; commit. Not deployed.

### F2 — role workspaces, read APIs, operations, support (local)

- [x] F2-01 (VERIFIED) Integration checkpoint: F1 reviewed, combined regression passed, `integration/p1` fast-forwarded to `5148e0a` (F1 + codex/batch-09). Codex verified F1 independently (CODEX-106).
- [x] F2-02 (VERIFIED) Minimal backend read APIs (ADR D40): `GET /api/orders` per role, `/api/riders/{id}/overview` and `/route`, `/api/admin/riders`, `/overview`, `/metrics`; migration 0010 (indexes only). After Codex review (CODEX-100..105), signed request-bound cursors and strict query encoding (D42). Evaluator routes unchanged.
- [x] F2-03 (VERIFIED) Restaurant workspace: lanes, search, prep timers, payment state, server-limited actions (never PICKED_UP), detail sheet, history; tablet and desktop.
- [x] F2-04 (VERIFIED) Rider offers, mobile first: presence, slots, server deadlines, accept/decline/expiry, reconciliation.
- [x] F2-05 (VERIFIED) Rider route: stops, pickup and delivery, capacity kept after pickup and freed on delivery, two-order batching, geometry labelled by source (OSRM road route or illustrative).
- [x] F2-06 (VERIFIED) Location: session epochs and seq, recovery, labelled simulation sending real authorized pings, honest device-GPS wording.
- [x] F2-07 (VERIFIED) Admin control tower: map layers, KPIs, exceptions, orders and riders tables, real data only.
- [x] F2-08 (VERIFIED) H3 surge view on `/api/admin/surge`, batching and engine read-out, honest flags-off state, no toggles.
- [x] F2-09 (VERIFIED) Grounded support chat with mode labels (AI / fallback / rules), evidence and reported tool calls only.
- [x] F2-10 (VERIFIED) Observability through `/api/admin/metrics` only; live values never mixed with benchmarks.
- [x] F2-11 (VERIFIED) Tests: vitest, Go unit, race and integration on real PostgreSQL/Redis/OSRM/VROOM, and Playwright in both flag profiles (single-order and batching journeys, access control), secret scan, local Caddy packaging check.
- [x] F2-12 (VERIFIED locally) Visual QA at 1440/1024/390 in light and dark for both profiles; docs; deployment prerequisites prepared. Not deployed.

### F3 — showcase, demo payment, packaging, regression, security (local)

- [x] F3-01 (VERIFIED) Integration checkpoint: `frontend/f3` from `integration/p1` @ `2679d2a`. Merged `codex/frontend-f1-verification` @ `8880b63` (`c5af622`) and `codex/frontend-f2-verification` @ `091821d` (`97efa10`); each merge adds only Codex's own reports. No Codex-owned file was edited. `integration/p1` stays the stable baseline until the candidate passes.
- [x] F3-02 (VERIFIED) Coverage audit and minimal fixes:
  - the payment fallback happens only on 404;
  - sign-out happens only when the rejected token is the current session's;
  - a custom token source for tracking (the showcase follows the customer's order with the customer's token);
  - the delivered-order rider note;
  - the stale coverage observation about order listing.

  No evaluator contract changed.
- [x] F3-03 (VERIFIED) Guided journey, twelve server-confirmed steps:
  1. order;
  2. mock payment;
  3. kitchen accepts;
  4. READY;
  5. asynchronous offer;
  6. rider accepts within the database deadline;
  7. labelled simulator moves the rider on the customer's map;
  8. ETA over SSE;
  9. pickup;
  10. delivery;
  11. capacity released;
  12. DELIVERED.

  Real JWTs per demo account and "Open workspace" for each actor. Browser test in both profiles, with an independent API re-read.
- [x] F3-04 (VERIFIED) Scenarios on the real API, one at a time, with bounded request counts:
  - idempotency, payment replay, offer expiry then the next eligible rider;
  - full capacity, retention after pickup, and the two-order route plan with planner labels from `plan.*` (FIFO, exact or VROOM, VROOM fallback labelled);
  - rate limits, SSE reconnect, grounded support, H3 heatmap and surge.
- [x] F3-05 (VERIFIED) Engineering evidence page: charts, tables, chaos timeline and architecture, each item labelled by evidence class with its source. Spot-checked against `docs/P3_RESULTS.md`. 50 000 orders/day shown only as a projection.
- [x] F3-06 (VERIFIED) Research and OSS page: software that runs (license and flag), frontend libraries, adapted ideas and references kept separate. FoodMatch results attributed to the authors; LaDe research only; no new training.
- [x] F3-07 (VERIFIED) Demo payment design (ADR D43): owner-only route in the server's name, stored amount, fixed event id, unchanged webhook path. Absent unless `DEMO_PAYMENTS` and `EVAL_MODE`. Integration test plus negative control; Codex handoff written.
- [x] F3-08 (VERIFIED locally) Packaging:
  - evaluator profile (`compose.prod.yaml`, no optional flag);
  - bonus overlay (`compose.demo.yaml`, optional `--profile vroom`);
  - Caddy route precedence rechecked with the showcase and demo-payment routes.

  Not deployed.
- [x] F3-09 (VERIFIED) Visual and accessibility QA at 1440, 1024 and 390 px: no overflow on showcase pages or workspaces (390 px defects found and fixed), keyboard operation, compressed JPEG captures in `artifacts/frontend/F3/screens/`.
- [x] F3-10 (VERIFIED) Full regression:
  - Go unit and vet;
  - host integration with real VROOM;
  - full race and integration: 0 races;
  - vitest 104/104; build; licenses;
  - Playwright flags-off 19/19 and flags-on 19/19 (attempt 1 found a real rate-limit scenario defect; fixed in `e590b96`, both profiles rerun);
  - Caddy check 5/5.
- [x] F3-11 (VERIFIED) Security review and secret scans (files, bundle, reports, screenshots, every blob on every ref): no real credential. Blockers and the rollback and recovery procedure are in `docs/SUBMISSION_CHECKLIST.md`.
- [x] F3-12 (VERIFIED) Documentation and evidence: `artifacts/frontend/F3/`; ADR D43; coverage; READMEs; deployment; checklist; OSS matrix; research references; notices.

**Waiting for approval:** public repository, deployment and publication; LaDe ML; any FoodMatch change. None of these has started.

## Release Preparation R1 (local; no deployment)

Branch `release/r1` from `integration/p1` @ `bac07a9`. Evidence: `artifacts/release/R1/` (index: `artifacts/release/R1/README.md`).

- [x] R1-01 (VERIFIED) Codex coordination and RC baseline. `codex/batch-11` @ `05eb23d` merged as `68f815d`: adds only Codex's files, no overlap, no overwrite. RC baseline: `release/r1` and the local tag `v1.0.0-rc1` (SHA in the evidence index). `integration/p1` is unchanged until approval.
- [x] R1-02 (VERIFIED, with a recorded limitation) Challenge compliance: M1–M7, G1, G2 and the bonuses are mapped to code, tests and R1 evidence. The fixed contract (routes, hook, offers shape, order fields, webhook signature) was verified through Caddy. **The original brief is absent;** this is documented and requested, and nothing was invented (`compliance.md`).
- [x] R1-03 (VERIFIED) Demo payment security review (D43). Every check passes; no defect; no code change. Rate limit kept on with `DEMO_PAYMENTS`. Live check in profile B (`demo-payment-review.md`, `gate/15`). Codex independent live run requested (`CODEX_HANDOFF.md`).
- [x] R1-04 (VERIFIED) Dependencies and licences. `go mod tidy` fixed the indirect annotations (redis_rate, h3-go, x/time) with no version change; `go mod verify` OK. 50 modules in the release binary and 62 frontend runtime packages audited. **The project licence is an owner decision** (`dependencies.md`).
- [x] R1-05 (VERIFIED) Two profiles, A (evaluator) and B (full demo), in `docs/RELEASE_PROFILES.md`. The demo overlay gained optional `osrm`/`metrics` profiles, `FEATURE_SURGE` on by default, and pass-throughs for routing, Prometheus and the solver timeout. Both profiles were rehearsed with the release image.
- [x] R1-06 (VERIFIED as a document; nothing deployed) Provider-neutral procedure in `docs/DEPLOYMENT.md`: platform requirements, owner actions O1–O10, profiles A and B, secrets, backup/restore, rollback, verification.
- [x] R1-07 (VERIFIED locally) Final local release gate (`gate/`):
  - static checks, unit (40), image, Redocly (0 errors);
  - host integration (4 load-timing failures; isolated rerun 12/12);
  - full race: 41 packages, 370 PASS, 0 races;
  - concurrency ×5: 455/455, 0 races;
  - real OSRM/VROOM: 6 PASS;
  - profile A and B production-style rehearsals through Caddy TLS: smoke 122 + 1 explained each, SSE reconnect 15/15, bonus live 17/17, batching demo 18/18, invariants 0;
  - vitest 104/104, build, licences;
  - Playwright flags-off 19/19 and flags-on 19/19;
  - Caddy check 5/5;
  - secret scans clean.
  No product defect found.
- [x] R1-08 (VERIFIED) FoodMatch review: no demonstrated advantage, so nothing adopted. An optional, non-integrated offline proposal is written (`foodmatch-review.md`).
- [x] R1-09 (VERIFIED) README finalized for an external evaluator; `docs/WALKTHROUGH.md` answers the ten questions.
- [x] R1-10 (VERIFIED) ROADMAP, `docs/SUBMISSION_CHECKLIST.md` (RC rows, deployment blockers), evidence index `artifacts/release/R1/README.md`, final report.

**Stop after R1 and wait for approval.** No deployment, publication, LaDe training, FoodMatch integration or backend expansion has started.

## Release Preparation R2 (local; no deployment)

`integration/p1` fast-forwarded to `6697d7f` (`v1.0.0-rc1`). Branch `release/r2` from `de5ac6a`. Evidence: `artifacts/release/R2/` (index: `artifacts/release/R2/README.md`). **Codex was unavailable: every R2 result is Claude-executed. No new independent verification is claimed. Earlier Codex results are preserved unchanged.**

- [x] R2-01 (VERIFIED locally) Exact compliance audit against the original brief (`compliance.md`):
  - every route, method, header, body, response shape and role checked live with the brief's literal payloads (`gate/07`, 73/73);
  - **one incompatibility fixed: D44**, the webhook signature accepting hex digits in either case. Shown failing on rc1 (`gate/16`); regression test and negative control in `gate/01`;
  - the rest are documented interpretations, not defects.
- [x] R2-02 (VERIFIED) `integration/p1` fast-forwarded `bac07a9` → `6697d7f` (valid ancestry, clean worktree, no divergence). `v1.0.0-rc1` preserved. No Codex branch or worktree touched. Final integrated revision: `6697d7f`. The R2 candidate awaits approval for the next fast-forward.
- [x] R2-03 (VERIFIED locally; Claude-executed, not independent) The remaining Codex handoff items:
  - demo payment route, 31/31 (`gate/21`);
  - authenticated SSE reconnect through Caddy, 15/15 (`gate/08`);
  - SSE token expiry, 7/7 (`gate/11`; stream ends at `exp` + the 30 s verifier leeway, and the reconnect is 401);
  - authenticated support through Caddy in both profiles (`gate/09`, `gate/22`) and from the browser (Playwright, `gate/24`/`25`);
  - dependency annotations, plus Codex spikes still compiling (`gate/04`);
  - both overlays validated and run (`gate/05`, `gate/17`);
  - SQL checkers and `cmd/invariantcheck` with 0 violations on profile A, profile B and a restored backup (`gate/13`, `23`, `15`).
- [x] R2-04 (VERIFIED locally for the deterministic and fallback paths; **no live LLM call**) M7 audit:
  - tool calls and evidence on every answer;
  - live suite 51/51 deterministic and 52/52 with the provider unreachable (all `deterministic_fallback`);
  - the prepared provider configuration is passed through compose (`SUPPORT_MODEL`, `SUPPORT_TIMEOUT_MS`).

  No authorized key, so no live provider tool-calling test.
- [x] R2-05 (VERIFIED locally) Backup and recovery on disposable stacks (`gate/15`, `gate/16`):
  - `pg_dump -Fc`, then restore into a new container, volume and network;
  - every row count matched;
  - invariants 0 on the restored copy;
  - `migrate` found nothing pending;
  - application rollback r2 → r1 → r2 at migration level 10, with smoke, conformance and invariants clean.
- [x] R2-06 (VERIFIED as a document; nothing deployed) `docs/DEPLOYMENT.md`:
  - Linux VM bootstrap and firewall;
  - profiles A and B (the evaluator profile needs no optional solver);
  - mock-payment isolation;
  - AI provider settings;
  - monitoring;
  - backup schedule and rehearsed restore;
  - restart and rollback;
  - owner actions O1–O11.
- [x] R2-07 (VERIFIED as a review; nothing pushed) `publication-readiness.md`:
  - size 74 MiB (screenshots 62 MiB);
  - notices complete;
  - secret scans clean (`gate/28`);
  - CI reviewed.

  Owner decisions: repository name, licence, author email in history, hosting.
- [x] R2-08 (VERIFIED locally) Release gate for R2 changes:
  - static checks and unit (40 packages);
  - targeted integration, 16 PASS (`gate/26`);
  - race on the changed packages (`gate/27`);
  - image `tomato:r2`;
  - both profiles live;
  - Playwright both profiles (`gate/24`, `25`).

  The R1 full race, concurrency ×5 and real-engine runs are reused for unchanged code. Timing-sensitive tests and skips are listed in `artifacts/release/R2/README.md`.
- [x] R2-09 (VERIFIED) Research decisions recorded (`research-decisions.md`): keep the production dispatch, FoodMatch not adopted (Codex research preserved); the LaDe plan kept for an isolated batch, nothing implemented or trained.
- [x] R2-10 (VERIFIED) README, ROADMAP, `docs/SUBMISSION_CHECKLIST.md`, `docs/DEPLOYMENT.md`, `docs/WALKTHROUGH.md` updated; evidence under `artifacts/release/R2/`.

**Stop after R2 and wait for approval.** No deployment, publication, ML batch or further backend change has started.

## Publication Preparation (local; nothing published or deployed)

Evidence: `artifacts/release/PUB/README.md`. Every check is Claude-executed; none is independently verified. The R2 regression was not repeated: the backend is unchanged except for one new test.

- [x] PUB-00 (VERIFIED) Baseline: `integration/p1` fast-forwarded to `v1.0.0-rc2` (`0f4f342`) after an ancestry and clean-tree check; `release/r2` @ `b95b50b` (one later evidence-index commit) preserved; `release/publication` created from it. No history rewritten, no branch deleted.
- [x] PUB-01 (VERIFIED) No real secret in the publication scope. All 109 commits, 2,069 blobs and the commit messages were checked against 25 exact values from 10 local secret files (0 hits) and 11 key shapes; only the known fixtures and placeholders match (`gate/06`, with R2 `gate/28`).
- [x] PUB-02 (VERIFIED) Identities and paths found:
  - the owner's institutional email as author, committer and tagger on every commit and 3 tags;
  - no personal email in file contents;
  - 242 local home-directory paths in 27 evidence files (`gate/06`).
- [x] PUB-03 (VERIFIED as rehearsals; proposal not applied) Non-destructive sanitization (`sanitization-proposal.md`):
  - forward path redaction, rehearsed on an export (`gate/08`);
  - an email rewrite only in a separate publication clone, rehearsed (`gate/09`; it found and fixed the tagger-email and backup-ref traps);
  - the original repository and every agent branch stay untouched.
- [x] PUB-04 (VERIFIED) Repository name `tomato-live` proposed and written into the procedure, checklist and deployment docs.
- [x] PUB-05 (VERIFIED; proposal) MIT licence text and scope note (`LICENSE.MIT.proposed`). Dependency audit (`gate/07`): 50 Go modules and 62 frontend runtime packages, all permissive. The Unsplash photos are excluded.
- [x] PUB-06 (VERIFIED) Engineering evidence and screenshots kept; no history rewrite for storage.
- [x] PUB-07 (VERIFIED) Public production source maps disabled:
  - `build.sourcemap: false`;
  - Caddy answers `*.map` with 404;
  - a unit guard with a negative control (`gate/01`);
  - build and vitest 105/105 (`gate/02`);
  - Caddy deploy check 6/6 (`gate/03`);
  - Caddy rule probe: old 200, new 404 (`gate/04`).
- [x] PUB-08 (VERIFIED locally) `docs/DEPLOY_RUNBOOK.md`: exact commands for both profiles. Its env steps were extracted and rendered against the real compose files (`gate/11`); the containerized web build was checked (`gate/10`). Not run on a real host.
- [x] PUB-09 (VERIFIED locally) Secure AI provider configuration:
  - the key lives in a separate mode-600 `deploy/ai.env`;
  - a dedicated key with a spend limit;
  - live use recommended on the rate-limited demo host;
  - data sent to the provider listed;
  - new test: the key never appears in errors (`gate/05`).

  No live provider call was made (no authorized key).
- [x] PUB-10 (VERIFIED) Owner checklist with only the decisions that need authorization (`OWNER_CHECKLIST.md`).

**Stop after publication preparation.** No publication, deployment, paid infrastructure, history rewrite or ML batch has started.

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
| CODEX-38 … 41 | OSRM, H3, rate-limit, observability spikes (`spikes/*`) | ISOLATED (observability: metric names reused in batch 7; wrapper not imported) | Not imported by the application. Batch 6 integrated routing with its own `internal/infrastructure/osrm` client (verified against self-hosted OSRM v6.0.0 on a synthetic grid). Rate-limit and H3 spike code was moved into the application in batch 8 (P4). `spikes/vroom/batch07` stays isolated; batch 9 wrote its own `internal/infrastructure/vroom` client following that spike's v1.15.0 findings |
| CODEX-42 | — | not labeled | No Codex artifact names this ID |
| CODEX-49 … 51 (beyond range, for context) | OSRM provider review, SSE and support verification | EVIDENCE ON `codex/batch-06` @ `c4b8e6c` (not merged; conflicts) | Waiting for Codex to verify the batch 6 commit: `artifacts/P2/batch-06/CODEX_HANDOFF.md` |
| Public repo, deployment, CI | — | EXT-BLOCKED | Needs user authorization (P0-02, P0-15, P0-16, P0-17, P1-19 public part) |

## Submission evidence matrix (fill as implemented)

| Requirement | Phase | Evidence artifact | Status |
|---|---|---|---|
| M1 exact API/auth/docs | P0–P2 | artifacts/P0/batch-01, batch-02, P1/batch-04, P2/batch-06; R1 `artifacts/release/R1/compliance.md`, gate/07 | VERIFIED locally (public pending) |
| M2 FSM/idempotency | P0/P1 | artifacts/P0/batch-02 (P0 transitions, paid gate, idempotent create incl. 100-way race); artifacts/P1/batch-04 (accept/pickup/delivery, replays, fence) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| M3 location & age | P1 | artifacts/P1/batch-03 (ingest, freshness split, sessions, sweeper, Redis flush/down) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| M4 concurrency/expiry | P1/P3 | artifacts/P1/batch-03 (reservation races, 30 s expiry + redispatch); artifacts/P1/batch-04 (100 accepts one offer, accept vs expiry boundary, old vs new offer, cancel/pickup/revoke races) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| M5 tracking ETA | P2 | artifacts/P2/batch-06 (SSE lifecycle/replay/privacy/outage tests, stop-aware ETA, local smoke M1–M7) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| M6 webhook | P0 | artifacts/P0/batch-02 (HMAC/freshness/dedup/receipts/refunds verified locally; public check pending P0-15) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| M7 grounded support | P2 | artifacts/P2/batch-06 (tools, delay taxonomy, false premise/injection/cross-order tests, local smoke) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| G1 race integration | P1/P3 | artifacts/P1/batch-03, batch-04, batch-05, P3/batch-07 (race ×5, invariants, mutation control, wake/refill/reconcile, apperr race fix) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| G2 moving simulator | P3 | artifacts/P3/batch-07 (scenarios A/B/C ×2 seeds, chaos run, perf; docs/P3_RESULTS.md) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| Bonus flags | P4/P5 | artifacts/P4/batch-08 (rate limit, surge A/B, flags-on smoke); artifacts/P5/batch-09 (batching, VROOM, flags-on smoke with live batching, offline benchmark) | VERIFIED locally at R1 (`artifacts/release/R1/`); public check pending |
| Live public validation | P0–P3 | pending | NOT STARTED |

**Next action:** Batch 9 (P5, local) is finished and waiting for user approval. Codex: verify P5 (CODEX-82) at the integration commit in `artifacts/P5/batch-09/combined/README.md`. `codex/batch-06`'s evidence is preserved, but its simulator change is superseded and must not be merged blindly. Still awaiting authorization for the public repo (P0-02), a hosting target (P0-15/P0-16) and GitHub CI (P0-17), plus the original challenge brief. Then follow `docs/SUBMISSION_CHECKLIST.md`.

---

## AI, Copilot, ML and Final phases (planning only; nothing implemented)

**Planned 2026-12-25** on branch `plan/ai-ml-final`, created from `release/publication` @ `3285b02`. That is the latest baseline: it contains `v1.0.0-rc2` (`0f4f342`), `release/r2` @ `b95b50b` and the publication preparation. This section is append-only: no earlier status above it was changed. **Every ticket below is NOT STARTED.** No code, configuration, model or dataset was touched while planning. Codex is unavailable, so no independent verification is claimed for these phases.

Groq here means **GroqCloud**, not xAI Grok. The owner will supply detailed implementation specifications one batch at a time (Groq API, function calling, FDNET, M2G4RTP, LaDe preprocessing, residual quantile regression). Where this plan and a later spec differ, the spec wins, unless it conflicts with AGENTS.md or the frozen design.

### Phase AI — Groq-powered assistance

- [x] AI-01 (VERIFIED) Audit the existing support architecture and identify reusable provider interfaces. Audit table in `artifacts/ai/batch-01/README.md`. Groq plugs into `support.Provider` and `ProviderRequest.Exec` with no second service or tool registry; the Anthropic adapter is untouched.
- [x] AI-02 (VERIFIED locally) Add GroqCloud provider configuration and secure server-side credential handling.
  - `SUPPORT_PROVIDER=groq`, a separate secret `GROQ_API_KEY`, and a provider-default `SUPPORT_MODEL` (`openai/gpt-oss-20b`; `openai/gpt-oss-120b` configurable);
  - the existing `SUPPORT_TIMEOUT_MS` reused; the key in `deploy/ai.env`;
  - keys reach only the `api` container (the worker gets `none`);
  - evaluator default still `none`;
  - PUB-08/09 re-checked (gate 07). ADR D45.
- [x] AI-03 (VERIFIED locally, fake endpoint only) Implement the bounded Groq HTTP adapter using the existing support provider port.
  - `internal/infrastructure/groq`: `net/http` + `encoding/json`, no new module;
  - fixed host, redirects refused;
  - one deadline across rounds; 1024 completion tokens; response cap; no retry.
- [x] AI-04 (VERIFIED locally, fake endpoint only) Implement and verify local function calling using the existing authorized tools.
  - assistant `tool_calls` preserved and results matched by `tool_call_id`;
  - strict empty-object arguments; allowlist; at most 3 tool rounds plus `respond` and 5 tool calls;
  - every failure maps to the existing fallback classes;
  - negative control 17/17. **No live GroqCloud call** (no authorized key).
- [x] AI-05 (VERIFIED locally, fake provider) Verify grounded answers, evidence selection, ownership and invariant I14.
  - 11 `TestI14*` behavioural tests PASS (×5, race ×3), including revalidation when payment or assignment changes during the call;
  - 0 PostgreSQL connections held while waiting for the provider;
  - 4 grounding defects fixed (evidence source, payment/refund statement, pending-refund premise, server claim merge test);
  - mutation 15/15.
- [x] AI-06 (VERIFIED locally, fake GroqCloud on a real PG/Redis stack) Integrate genuine Groq-backed customer support while preserving the evaluator contract.
  - ten questions through `POST /api/support/ask`; no new endpoint; OpenAPI unchanged;
  - intent gaps fixed (refund status, where is my rider, mark-as-delivered, "is delivered");
  - `unverifiable_claims` is never null.
- [x] AI-07 (VERIFIED locally, fake provider) Verify timeout, rate-limit, provider outage and deterministic fallback behaviour.
  - 14 failure modes fall back with the correct reason and metric deltas, and no retry;
  - one 8 s budget across rounds; tool budget boundary checked; client cancellation propagates;
  - a slow provider does not block order creation, payment, location, dispatch or SSE.
- [x] AI-08 (VERIFIED locally, fake provider) Verify security, prompt injection, credential redaction and cross-user isolation.
  - adversarial and embedded injections; unauthorized and cross-cohort callers never reach the provider;
  - 19 outbound bodies free of credentials, PII typed into questions, ids and coordinates;
  - free-text timeline reasons and question PII removed before the model (D46). Residual: free-form names and addresses typed into a question.
- [x] AI-09 (VERIFIED locally) Connect Groq provider status and evidence-backed responses to the existing UI.
  - server-derived labels (GroqCloud / Anthropic / rules / fallback / unavailable); a fallback is never labelled as the provider;
  - suggested questions; evidence without reasoning; showcase and research pages name GroqCloud;
  - vitest 113/113, build OK, Playwright 9/9.
- [x] AI-10 (local gate VERIFIED; **live GroqCloud demonstration VERIFIED, bounded**. Clean 12-question evaluation at `07ca2d1` (application code = `265526e`), `openai/gpt-oss-120b`, one immutable configuration: **11 of 12** validated provider answers. The one failure was a stage-2 `tool_use_failed` that fell back correctly. Zero unsupported claims, zero disclosure, all categories covered; ops copilot 2 of 2 live. Limitations: n = 12 on synthetic data, so no reliability claim; `SUPPORT_PROVIDER=none` stays the default and the evaluator setting. Evidence: `artifacts/ai/final-verification/eval12/README.md`, `artifacts/ai/final-verification/README.md`) Run integration and regression tests, optionally perform an authorized live Groq call, document evidence and complete the local gate.
  - Gate: `artifacts/ai/batch-02/gate/`. Live: `artifacts/copilot/batch-01/ai10-live/README.md` (batch 1, 16 requests) and `artifacts/ai/reliability/README.md` (reliability batch, 8 requests; 24 of 25 authorized used in total).
  - Root cause (D49): every live failure (4 of 4) was GroqCloud rejecting the model's malformed respond-turn tool name (400 `tool_use_failed`, Harmony markup in the name) at the turn after a tool result. None was arguments, sequencing, claims, free text, token exhaustion, timeout or grounding.
  - The Groq adapter now uses two stages: evidence tools with `required`, then `respond` forced by name. That is exactly two requests per question. Fake-provider and integration tests are green.
  - Live after the change: `gpt-oss-20b` 0 of 1 (the same `tool_use_failed` at stage 2); `gpt-oss-120b` 3 of 3 validated provider answers, including the real frontend's "GroqCloud-assisted answer" label and the rider-pickup and refund questions. The sample is tiny, so this is no statistical reliability claim.
  - Not re-run live under the new protocol: "why is my order late", false premise, and the operations copilot (budget). These are covered by fake-provider tests.
  - Free-text names and addresses: gated by D47 (narrows exposure; not a guarantee). Keep `SUPPORT_PROVIDER=none` for real customers until the owner decides.
  - Final verification (2026-12-25, 29 of 30 authorized requests):
    - 120b became the default (`b979a05`).
    - The pre-D49 prompt wording caused 3 of 3 why-late `tool_use_failed` failures. It was fixed in `265526e`, with 2 of 2 why-late questions afterwards.
    - Remaining: a full 12-question sample on `265526e`, and a frontend label re-check (last verified live in the reliability batch).

### Phase COPILOT — role-specific AI assistance

- [x] COPILOT-01 (VERIFIED: audit, D48) Audit the existing restaurant, rider and operations read models for reusable tools.
- [ ] COPILOT-02 (**DEFERRED**, optional; not implemented, 2026-12-26) Restaurant AI assistant using existing authorized kitchen data.
- [ ] COPILOT-03 (**DEFERRED**, optional; not implemented, 2026-12-26) Rider AI assistant using existing assignments, route, capacity and presence data.
- [ ] COPILOT-04 (VERIFIED locally with a fake provider and with provider `none`; not exercised against live GroqCloud) Operations AI copilot using existing dispatch evidence, Prometheus and H3 data.
  - `internal/application/opscopilot`, `POST /api/admin/copilot/ask`, `FEATURE_OPS_COPILOT` (default off); six fixed read-only tools; grounded facts with source and time; unknowns; advisory recommendations (D48).
- [ ] COPILOT-05 (operations copilot part VERIFIED locally; restaurant and rider parts NOT STARTED) Enforce read-only role-specific tools and cohort isolation.
  - admin only (customer, rider, restaurant 403 before any read or provider call); cohort filter isolates on real PostgreSQL; strict body; no SQL, PromQL, URL or write tools; no identifiers or coordinates in tool views; bounded windows and sizes; single time budget; fallback; 404 in evaluator mode.
- [ ] COPILOT-06 (PARTIAL: operations control tower only) Extend the existing React support components across all role workspaces.
- [ ] COPILOT-07 (PARTIAL: operations panel with suggested questions, labels, metrics and advisory states; no showcase step yet) Extend the existing showcase with genuine AI-backed functionality.
- [ ] COPILOT-08 (**DEFERRED** with COPILOT-02/03; the operations copilot's journey, security boundaries and fallback were verified in copilot batch 01 and live in AI-10) Verify all applicable role journeys, security boundaries and fallback behaviour.

### Phase ML — LaDe research experiment

**DEFERRED (owner decision, 2026-12-25)** until the public submission is ready (batch 0: public repository, deployment and public smoke). The tickets below are kept unchanged; none has started. The owner approved resuming ML-01…04 once the Groq demonstration gate passes. That gate was not met as specified in the final verification (`artifacts/ai/final-verification/`), so ML was not resumed then. **RESUMED (owner authorization, 2026-12-25)**: ML-01…04 were authorized independently of the Groq result, and executed in ML batch 01 (`artifacts/ml/batch-01/README.md`). ML-05…08 were executed in ML batch 02 (`artifacts/ml/batch-02/BENCHMARK.md`; protocol frozen at `174969f` before any result). ML-09 and later are NOT STARTED.

- [x] ML-01 (VERIFIED, research only) Reproduce and investigate the earlier LaDe experiment and its tail-error regression.
  - The batch-9 script re-run is identical to the committed output.
  - Tail cause: the L1 loss fits the median of a right-skewed residual (median −31 min), which gives bias and under-prediction. An L2 diagnostic restores the tail (p95 270.7, against 297 for L1).
  - Long jobs are poorly explained by the features, and test durations drift longer.
- [x] ML-02 (VERIFIED) Verify research dataset permissions, provenance and cached dataset availability.
  - Hugging Face `Cainiao-AI/LaDe` @ `be2cec0`, `delivery_jl.csv`, sha256 `12e2cf46…6e73`, identical to batch 9.
  - The card says Apache-2.0, for research use. The code repository has no license, so no code was used.
  - The data is kept outside the repository and never redistributed.
- [x] ML-03 (VERIFIED) Construct leakage-free chronological training snapshots.
  - `scripts/research/lade_prep.py`: accept-time features only; day-level split train 0513–0810 / valid 0811–0904 / test 0905–1028 (= the batch-9 test rows).
  - History guard. 10/10 leakage and preprocessing tests pass.
- [x] ML-04 (VERIFIED) Establish matched historical SPEED, median and route-aware baselines.
  - Same 7,309 test rows for every model. MAE / p95: global median 106.9 / 318.0; SPEED 97.8 / 325.1; B1 103.9 / 290.2; route-aware 105.2 / 284.6; previous R2 92.7 / 297.1.
  - The bar for ML-05+ is tail and bias, not only MAE.
- [x] ML-05 (DONE, research only; evidence `artifacts/ml/batch-02/`) Train direct LightGBM ETA regression.
  - L2, L1 and Huber, with early stopping on validation.
  - The L1/median objective increased under-prediction as predicted: benchmark bias −14.1, against +14.2 for L2. L2 over-predicts cross-city (Yantai +32.1).
- [x] ML-06 (DONE, research only) Train residual LightGBM ETA correction.
  - Mean, median and Huber residuals, each on ROUTE, SPEED and B1. The ML-01 mean-residual trial was reproduced in the new harness.
  - Selection on validation chose direct Huber over every residual variant.
- [x] ML-07 (DONE; quantile gate FAIL) Train and calibrate P50/P90 quantile residual models.
  - Calibrated P90 coverage: 0.898 on the benchmark, 0.887 on Yantai. Raw crossing rate 1.35%.
  - Fails on long-delivery coverage (0.33 / 0.53) and, on Yantai, on width.
- [x] ML-08 (DONE; point gate FAIL on the benchmark, PASS on Yantai; **no model adopted**) Evaluate accuracy, tail errors, calibration, subgroup performance and latency.
  - The Jilin benchmark was previously examined, so it is exploratory. The Yantai holdout was untouched and scored once.
  - Direct Huber vs SPEED: MAE −0.8% on the benchmark (gate needs ≥ 5%), −6.8% on Yantai. RMSE, p90 and p95 are better on both.
  - Long deliveries and single-task orders remain weak. The October shift is unexplained by the features.
  - No transfer to food delivery is claimed.
- [ ] ML-09 (**DEFERRED**, owner decision 2026-12-26) FDNET-inspired route-conditioned and M2G4RTP-inspired spatial features. Revisit only with target-domain data and another fresh holdout (Yantai is now spent). See `artifacts/ml/RESEARCH_CLOSURE.md`.
- [x] ML-10 (**NOT ADOPTED**; owner accepted 2026-12-26) No production model integration. The selected model failed the frozen Jilin MAE gate and the quantile gate failed; the deterministic ETA stays.
- [x] ML-11 (**NOT APPLICABLE**: no model adopted) No inference path to verify. Deterministic ETA, OSRM routing and route-aware planning are unchanged, and no model metrics were added.
- [x] ML-12 (DONE) Research documentation finalized: `artifacts/ml/RESEARCH_CLOSURE.md`, `artifacts/ml/batch-02/BENCHMARK.md`, `MODEL_CARD.md`.

Constraints for this phase:
- LaDe-only results cannot establish food-delivery production accuracy.
- An adopted research model must stay optional or shadow-only until target-domain validation exists.
- It must not be enabled by default in evaluator mode.

### Phase FINAL — conditional integration and release

- [x] FINAL-01 (VERIFIED, 2026-12-26) Grounded Groq assistance retained unchanged: support and ops copilot answer only from the server's read-only tools (deterministic ETA, order and assignment state). No experimental LaDe prediction reaches the service: `cmd/` and `internal/` contain no LaDe, LightGBM or ONNX reference. Evidence: `artifacts/release/final-candidate/README.md`.
- [x] FINAL-02 (VERIFIED, 2026-12-26, `2975d06`) Evidence and research pages separate the production deterministic ETA, published LaDe research, Tomato Live offline experiments and rejected models, using recorded numbers only. No ML prediction is displayed. vitest 120/120.
- [ ] FINAL-03 (**DEFERRED**, owner decision 2026-12-26) H3 demand forecasting. Not started; no target-domain demand data.
- [x] FINAL-04 (VERIFIED, 2026-12-26) Existing support, ETA, dispatch, worker and SSE series present on the private :9090 metrics port in both release profiles (gate files 11 and 17). The Groq provider is bounded by the 8 s timeout and the two-stage protocol (D49). No model metric exists and none was added, because no model runs.
- [x] FINAL-05 (VERIFIED, 2026-12-26) Combined regression on the application tree of `f2fe34e` (no merge needed: every release, AI and ML branch is an ancestor; `codex/batch-06` and `infra/codex-simulator` stay unmerged, D50). Static/unit, full race + integration in a container (430 passed, 0 failures, 0 races, 10 env-gated external-engine/probe skips listed), concurrency ×5 (280 passed), Redocly, both release profiles live (brief 68/68, support 51/51, batching 18/18, bonus 17/17, demo payments 31/31, invariants PASS; smoke 122/123 with the known SPA-fallback check), Playwright flags off 22/22 and flags on 22/22, secret scan 0 real credentials. Evidence: `artifacts/release/final-candidate/gate/`.
- [x] FINAL-06 (DONE, 2026-12-26) README, ROADMAP, DECISIONS (D50), WALKTHROUGH, RESEARCH_REFERENCES, SUBMISSION_CHECKLIST and DEPLOY_RUNBOOK updated with actual results and non-claims. Restaurant and rider copilots are marked deferred.
- [x] FINAL-07 (DONE locally, 2026-12-26) Local annotated tag `v1.1.0-rc1` → `8034112` on `release/final-candidate`. Existing tags `p3-local-baseline`, `v1.0.0-rc1`, `v1.0.0-rc2` unchanged; `integration/p1` not moved. Evaluator profile unchanged (`EVAL_MODE=true`, flags off, `SUPPORT_PROVIDER=none`); no restricted data or model weights in the tree.
- [x] FINAL-08 (DONE locally, 2026-12-26) Publication scan of `v1.1.0-rc1` (gate 21): 0 of 16 local secret values in any blob or commit message, 0 provider keys, no LaDe raw data or weights; private-path set identical to `release/publication` (PUB-03 pending); author email domain unchanged (owner item). Bundle: 0 secrets, 0 source maps, licences ok (gate 22). `OWNER_CHECKLIST.md` preserved.
- [ ] FINAL-09 (**IN PROGRESS: published, CI green, deployed; closing items open**, 2026-12-27) Public repository https://github.com/kumarabhik/tomato-live: `main` and tag `v1.1.0` → `a7d5938` (MIT, Abhishek Kumar; forward path redaction `79ab726`; history not rewritten). GitHub Actions run 51955039776 on `a7d5938`: backend and frontend jobs success. Deployment feasibility on Vercel Hobby assessed in `docs/VERCEL_DEPLOYMENT.md` (owner decisions V1–V4 pending). **Deployed 2026-12-27** at `d3c9924` (CI run 52131899788 success): web app https://tomato-live-weld-ten.vercel.app, API https://devoted-generosity-production-e9f378e2.up.railway.app. Bounded public checks: lifecycle 38/38 on Railway and 37/38 through Vercel (delayed SSE burst tail on one reconnect), SSE open 165 s through Vercel, browser 12/12 and 10/10. Still open: operator login, SQL invariants on the live database, the full public contract smoke. Evidence: `artifacts/release/PUBLIC/README.md`, `artifacts/release/FINAL-09/`.
- [ ] FINAL-10 (NOT STARTED; waits for owner approval) Final submission evidence and walkthrough preparation.

### Existing components to reuse (checked at `3285b02` while planning)

| Need | Existing component | Planned reuse |
|---|---|---|
| Provider seam | `internal/application/support/support.go`: `Provider` interface (`Name`, `Run(ProviderRequest) ProviderResult`), failure classes `MALFORMED_OUTPUT` / `REFUSED` / `UNSUPPORTED_TOOL`, `fallback_reason`, `ModeProvider` / deterministic fallback, per-call timeout, revalidation and claim merging | The Groq adapter implements the same interface. The service, fallback, evidence and claim validation stay unchanged (AI-03, AI-07) |
| Reference adapter | `internal/infrastructure/anthropic/provider.go` (tool mapping, constrained output, error classification) plus `provider_test.go` (fake API; the key never appears in errors, PUB-09) | A template for `internal/infrastructure/groq` and its fake-server tests. The Anthropic adapter stays as it is |
| Authorized tools | Five read-only tools bound to the resolved order (`ToolSpecs`: get_order, get_assignment, get_tracking, get_timeline, classify_delay); ownership through `resolve(principal, order)`; `bundle.exec` rejects unknown tools | Groq function calling uses these tools unchanged (AI-04, AI-05). No new tool may write |
| Wiring and config | `cmd/tomato/main.go` composition root (`SUPPORT_PROVIDER` switch); `internal/config/config.go` (`SUPPORT_PROVIDER` = `none`/`anthropic`, `SUPPORT_MODEL`, `SUPPORT_TIMEOUT_MS`, key required when enabled) | Add `groq` and a separate Groq key variable. The default stays `none` (AI-02) |
| Deployment of secrets | `docs/DEPLOY_RUNBOOK.md` (mode-600 `deploy/ai.env`, dedicated key with spend limit, data sent to the provider listed), prod and demo compose pass-throughs | Extend for the Groq key; re-render and re-check as in PUB-08 and PUB-09 (AI-02, AI-10) |
| Support UI | `frontend/src/features/support/SupportChat.jsx` (`MODE` labels for provider, fallback and rules answers, with provider and model names, tool calls and evidence) | Shows a Groq answer without structural change; extend it for provider status (AI-09) and role workspaces (COPILOT-06) |
| Role read models | `internal/application/readmodel` (role-scoped `GET /api/orders`, `GET /api/riders/{id}/overview`, `GET /api/riders/{id}/route`, `GET /api/admin/{riders,overview,metrics}`, signed cursors, D40/D42) | Source data for restaurant, rider and operations copilot tools (COPILOT-01 … 04) |
| Ops evidence | `internal/infrastructure/promquery` (bounded Prometheus queries), H3 surge (`internal/application/surge`, `GET /api/admin/surge`, `FEATURE_SURGE`), dispatch timeline and delay taxonomy (`delay_summary.go`) | Operations copilot tools; they must report "unavailable" when a flag or Prometheus is off (COPILOT-04) |
| Frontend workspaces | `KitchenPage.jsx`, `RiderPage.jsx`, `ControlTowerPage.jsx` / `OpsOrdersPage.jsx` / `SurgePage.jsx`, public `/showcase` (D43) | COPILOT-06 and 07; FINAL-02 |
| ETA authority | `internal/domain/eta` (stop-aware `live.go`, `promise.go`), `eta_predictions` table (migration 0007, predicted vs actual), route_version fence (D38) | The baseline and fence for ML-04 and ML-10/11. The deterministic ETA stays authoritative |
| Earlier LaDe work | `scripts/research/lade_residual_eta.py` (seed 20261223), `artifacts/P5/batch-09/ml/` (provenance: HF `Cainiao-AI/LaDe` rev `be2cec0`, `delivery/delivery_jl.csv` sha256 `12e2cf46…6e73`; R2 improved MAE and median but worsened p90 and p95), `docs/RESEARCH_REFERENCES.md` rows 11–12 | ML-01 reproduces it; ML-02 re-verifies provenance |
| Release tooling | `artifacts/release/PUB/` (secret-scan method, path redaction tool, email rewrite rehearsal), `docs/SUBMISSION_CHECKLIST.md`, `docs/DEPLOY_RUNBOOK.md` | FINAL-07 … 09 repeat these on the final candidate |

### Dependencies and potential conflicts

1. **Publication comes first, as its own track.** The rc2 plus publication-prep baseline can be published and deployed as soon as the owner decides `artifacts/release/PUB/OWNER_CHECKLIST.md` items 1–10. That must not wait for AI, COPILOT or ML. FINAL-07 … 09 then ship a later candidate on top, if one exists.
2. **Owner checklist item 11 names a generic provider.** A live Groq call needs a new, explicit owner approval: a dedicated GroqCloud key with a spend or rate limit, and consent to send customer questions and order facts to GroqCloud. Without it, AI-10's live call is skipped and recorded as such. Fake-server tests remain the evidence.
3. **Config validation accepts only `none` and `anthropic`.** AI-02 changes `config.go`, its tests, both compose pass-throughs and the runbook. PUB-08 and PUB-09 must be re-checked for the new variable. Evaluator profile A keeps `SUPPORT_PROVIDER=none`.
4. **Adapter dependency choice.** GroqCloud exposes an OpenAI-compatible Chat Completions API with tools. AI-01 decides between plain `net/http` (no new module) and a pinned SDK. Under the reuse-first rule, the choice and the licence check go into `docs/OSS_INTEGRATION_MATRIX.md`, and any new module into THIRD_PARTY_NOTICES.
5. **Model IDs and rate limits are external facts.** Groq model availability and free-tier limits change. AI-02 and AI-07 take them from the owner's spec and from configuration, never hard-coded. HTTP 429 and `retry-after` must never extend the request past `SUPPORT_TIMEOUT_MS`.
6. **The support route allows only customer and admin.** Restaurant and rider copilots need new, flag-gated routes, off in eval. `POST /api/support/ask`, its shape and every evaluator route stay unchanged. The OpenAPI route test and Redocly must cover the new routes.
7. **Cohort isolation and data minimization (COPILOT-05).** A rider must never see another rider's or customer's private data; the kitchen sees only its restaurant. Tool outputs sent to Groq must be minimized, as in the SSE privacy rules.
8. **Surge and Prometheus are optional.** They are off in profile A, so the operations copilot must degrade explicitly, never invent values.
9. **The LaDe dataset is not cached locally.** No `delivery_jl.csv` was found in the Hugging Face cache or under `Downloads` (depth 7). ML-02 must re-download pinned revision `be2cec0` and verify the sha256, which needs network access. The data is never committed.
10. **Unlicensed LaDe code.** `wenhaomin/LaDe` has no licence (RESEARCH_REFERENCES row 11). FDNET- and M2G4RTP-inspired features must be implemented from the papers only, with no code copied. Codex's `../_codex12_lade` copy belongs to another agent and is not touched.
11. **ML runtime.** LightGBM 4.7.0 and scikit-learn 1.9.0 import on the host (Python 3.11). The Go service has no LightGBM runtime. ML-10 therefore means a dependency-free export, such as a residual or quantile lookup table or a reviewed pure-Go tree evaluator, behind a flag that is off in eval and shadow-only. It is fenced on assignment and `route_version` (D38) and writes to `eta_predictions`. If it needs a migration, the next free number is `0011`.
12. **CPU contention.** Training must not run during A/B, perf or Playwright runs. The Docker Desktop VM (6 CPU) is shared with other stacks.
13. **Branch and tag discipline.** This branch carries the publication commits. Merging it into `integration/p1` needs owner decision 5 (fast-forward) first. FINAL-07 creates a new tag (proposed `v1.1.0-rc1`) and never moves `v1.0.0-rc1`, `v1.0.0-rc2` or `p3-local-baseline`.
14. **Codex unavailable.** Every result in these phases is Claude-executed and labelled that way. Codex worktrees and branches are not touched.

### Proposed batches and timeboxes (two remaining days; each batch needs explicit approval)

| Order | Batch | Tickets | Timebox (agent time) | Exit criterion |
|---|---|---|---|---|
| 0 | **Publication and deployment track** (not part of these phases) | `OWNER_CHECKLIST.md` 1–10, `docs/DEPLOY_RUNBOOK.md` | 2–3 h after the owner's decisions, plus hosting and DNS lead time | Public repo, CI, live evaluator URL and public smoke, all on the verified rc2 line |
| 1 | AI-A | AI-01 … AI-04 | 3 h | Groq adapter behind the existing port; fake-server tool-calling tests green; profile A unchanged |
| 2 | AI-B | AI-05 … AI-10 | 3–4 h | Grounding, fallback, security and UI verified; live call only with an approved key |
| 3 | ML-A (DEFERRED until the public submission is ready) | ML-01 … ML-04 | 3 h | Reproduced baseline, provenance verified, leakage-free splits, matched baselines |
| 4 | ML-B (DEFERRED) | ML-05 … ML-08 | 3–4 h (CPU-bound; nothing else running) | Direct, residual and quantile models evaluated on tail, calibration and subgroups |
| 5 | ML-C (DEFERRED) | ML-10 … ML-12 (ML-09 only if time permits) | 2–3 h | Adoption decision with model card; integration only if the gates pass, and then shadow-only |
| 6 | COPILOT-A | COPILOT-01 … 05 | 3–4 h | Role tools read-only and isolated; flag off in eval |
| 7 | COPILOT-B | COPILOT-06 … 08 | 3 h | Role journeys and fallback verified in the UI |
| 8 | FINAL-A | FINAL-01 … 06 (FINAL-03 optional) | 3 h | Combined regression green; docs updated |
| 9 | FINAL-B | FINAL-07 … 10 | 2–3 h plus deploy time | Final candidate tagged, rescanned, deployed and smoked publicly (authorized) |

The full plan is about 27–33 agent hours. That exceeds two days once gating and owner turnarounds are counted. **Cut order if time runs short**, each marked DEFERRED with the reason rather than weakened:
1. FINAL-03
2. ML-09
3. COPILOT-07, then COPILOT-02/03/06 (keep COPILOT-04 for operations if any copilot ships)
4. ML-10/11 (keep the offline result and the model card; no integration)
5. FINAL-01/02

Never cut batch 0, AI-07/AI-08, FINAL-05 or FINAL-08 for a feature that ships.

### Execution rules

- This roadmap does not authorize implementing all phases at once. Execute only the next explicitly approved batch.
- Each implementation batch reports:
  - the selected ticket IDs;
  - specific completion criteria;
  - the actual verification commands;
  - actual results and failures;
  - evidence paths;
  - commit hashes;
  - known limitations.
- Never mark a ticket VERIFIED without evidence.
- Do not:
  - rewrite the existing architecture;
  - replace verified components unnecessarily;
  - modify another agent's worktree;
  - rewrite Git history;
  - delete data volumes;
  - publish or deploy without authorization;
  - invent benchmark results;
  - claim independent Codex verification (Codex is currently unavailable).
- Publication and deployment remain the highest submission priorities. Optional AI and ML work must not delay the working public submission; if necessary, mark optional tickets DEFERRED.
- Keep the verified release candidate (`v1.0.0-rc2`, plus the publication-prep commits on `release/publication`) available for immediate deployment while experimenting. AI and ML work happens on separate branches.
- Every publication decision that still needs owner approval stays explicitly documented in `artifacts/release/PUB/OWNER_CHECKLIST.md`. New ones added by these phases are the GroqCloud key, the data-sharing consent and the release choice in FINAL-07.

#### AI batch 1 record (AI-01 … AI-04; local; Claude-executed)

- **Branch:** `ai/batch-01` from `plan/ai-ml-final` @ `f31a2e6`. `release/publication` @ `3285b02`, `v1.0.0-rc1` and `v1.0.0-rc2` are unchanged.
- **Commits:**
  - `38c89f0`: adapter, config, wiring, tests, compose, docs, D45;
  - `f5aef94`: negative-control test fix; **the gated SHA**;
  - `0cf5e2b`: worker key isolation; the Go tree is identical to `f5aef94`;
  - the evidence commit.
- **Reused unchanged:**
  - `support.Provider` and `ProviderRequest.Exec`, and the five argument-free `ToolSpecs`;
  - server-side order binding and authorization, grounding templates, revalidation, enum validation, fallback classes;
  - the HTTP response contract;
  - the Anthropic adapter, as a pattern only.
- **New dependencies:** none.
- **Files changed:**
  - `internal/infrastructure/groq/{provider.go,provider_test.go,service_test.go}`;
  - `internal/config/{config.go,config_test.go}`, `cmd/tomato/main.go`;
  - `deploy/compose.prod.yaml`, `deploy/prod.env.example`;
  - `docs/DEPLOY_RUNBOOK.md`, `docs/DEPLOYMENT.md`, `docs/RELEASE_PROFILES.md`, `docs/OSS_INTEGRATION_MATRIX.md`, `docs/DECISIONS.md` (D45), `README.md`;
  - `artifacts/ai/batch-01/`.
- **Results** (`artifacts/ai/batch-01/gate/`):
  - static checks clean, no dependency change;
  - unit 41 packages ok;
  - targeted 38 tests + 55 subtests PASS, 0 FAIL;
  - ×5 stable;
  - race (container, ×3) exit 0, no race;
  - negative control 16/17 → test gap fixed → equivalent mutant retargeted → **17/17**;
  - compose PASS in both profiles;
  - secret and path scan clean (only test canaries).
- **Known gaps:**
  - no live Groq call;
  - host integration, the full-suite race, Playwright and the live stack were not rerun (out of scope for this change);
  - the showcase and research pages still name only the Anthropic SDK (AI-09).
- **Follow-up tickets:**
  - AI-05: grounding and I14 review on Groq transcripts;
  - AI-06: live, owner-authorized integration;
  - AI-07: 429, outage and latency behaviour;
  - AI-08: injection corpus and cross-user isolation;
  - AI-09: UI provider label;
  - AI-10: optional authorized live call and the local gate. A live call needs owner approval of a dedicated GroqCloud key and data-sharing consent.

**Next action (batch 1, superseded):** stop after AI batch 1 and wait for owner approval.

#### AI batch 2 record (AI-05 … AI-10; local; Claude-executed; no independent verification)

- **Branch:** `ai/batch-02` from `ai/batch-01` @ `0b047b1`. `release/publication`, `integration/p1` and the RC tags are unchanged. Nothing was merged, pushed, published or deployed.
- **Tested SHAs:**
  - Go gate `60690dc`; production Go code is identical to HEAD;
  - cross-cohort test at `dce1f26`;
  - smoke image and Playwright at `b57cedb`;
  - frontend unit tests and build at `ac48c82`.
- **New dependencies:** none. OpenAPI unchanged.
- **Results** (`artifacts/ai/batch-02/gate/`):
  - static checks clean;
  - unit 41 packages ok;
  - targeted 150 PASS / 0 FAIL;
  - ×5 stable;
  - race ×3 exit 0;
  - mutation 15/15;
  - support integration 8/8, plus Groq 6/6 at `dce1f26`;
  - Redocly valid;
  - compose PASS;
  - evaluator smoke (profile A, provider none) 122 PASS + 1 explained (D42), with 0 invariant violations;
  - Playwright 9/9; vitest 113/113; build OK;
  - full host integration 143 PASS / 0 FAIL / 4 SKIP (real-engine tests);
  - secret and path scan 0 hits.
- **Decisions:** D46 (provider data minimization, grounding fixes, residual limits). Runbook §C1 data-sent list corrected.
- **Known gaps:**
  - live GroqCloud BLOCKED (no key), so no claim of service compatibility or live latency;
  - the fake-Groq demo smoke is in-process only, because the production host is fixed;
  - free-form names and addresses in questions are still sent.

**Next action:** stop after AI-10 and wait for owner approval. The live GroqCloud check runs only after a key is provided and approved. COPILOT, ML and FINAL are NOT STARTED.

#### Copilot batch 01 record (AI-10 live; COPILOT-01, 04, 05; 06 and 07 partial; local; Claude-executed; no independent verification)

- **Branch:** `copilot/batch-01` from `ai/batch-02` @ `cc6f35b`. Final application code: `bd2af21`. `release/publication`, `integration/p1` and the RC tags are unchanged. Nothing was merged, pushed, published or deployed.
- **AI-10 live: PARTIAL, not verified.** The owner's key and synthetic orders were used; 16 of 25 requests.
  - Location, delay and false-premise answers were grounded.
  - The tool loop succeeded in 3 of 6 attempts; every failure was a 400 `tool_use_failed` and fell back safely.
  - A live provider label was not observed in the UI; the fallback label was correct.
  - D47 restricts the outbound question to a fixed vocabulary. This narrows exposure but is not a guarantee.
- **Operations copilot (D48):** `POST /api/admin/copilot/ask` behind `FEATURE_OPS_COPILOT` (default off; 404 in evaluator mode).
  - Admin only, with six fixed read-only tools over existing read models.
  - Grounded facts with source and time; unknowns; advisory recommendations.
  - Reuses the support provider port through an optional `Profile`; a control tower panel in the UI.
- **Results at `bd2af21`** (`artifacts/copilot/batch-01/README.md`):
  - gofmt and vet clean; unit 42 packages ok;
  - host integration 146 PASS / 0 FAIL / 4 SKIP (real-engine tests);
  - targeted race 7 packages ok;
  - non-eval ops Playwright journey 2 of 2 with the SPA fallback checked separately from API errors;
  - Redocly valid; vitest 119 of 119; build OK; secret scan in `gate/`.
  - A first run at `a1a437d` found a real layering violation (archtest); it was fixed and everything rerun.
- **Known gaps:**
  - live GroqCloud reliability;
  - the copilot has not been run against live GroqCloud;
  - restaurant and rider copilots, the showcase step and COPILOT-08 are NOT STARTED.

**Next action:** stop after copilot batch 01 and wait for owner approval. ML and FINAL are NOT STARTED. The COPILOT phase is not verified.

#### Groq reliability batch record (AI-10 live; local; Claude-executed; no independent verification)

- **Branch:** `ai/reliability` from `copilot/batch-01` @ `18d101a`. Application code `0f3d934`. Nothing was merged, pushed, published or deployed.
- **Change (D49):** a two-stage Groq tool protocol. The provider port, the server-side authorization, the closed enums, the server-composed answers and the 8 s budget are unchanged. Exactly two requests per question, where there were previously up to four. Failure class and stage are now in the sanitized usage log.
- **Live:** 8 requests (4 questions). Results by model:
  - `gpt-oss-20b`: 0 of 1;
  - `gpt-oss-120b`: 3 of 3, including the live frontend label.
  - About 1.3k tokens and 0.75–0.89 s provider time per answer.
  - Every answer was grounded; the one failure fell back with an honest label.
- **Evidence:** `artifacts/ai/reliability/README.md`.
- **ML phase:** DEFERRED until the public submission is ready (tickets kept).

**Next action:** stop and wait for owner approval. Owner decisions:
- whether to set `SUPPORT_MODEL=openai/gpt-oss-120b`;
- whether to authorize a larger live sample.

Publication and deployment come before ML.

#### Groq final verification record (AI-10 live; local; Claude-executed; no independent verification)

- **Branch:** `ai/final-verification` from `ai/reliability` @ `0589fc4`. Commits:
  - `b979a05`: 120b is the default, plus the drivers;
  - `265526e`: the prompt/protocol fix;
  - the evidence and docs commit.

  Nothing was merged, pushed, published or deployed.
- **Live** (synthetic orders, `openai/gpt-oss-120b`, 29 of 30 authorized requests):
  - Customer questions, 7 of 11 before the fix. The failures were 3 why-late `tool_use_failed` at stage 2, plus one 429 caused by my pacing.
  - Customer questions, 2 of 2 after the fix (why-late, unknown cause; the model chose `classify_delay`).
  - Operations copilot: 2 of 2 over real backend metrics, with ASSERTS_OUTAGE flagged.
  - Every mandatory use case was demonstrated. Zero unsupported claims, zero unauthorized exposure, every failure a labelled fallback, and the 8 s budget is unchanged.
- **Gate:** the owner's ≥10/12 on one configuration was **not met as specified**, so AI-10 stays PARTIAL. ML-01…04 were not started.
- **Checks at `265526e`:** gofmt and vet clean; 42 unit packages ok; race ok on 4 packages; full integration 146 PASS / 0 FAIL / 4 SKIP; vitest 119/119 and build OK; secret scan with 2 known fixtures only.
- **Evidence:** `artifacts/ai/final-verification/README.md`.

- **Owner approval and clean evaluation (2026-12-25).** The owner approved `265526e` and authorized 24 requests. The clean 12-question evaluation at `07ca2d1` passed with **11 of 12**, using 24 of 24 requests. The failure (#12, delay) was a stage-2 `tool_use_failed` with a correct fallback. **AI-10 is VERIFIED** as a bounded live demonstration with the limitations above. Evidence: `artifacts/ai/final-verification/eval12/README.md`.
