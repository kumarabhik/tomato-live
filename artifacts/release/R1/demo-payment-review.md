# R1-03 Demo payment security review (`POST /api/demo/orders/{id}/pay`, ADR D43)

**Scope:** source re-read on `release/r1`: `internal/transport/http/demopay.go`, the route registration in `server.go:156`, config `config.go:178/375`, and `cmd/tomato/main.go:478`. The tests are listed below and were rerun in the release gate (`gate/`).

## Checklist

| Requirement | Result | How it holds | Test / evidence |
|---|---|---|---|
| Disabled unless explicitly configured | PASS | `DEMO_PAYMENTS` defaults to false. The route is registered only if `DemoPayments && EvalMode && Payments != nil`; otherwise the path is the ordinary 404 | `TestDemoPayment/absent_unless_enabled`; config default test |
| Mandatory evaluator profile does not enable it | PASS | `compose.prod.yaml` + `prod.env.example` render no `DEMO_PAYMENTS` line. Startup also refuses `DEMO_PAYMENTS` without `EVAL_MODE` | `artifacts/frontend/F3/deploy-profiles.txt`; `config_test.go` "DEMO_PAYMENTS: without eval" |
| Authenticated customer ownership | PASS | `requireAuth(customerOnly, …)`, then `orders.Service.Get` with the caller's principal. Without a token: 401. Restaurant, rider, admin: 403. Another customer's order: the same 404 `NOT_FOUND` as an unknown order. Bad UUID: 400 | `TestDemoPayment/owner_pays_the_stored_total_once`; negative control (admin allowed → test fails) |
| Demo cohort restriction | PASS (by construction) | A demo host has no self-signup, so every customer is created by the eval hook in its own cohort. Ownership is stricter than cohort: a caller can pay only orders it created | — |
| Server-authoritative amount | PASS | The handler has no request body. The amount is `v.Total` read from the database; the webhook amount check then compares it against the same stored total | integration test: receipt amount = order total |
| Fixed event identity, replay protection | PASS | The event id is always `evt_demo_<order id>`. A repeat produces an identical body and returns 200 `duplicate:true` with no effect; one receipt and one event | integration test: replay keeps 1 receipt and 1 event; F3 browser scenario "replay" |
| Cancellation and late payment | PASS | The unchanged `payments.Service.Handle` decides `LATE_PAYMENT_CANCELLED`, and the worker refunds exactly once | `TestDemoPayment/late_payment_on_a_cancelled_order_is_refunded` (one refund, COMPLETED, net 0.00) |
| No exposed signing secret | PASS | The secret stays in the server process. The response is `PaymentAck` + `mock:true` with `Cache-Control: no-store`. Secret scans of the bundle, reports and history are clean | `artifacts/frontend/F3/security/` |
| No arbitrary body signing / no oracle | PASS | The caller controls no input except the order id, which must be its own order. The signed bytes are built server-side from a UUID and a decimal string, and no signature is ever returned | code review |
| Bounded abuse | PASS with residual | One receipt per order whatever happens. Per-customer `order_status` budget (20/s, burst 60) when `FEATURE_RATE_LIMIT=true`; `compose.demo.yaml` sets it. **Residual:** if an operator enables `DEMO_PAYMENTS` without the limiter, a repeat call costs one deduplicated transaction, the same as any other authenticated write with the limiter off. No new defect was demonstrated, so nothing was changed | `deploy/compose.demo.yaml` |
| Original webhook not weakened | PASS | No change to `payments.Service`, the webhook route, the signature check or freshness | `TestWebhookSignatureAndFreshness` and the full webhook suites in the gate |

## Findings

- **Defects demonstrated:** none, so no code was changed.
- **Recommendation (documentation only):** keep `FEATURE_RATE_LIMIT=true` wherever `DEMO_PAYMENTS=true`. This is now stated in `docs/DEPLOYMENT.md` and in the profile table in `docs/RELEASE_PROFILES.md`.

## Independent verification

- Codex batch 11 (CODEX-110/118) reviewed the F3 source, including "server demo payment ownership". It did not execute the route against a live stack.
- A request for an independent live check is in `artifacts/release/R1/CODEX_HANDOFF.md` §1.
- Until Codex runs it, the live verification is Claude's only, and it is labelled that way.
