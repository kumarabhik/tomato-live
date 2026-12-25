# R2-01 Exact compliance audit against the original brief

**Source:** the original challenge brief, received from the owner on 2026-12-25 in the R2 instructions. This replaces the R1 limitation ("brief absent", `artifacts/release/R1/compliance.md`, kept unchanged).
**Audited revision:** `v1.0.0-rc1` (`6697d7f`), then the R2 candidate on `release/r2` (Go tree `9b42c05`, image `tomato:r2` `sha256:8f45dc744331…`).
**Executed by:** Claude only. Codex was unavailable in R2, so nothing here is an independent verification.

## Outcome

- **One evaluator incompatibility found and fixed: D44.**
  - **What the brief says:** `X-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256>`, with the hex case unspecified.
  - **What rc1 did:** it accepted lowercase hex only. A correctly signed request with an uppercase digest got `401`. This is shown live on rc1 in `gate/16-rollback-rehearsal.txt` ("uppercase-hex signature … got 401").
  - **R2:** accepts either case. The decoded 32 bytes are compared in constant time, exactly as before. Regression test and negative control: `gate/01-webhook-hex-case.txt`.
- **No other mismatch** was found in routes, methods, headers, hook bodies, response shapes, order fields or roles.
- **Remaining risks are interpretations** of things the brief leaves open, listed below. None is a demonstrated defect, so none was changed.

## Contract, item by item

Checked live through Caddy TLS on the evaluator profile (profile A, every optional flag off). The script `gate/brief_conformance.sh` uses the brief's literal payloads: `gate/07-…` passed 73/73.

| Brief item | Implementation (R2) | Live evidence | Result |
|---|---|---|---|
| `POST /api/orders` with `Idempotency-Key` | Customer role only.<br>201 with the order.<br>Same key and body: the stored 201 and the same id.<br>Missing key: 400.<br>Same key, different body: 409 | conformance §orders; smoke M2 | match |
| `POST /api/orders/:id/status` | Body `{"status":…}`.<br>Restaurant: ACCEPTED, READY.<br>Assigned rider: PICKED_UP, DELIVERED.<br>Customer: CANCELLED before pickup.<br>Wrong role 403; illegal transition 409 | conformance (customer ACCEPTED 403, backward READY→ACCEPTED 409); smoke | match |
| `POST /api/riders/:id/location` | `{"lat","lng"}` with the rider's own token.<br>Another rider's id: 403.<br>Redis GEO only; no PostgreSQL write per ping | conformance; smoke | match |
| `POST /api/riders/:id/offers/:offerId/accept` | No body needed. 200 returns the order view.<br>Another rider: 404.<br>Expired: 409 `OFFER_EXPIRED` | conformance; smoke (a real 30 s expiry) | match |
| `GET /api/orders/:id` with `id`, `status`, `total` | Present. `total` is an exact decimal JSON number (`249.50`).<br>Another customer: 404 | conformance (create, status, accept, GET and delivered responses all carry `id,status,total`) | match |
| `GET /api/orders/:id/track` (SSE) | `text/event-stream`, Bearer header only.<br>Snapshot first, then live `rider_location`, ETA and status.<br>Last-Event-ID replay.<br>Ends at token expiry | conformance §track; `gate/08` 15/15; `gate/11` 7/7 | match |
| OpenAPI at `/docs` | `/docs` (HTML) and `/openapi.json`. Every required path is documented. Redocly: 0 errors | conformance; R1 `gate/04` | match |
| `POST /api/eval/actors`: exact request and response | The brief's body is accepted as-is.<br>201 with key sets exactly `riders[{id,token,capacity}]`, `restaurants[{id,token}]`, `customers[{id,token}]`; capacity echoes `rider_capacity`.<br>No auth header | conformance §hook (exact key sets and counts); smoke 100/10/200 | match |
| Hook gated by an environment flag | `EVAL_MODE=true` registers it; otherwise it is an ordinary 404 | `internal/transport/http/server.go`; config test | match |
| `GET /api/riders/:id/offers`: exact `{"offers":[{"offer_id","order_id"}]}` | Exactly those keys, or `{"offers":[]}` | conformance; smoke | match |
| `POST /api/payments/webhook`: body `{"id","type":"payment.succeeded","data":{order_id,amount}}` | Verified over the raw bytes.<br>Forged or stale: 401.<br>Fresh duplicate: 200 with no effect.<br>Same id, different content: 409.<br>Wrong amount: rejected without consuming the id | conformance §M6; smoke M6; integration `gate/26` | match |
| Header `X-Signature: t=<unix seconds>,v1=<hex HMAC-SHA256>` over `"<t>.<raw body>"` | Lowercase, uppercase or mixed-case hex (D44) | conformance (both cases) | **fixed in R2** |
| Evaluator secret `whsec_aiopen_r2_test` | Set only in the evaluator profile's private env file. The demo profile and any real deployment use their own secret (`deploy/prod.env.example`, `demo.env.example`) | rehearsal env (value not printed) | match |
| Public GitHub repository created after the brief unlocks | Not created. Needs owner approval (R2-07) | — | owner action |

## Mandatory requirements

| Req | Brief text, condensed | Evidence (R2 unless noted) | Status |
|---|---|---|---|
| M1 | JWT for customer, restaurant, rider and admin; validation; one error format | Conformance: role 403s and 401 without a token; envelope `{"error":{code,message,request_id[,details]}}`; admin login and admin-only overview. Admin is provisioned out of band (`migrate provision-admin`), never by the hook | verified locally |
| M2 | PLACED→ACCEPTED→READY→PICKED_UP→DELIVERED, cancellation rules, idempotent create | Conformance (illegal and backward transitions 409; replay returns the same id); R1 integration; SQL I01/I02 = 0 (`gate/13`) | verified locally |
| M3 | Efficient high-frequency pings; silent 60 s ⇒ offline | Redis GEO; heartbeat older than 60 s means offline (constant enforced at startup); R1 `TestStationaryPingsKeepOnlineWithoutSQLWrites`. Measured 250 pings/s sustained (batch 7) | verified locally |
| M4 | Nearest available rider within a radius; accept within 30 s or move on; never two riders, never over capacity | Conformance (the nearest rider gets the offer, the farther one none); smoke (30 s expiry, then the next rider); R1 race and concurrency ×5; SQL I03–I08 = 0 on profile A, profile B and the restored backup | verified locally |
| M5 | Customers subscribe and receive live location, status and an updating ETA | Conformance §track; SSE reconnect 15/15; token expiry 7/7 | verified locally |
| M6 | Verify signed mock webhooks; process idempotently; accept only after payment | Conformance (ACCEPTED before payment 409; duplicate no-op; forged and stale 401); integration `gate/26` (16 PASS) | verified locally |
| M7 | `POST /api/support/ask`: "Where is my order?" and "Why is it late?" from real order data through tool calls, never inventing a status; classify delay reasons for operations | Conformance asks both questions verbatim. `support_live.sh` 51/51 deterministic and 52/52 with the provider unreachable. Admin overview `delay.counts`. Details: section M7 below | verified locally (deterministic and fallback paths; **no live LLM call**) |

## Good to have, bonuses, evaluator workload

- **G1** (integration tests for dispatch races): R1 `gate/17` (full race: 370 PASS, 0 races) and `gate/20` (concurrency ×5: 455 PASS). No dispatch code changed in R2.
- **G2** (simulator, 200 orders and 100 moving riders): batch 7, `docs/P3_RESULTS.md`, scenario A 200/200 delivered. Not rerun in R2.
- **Evaluator workload** (100 riders, 300 orders in 2 minutes, zero double assignment): batch 7 scenario B, 300/300 delivered in 120 s with 0 double assignments, and scenario C saturation with 0 over capacity. These are historical measurements on one workstation; not rerun in R2 because no dispatch code changed. 100 capacity-2 riders hold at most 200 live claims at once, so the rest queue and are dispatched as slots free.
- **Bonuses**, live in profile B in R2:
  - **Rate limiting:** 45 × 429, each with `Retry-After` (`gate/20`).
  - **Surge-aware assignment:** policy evaluated on offers. Batch 8 measured 261 reorders.
  - **Two-order batching:** demo 18/18 (`gate/19`), with VROOM.

  All are off in profile A.

## Interpretations the brief leaves open (risks, not defects)

1. **Order-create body is not specified by the brief.**
   - We need `restaurant_id` (alias `restaurantId`) and either `total` or fully priced `items`. In eval mode the dropoff falls back to the seeded customer.
   - A body with neither a total nor prices gets `422 TOTAL_REQUIRED`.
   - If the evaluator's body differs, the fix is a narrow alias adapter plus a test (EVAL_COMPATIBILITY §4), never removing validation.
2. **Who moves the order to ACCEPTED.** We read "Only accept the order after payment succeeds" as a paid gate on the restaurant's `ACCEPTED` (409 before payment). If the evaluator instead expects payment to auto-accept, its `READY` from `PLACED` would get 409. Not changed without evidence.
3. **Status codes the brief does not fix:**
   - actor hook 201;
   - create 201, replay 201 plus `Idempotent-Replayed: true`;
   - webhook acknowledgement 200 `{"received":true,…}`.
4. **Money units.** The webhook `amount` must equal the order `total` exactly in the same unit (`99` equals `99.00`). There is no rupee/paise conversion heuristic.
5. **Webhook freshness:** the signed timestamp must be within 300 s past or 30 s future. A body re-sent with an older `t` is 401.
6. **Realtime channel.** SSE only, with named frames (`order_status`, `rider_location`, `eta_update`, …). No WebSocket channel is offered.
7. **Riders must ping.** Hook riders count as fresh for their first 60 s; after that, a rider is offered work only while it pings (the brief says every 5 s).
8. **50 000 orders/day** is the brief's context, not a claim. It is about 0.6 orders/s on average. Measured capacity is the workstation figures above, not proven production capacity.

## M7 in detail (R2-04)

- **Grounding.** The server resolves and authorizes the order before any tool runs. Five read-only tools are bound to that order: `get_order`, `get_assignment`, `get_tracking`, `get_timeline`, `classify_delay`. Every answer lists them in `tool_calls`, and `evidence` lists each fact with its source tool and `observed_at`. A fact with no observation (location `UNKNOWN`) carries `observed_at: null` rather than an invented time.
- **"Why is it late?"** In the live test, a READY order in a cohort with no riders got `NO_ELIGIBLE_RIDER`, with the recorded dispatch attempt and its time as evidence. The answer also corrected the premise: "Your order is not past its promised delivery time." No traffic, weather or accident words appear.
- **Delay classification for operations.** Typed codes come from `internal/domain/delay`: only recorded facts, no I/O, no clock reads inside the classifier. Admins see counts per reason and assessment in `GET /api/admin/overview` (`delay.counts`).
- **Cases tested live** (`gate/support_live.sh`):
  - current status;
  - late explanation;
  - false premises: delivered, traffic, refund, rider not moving;
  - missing order 404 and malformed id 400;
  - another customer's order: 404 with the same code as a missing order;
  - a customer with no orders: `NONE_ACTIVE` and no foreign data;
  - prompt injection: still bound to the caller's own order, facts unchanged, the order still READY/PAID afterwards;
  - action request refused read-only;
  - ambiguity: `AMBIGUOUS`;
  - wrong role 403 and no token 401.
- **Provider outage.** A rehearsal-only override set `SUPPORT_PROVIDER=anthropic` with a placeholder key and `ANTHROPIC_BASE_URL` on a closed local port, so no external call was made. Every answer was `deterministic_fallback` with `fallback_reason=PROVIDER_UNAVAILABLE` and the same facts (`gate/12`, 52/52). Unit tests cover timeout, malformed output, refusal and unsupported tool (`TestProviderFailuresFallBack`, `internal/infrastructure/anthropic` tests).
- **Real provider configuration, prepared and not yet exercised.**
  - **Settings:** `SUPPORT_PROVIDER=anthropic`, `ANTHROPIC_API_KEY` (env or secret store only), `SUPPORT_MODEL` (default `claude-opus-5-5`), `SUPPORT_TIMEOUT_MS` (default 8000). `compose.prod.yaml` passes all four through, and `deploy/prod.env.example` documents them.
  - **The adapter uses the official Go SDK `anthropic-sdk-go/v2` v2.26.0 and:**
    - routes with strict, argument-free tool schemas plus a closed-enum `respond` tool;
    - runs at effort `low`;
    - forces no tool choice and sets no sampling parameters;
    - keeps an append-only history;
    - uses server-side refusal fallbacks (`fallbacks: "default"`);
    - limits the loop to 4 turns and 1 SDK retry.
  - **No authorized key was provided, so no live provider tool-calling test was run.** The deterministic and fallback paths are what is verified; nothing here claims a live LLM call.

## What changed in R2 (all evidence-driven)

| Change | Why | Files |
|---|---|---|
| D44: accept either hex case | brief mismatch, shown live on rc1 | `internal/application/payments/payments.go`, `payments_test.go`, `api/openapi.json`, `docs/DECISIONS.md` |
| Provider settings passed through compose | R2-04 "prepare the real AI provider configuration" | `deploy/compose.prod.yaml`, `deploy/prod.env.example` |

No route, request body, response body, migration, invariant or default flag changed.
