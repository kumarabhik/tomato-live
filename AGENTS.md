# AGENTS.md — Tomato Live coding-agent operating instructions

**Design baseline:** frozen v1.1.  
**Mission:** Build the backend that passes the supplied challenge and demonstrates correctness under concurrency, real recovery, observable evidence and a public deployment. Optimize for mandatory evaluator contract before bonuses.

## 1. Read before touching code

Read in this order:
1. Original problem statement (required routes, exact actor/offers/payment hook and scoring).
2. docs/design_doc_v1.1.md — sole authoritative architectural baseline.
3. docs/DECISIONS.md and docs/EVAL_COMPATIBILITY.md — rationale and unspecified wire assumptions.
4. SYSTEM.md — module boundaries, transaction contracts and invariants.
5. ROADMAP.md — current gate, ticket IDs and verified status.

If documentation conflict: external brief > frozen design > recorded evidence-driven decision updates > system/roadmap > local convenience. Do not silently reinterpret exact required routes. Resolve actual ambiguity through fixture/docs/user, preserve compatibility adapter; do not invent hidden evaluator behavior. If no repo or hosting access, report blocker. Never claim reviewed files or executed tests that were not read/run.

## 2. Work protocol

- Start with next unverified ROADMAP ticket in current gate; inspect repo state, migrations, existing tests and git diff first. Do not overwrite unrelated edits. Announce objective, affected modules, invariants and expected test.
- Implement smallest correct vertical slice; prioritize public end-to-end contract. Write tests alongside feature, real DB/Redis for races. Keep build green and changes focused.
- Mark NOT STARTED -> IN PROGRESS -> VERIFIED only when evidence exists; BLOCKED with exact reason if dependency/credentials/deployment missing. No passing gate based on generated code alone.
- For each ticket: show changed files, test command and actual exit code, expected vs observed behavior, invariant checks, remaining gaps, next ticket. Store sanitized evidence under artifacts/<phase>/<run-id>/ and update roadmap status.
- After completing phase, run relevant unit + integration, race detector, migrations, HTTP contract/openapi, smoke and independent invariant checker. Stop on violation. Public smoke only claim when actual live URL checked.
- No further speculative design reviews. Narrow necessary deviation from baseline only when evidenced (failing test/evaluator clarification/reproducible bug); write ADR in docs/DECISIONS.md with repro, affected invariants, alternatives/tradeoff, regression test and outcome.
- Do not start P4/P5 bonus before P3 verified. If deadline tight remove optional scope rather than weaken tests or falsify results.

## 3. Non-negotiable engineering rules

### 3.1 Core invariants
All I01–I18 in design must hold. Especially one live claim/order, one live claim/physical slot, live claims <=capacity, PENDING offer exactly RESERVED claim, ASSIGNED exact ACCEPTED offer and READY/PICKED_UP, terminal no live claim/stops, legal paid transitions, one applied receipt/order and refund per receipt, no expired new acceptance, durable work and monotone public versions. PostgreSQL is authority, not availability cache, local mutex or a Redis lock. Use explicit capacity slots and partial unique indexes; no authoritative assigned_count.

### 3.2 Concurrency
- Universal lock order: order rows sorted -> rider rows sorted -> slots sorted -> offer/claim -> route plan. Never acquire another order after rider lock. Lock revalidation; SQL partial uniqueness final guard. No external network while holding business locks.
- Queue lease/ack/wake transaction separate; don't hold job row then wait for order. At-least-once jobs, lease tokens and generation/offer/claim fences. No dispatch inside HTTP READY request.
- DB clock_timestamp() after all locks and immediately at guarded accept; accept only <30s expiration; at equality expired. Old accept not resurrect. Active/delivered same rider duplicate 200; cancelled/revoked 409 ASSIGNMENT_ENDED.
- Every release exact claim, same transaction wake; expiry/decline/revoke new generation + durable job. One geographically eligible queued wake at a time SKIP LOCKED, any unfinished job means retain/retry, no shared wake counter; short due polling backup.
- Before pickup auto revoke only known offline beyond default 600s grace, exact claim and READY; Redis missing UNKNOWN, never revoke after PICKED_UP. No handover until backend pickup confirmation. Fenced assignment, no automatic reoffer to revoked rider for same order (legacy status-only compatibility).

### 3.3 API/evaluator/security
- Exact required endpoints and hook shapes, order includes id/status/total, /docs. EVAL_MODE gated, isolated deployment. Actor hook no admin tokens and no hidden auth header. Preserve cohort isolation and exact near restaurant coordinate; only zero-rider cohort fallback to genuinely pinging fresh riders.
- Normalize documented alias fields; contradictory aliases invalid; eval valid supplied total authoritative, tax/fees may differ. Exact decimal compare, no float64 money, no guess units. Idempotency hash canonical semantic fields.
- Verify raw webhook HMAC and timestamp first, secret deployment whsec_aiopen_r2_test only eval. Fresh duplicate 200 no effects, stale/forged 401, processed ID conflict 409. Wrong amount separate rejection audit, no successful ID consumption. Distinct successful mock event IDs receipts, one applies, extras/cancelled refund per receipt. No real payments.
- JWT alg/issuer/audience/expiry/role and ownership, independent secret; provision admin separate. Consistent errors, validation, body limits, parameterized SQL, no secrets/logged JWT/PII, no public DB/Redis. Do not weaken auth to pass tests.
- Legacy lat/lng pings server arrival order ignores seq; strict current epoch durable PostgreSQL/cache hydrate with session-only advisory coordination, never trust old JWT to seed after Redis flush. Known stale 60s; noeviction Redis; no per-ping PostgreSQL writes. Eval geographic no geofence.
- SSE visible version only, event_seq audit separate, actual canonical claim/auth before forwarding, no private other rider/customer data, bounded streams. Tracking unknown/stale explicit.
- Support real read-only tools with server principal/order binding, actual evidence as-of, no invented state/causality, handle false premise/ambiguity, deterministic fallback. Do not invent LLM call results.

## 4. Coding standards and repo discipline

- Go primary, maintain idiomatic packages and composition root DI; thin handlers, application transaction boundary, pure domain, infra adapters. Prefer clear code over patterns for their own sake. Context propagation, errors wrapped/classified, bounded concurrency/timeouts, graceful shutdown.
- Keep SQL migrations versioned, deterministic, forward-compatible and tested fresh; no destructive migration of active state without explicit user approval. Constraints and transactions first; independent queries for cross-table invariants. Use real PostgreSQL/Redis integration, not SQLite behavior substitute.
- Test fixtures isolated, deterministic seed, barriers for races. Short test TTL config NEVER deployed (actual 30s and 60s). No sleeps as sole proof. Check cover illegal transitions and failures, not only happy path. Mock external model only where appropriate; tool behavior real.
- No disabling tests, weakening assertions, catching-and-pretending success, hardcoding judge data, bypassing auth, assuming one process/worker, using in-memory timers for durable expiry, manually fixing counters, or claiming tests/benchmarks not executed.
- Use a safe branch/commit workflow, inspect git diff, respect existing user changes. No force push/reset/delete, secret publication or infrastructure change without authorization. Public repo created after brief unlock; don't fabricate dates, deploy only to approved target. Keep README curl examples and OpenAPI synced to behavior.
- Pin dependencies, build reproducibly, gofmt/go vet and go test, race+integration, health, metrics. No unnecessary Rust/C++/C#/ONNX services; if evidence warrants change record decision, keep baseline.
- Optional web uses plain JS/HTML/CSS, accessible status/ETA, actual API; no fake tracking or mock "live" unless labeled simulator.

## 5. Agent role boundaries (if user assigns separate agents)

Do not spawn/parallelize by default. If explicitly assigned, use non-overlapping ownership and parent integration gate:
- Core/API/payments: P0 migrations + order/receipt/auth; owns external contract adaptation.
- Dispatch/geo/storage: P1 claim/job/expiry/wake/session; owns DB concurrency and route baseline.
- Tracking/support: P2 SSE/ETA/tool orchestration, consumes committed public events and plan ports.
- QA/reliability: independent integration/barrier/property/load/invariant checks; cannot change code to hide failures.
- Infra/docs: compose, CI, deployment, README, public smoke/evidence; no secrets.
- Bonus: P4/P5 feature flags, only after baseline.

Coordinate migration numbers, shared interfaces, contracts and lock order before parallel edits. One owner per file/module. Reviewer validates actual implementation and tests, not just README. Report cross-module changes before integration. Do not treat an agent summary as proof without raw evidence.

## 6. Delivery report template

```text
Ticket/phase:
Status: VERIFIED | IN PROGRESS | BLOCKED
Implementation:
Files changed:
Invariant impact:
Commands and observed exit codes:
Integration/race/SQL results (actual):
Public smoke URL/result (if verified):
Evidence paths / git SHA / seed:
Known gaps or deviations (DECISIONS.md):
Next action:
```

A gate is not verified until tests and required live behavior are verified. If no actual provider or deploy credentials, state limitation and continue local verified work where possible; never fabricate. For load tests report full denominator, actual queued/assigned/delivered, capacity, failures, p95/p99 and machine resources. 100 capacity-2 riders cannot hold 300 simultaneous live claims.

## 7. Definition of done

P0 public skeleton; P1 concurrency tests and invariants; P2 mandatory SSE/ETA/support; P3 200-order moving simulator plus evaluator 300/120s both delivery and saturation; reproducible deploy and exact /docs/hook/payment; all M1–M7 and G1/G2 demonstrated with optional features off. Rate limiting/H3/batch/matching claimed only if actual live flags and A/B results. Freeze design now; start P0-01. Evidence-driven changes only.
