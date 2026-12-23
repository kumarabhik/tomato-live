# Frontend coverage of backend capabilities

This document maps each backend capability to the frontend: which endpoint or event it uses, which role, where it appears in the UI, its status, and the test that verifies it.

- **Scope:** frontend batch F1.
- **Backend:** `integration/p1` @ `e84ec41` (OpenAPI `api/openapi.json`).
- **Frontend:** branch `frontend/f1`. The code commit is recorded in `artifacts/frontend/F1/README.md`.

Every endpoint and field below exists in `api/openapi.json` or in the Go source. No endpoint or field was invented. Where the backend has no API for something, the row says so; the UI states the gap rather than faking data.

## Status values

| Status | Meaning |
|---|---|
| **F1** | Built and verified in this batch |
| **F2** / **F3** | Planned for that batch; not built |
| **GAP** | The backend has no API for it; the UI states the gap |
| **N/A** | Deliberately not exposed in a browser (security or ops) |

## Test labels

| Label | What it is | Location |
|---|---|---|
| **U** | Vitest unit test | `frontend/src/**/*.test.js` |
| **C** | Component test with a scripted fetch (fixtures, not live) | `frontend/src/app/app.test.jsx` |
| **E** | Playwright end-to-end test against a real backend: PostgreSQL, Redis, API and worker, EVAL_MODE on, all flags off | `frontend/tests/e2e/*.spec.js` |

## Authentication, roles, sessions

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Password login | `POST /api/auth/login` → `LoginResponse{token,token_type,expires_at,actor_id,role}` | admin (the backend provisions only admins: `tomato provision-admin`) | Operator sign-in, routing by the role the server returns | `features/auth/LoginPage.jsx` | F1 | C: login routes by server role; credential error shown. E: `admin.spec.js` (real provisioned admin, wrong password refused) | No customer, restaurant or rider self-signup (**GAP**: no endpoint). `LOGIN_BUSY` (503) is mapped to a message but not exercised live |
| Demo actors (evaluator hook) | `POST /api/eval/actors` (EVAL_MODE only; 404 otherwise) | none (no auth, by contract) | "Open a demo city": a fresh cohort of 2 customers, 5 kitchens and 4 riders (capacity 2). The user acts as the real returned identities. Labelled "Evaluator demo mode · Test hook · not for production" | `features/auth/DemoAccessPage.jsx` | F1 | C: cohort request shape, sign-in as a returned token, 404 shows "turned off". E: every journey creates a cohort | Demo mode depends on EVAL_MODE. A non-eval deployment shows demo access as unavailable |
| Session storage and expiry | JWT `exp` / `expires_at` | all | Token in `sessionStorage` only, never in a URL, cookie or localStorage. Automatic sign-out at expiry. Expired sessions are dropped with a notice | `features/auth/session.js`, `components/AppShell.jsx` | F1 | U: `jwt` helpers. C: expired session redirects with a notice. E: the admin test checks the URL never carries a token | The client reads JWT claims for display only; the backend verifies every request |
| Authorization errors and 401 recovery | error envelope `{error:{code,message,request_id,details}}` | all | One API client maps codes to messages, shows a request reference, and ends the session on any authenticated 401 | `services/api.js`, `services/errors.js`, `components/ui.jsx` (`ErrorNote`) | F1 | U: envelope mapping, 401 handler, network failure. C: 401 → sign-in with the "unauthorized" notice | — |
| Protected routes and role navigation | — | all | `RequireRole` guard and per-role navigation. A wrong role gets an explanation, and the backend still refuses | `features/auth/RequireRole.jsx`, `app/routes.jsx` | F1 | C: signed-out redirect; wrong role shown without any backend call. E: admin refused `/customer` | There is no client-side role switch. Switching demo identity swaps to another real token |
| Logout | — (stateless JWT) | all | Clears the session and cached queries | `AppShell.jsx` | F1 | E: `admin.spec.js` sign out, then guarded | The backend has no token revocation endpoint; a copied token stays valid until it expires |
| Rider session-aware tokens | `POST /api/riders/{id}/session` | rider | Rider shift start | — | F2 | — | — |

## Customer ordering

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Restaurant and menu catalogue | none | customer | Demo catalogue: 5 kitchens with menus and licensed photos, each bound by position to a real restaurant actor in the cohort. Labelled "Demo catalogue". Search, cuisine and vegetarian filters | `features/customer/catalog.js`, `BrowsePage.jsx`, `RestaurantPage.jsx` | F1 (demo content) | C: filters; replace-basket confirmation. E: search and order from the catalogue | **GAP**: no catalogue or menu API. No ratings, distances or delivery times are shown, because the backend has none and all hook kitchens share one coordinate |
| Basket | — | customer | One-kitchen basket in integer cents, bound to the customer actor | `features/customer/cart.js`, `CartSummary.jsx` | F1 | C: add/quantity; replace-basket dialog | — |
| Create order (idempotent) | `POST /api/orders` + `Idempotency-Key`; replay header `Idempotent-Replayed: true`; 409 `IDEMPOTENCY_KEY_CONFLICT` | customer | One key per logical checkout, stored with a fingerprint of the canonical body, reused on retry and rotated when the basket changes. The total is the exact sum of unit price × quantity, so it is valid outside EVAL_MODE too | `CheckoutPage.jsx` (`buildOrderBody`), `utils/idempotency.js`, `utils/money.js` | F1 | U: key reuse and rotation; exact cents. C: a network failure then retry sends the **same** key. E: the first response is dropped after the backend created the order; the retry gets the same order id (`journey.spec.js`) | — |
| Drop-off | `dropoff` (optional); the server falls back to the customer's seeded location (`dropoff_source`) | customer | "My saved address" (omit `dropoff`) or a pin dropped on the map | `CheckoutPage.jsx`, `DropoffPicker.jsx` | F1 | C/E: the saved-address path. The pin path is built but has no live test | There are no saved-address or geocoding endpoints, so coordinates come only from the map |
| Order details | `GET /api/orders/{id}` | customer (owner), admin | Status, timeline timestamps, items, total, promised time, cancel reason | `features/customer/OrderPage.jsx` | F1 | C/E: status, total and items rendered from the backend | — |
| Order history | none | customer | "Orders placed from this browser": ids kept per customer in localStorage, each re-read from the backend | `OrdersPage.jsx`, `history.js` | F1 (stated limitation) | E: a delivered order is listed as past | **GAP**: no list-my-orders endpoint. Orders placed elsewhere are not shown |
| Cancellation | `POST /api/orders/{id}/status {"status":"CANCELLED"}`; 409 `CANCEL_AFTER_PICKUP` / `ORDER_TERMINAL` | customer, admin | Confirmation dialog. The paid case explains the automatic refund | `OrderPage.jsx` | F1 | C: cancel → CANCELLED / REFUND_PENDING. E: paid order cancelled, then the worker refund reaches REFUNDED | — |
| Ownership and privacy | 404 for other customers (no existence leak) | customer | "Order unavailable" page | `OrderPage.jsx` (`Missing`) | F1 | C: 404 → unavailable. E: a second demo customer cannot view the order, and its track request returns 404 | — |

## Payments

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Mock payment webhook | `POST /api/payments/webhook`, `X-Signature: t=…,v1=HMAC-SHA256(secret,"<t>.<raw body>")`; ack `{received,event_id,outcome,duplicate}` | none in the browser | "Pay now" calls the **operator-side** signer `POST /demo/payments` (`frontend/server/demoPayment.js`, a Vite dev/preview middleware), which:<br>1. reads the order with the caller's token;<br>2. signs the backend's stored total server-side with a deterministic event id `evt_demo_<order>`;<br>3. returns the ack.<br>The webhook secret never reaches the browser | `OrderPage.jsx`, `frontend/server/demoPayment.js` | F1 | U: exact signature and body; disabled without a secret; caller-token pass-through; refusal stops payment. E: pay → PAID; a second click is a duplicate (no second receipt); another customer gets 404 | Exists only in dev/preview, and only when the operator sets `TOMATO_DEMO_WEBHOOK_SECRET`. Not part of a production build. No real payments |
| Payment state | `payment_status` PENDING / PAID / REFUND_PENDING / REFUNDED | customer, admin | Status pill. **PAID is shown only once `GET /api/orders/{id}` or a newer stream version says so**; the ack alone never flips it | `OrderPage.jsx` | F1 | C: the ack keeps PENDING until the backend reports PAID. E: pay → PAID; cancel → REFUNDED | — |
| Extra and late payments | ack `outcome` EXTRA_PAYMENT / LATE_PAYMENT_CANCELLED | customer | Toast explaining the automatic refund | `OrderPage.jsx` | F1 (message only) | — | Not exercised live in F1 |

## Live tracking

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Authenticated stream | `GET /api/orders/{id}/track` (SSE), bearer header only; query tokens refused | customer (owner), admin | `fetch` + ReadableStream client (no EventSource; the token is never in a URL) | `services/trackStream.js`, `services/sse.js` (copied from `internal/transport/http/web/sse.mjs`, ADR D37) | F1 | U: header only, never URL. E: request headers inspected; a `?access_token=` request is refused | — |
| Snapshot, versions, duplicates | `order_status` (id = version), `order_event` replay | customer, admin | REST snapshot seeds the state, then versions are applied monotonically and duplicates/replays counted and ignored. A newer stream version triggers a REST re-read | `features/tracking/trackingState.js` (adapted from `state.mjs`), `OrderPage.jsx` (`liveView`) | F1 | U: reducer monotone and duplicates. C: frames update status/ETA. E: every status change appears live | — |
| Reconnect with `Last-Event-ID` | `Last-Event-ID` header | customer, admin | Bounded exponential backoff (1 s doubling to 15 s, 50–100 % jitter); `Retry-After` honoured on 429/503; idle watchdog (45 s, keepalive every 15 s); browser offline → pause, online → resume immediately | `trackStream.js`, `useOrderTracking.js` | F1 | U: backoff series, Retry-After, idle abort, pause/resume with `Last-Event-ID`. E: browser offline/online, **and a real API container restart**; the client reconnects with `Last-Event-ID` and state survives | — |
| Stream end and token expiry | `stream_end` AUTHORIZATION_REVOKED / LIFETIME_OR_TOKEN_EXPIRY / SERVER_SHUTDOWN | customer, admin | REVOKED is final. LIFETIME_OR_TOKEN_EXPIRY resumes if the local token is still valid (the server caps a stream at min(max lifetime, token expiry)), and stops with "session expired" otherwise | `trackStream.js` | F1 | U: both branches. E: API container restart → resumed (the E2E does not inspect which end frame, if any, arrived) | The backend's own `/track` page treats LIFETIME_OR_TOKEN_EXPIRY as always final (minor; recorded below, not changed) |
| Terminal behaviour | DELIVERED / CANCELLED | customer, admin | Stream closed, ETA and rider position cleared, "Order finished" | `trackingState.js`, `LivePanel.jsx` | F1 | U, E: delivered → finished, ETA final | — |
| Assignment fencing | `rider_location.assignment_id` vs `order_status.assignment.assignment_id` | customer, admin | Positions for any other assignment are ignored, and a reassignment clears the old position | `trackingState.js` | F1 | U: fence and reassignment | — |
| ETA | `eta_update{eta_seconds,eta_range_seconds,estimated_delivery_at,at_risk,basis,stops_before,…}`, `tracking_stale{reason}` | customer, admin | Distinguishes estimated, rough (ROUGH_PRE_DISPATCH), stale/unavailable (with the server's reason) and waiting. An at-risk badge is shown; nothing is estimated in the browser | `LivePanel.jsx` (`etaView`) | F1 | U: all kinds. E: estimated/rough/stale after assignment; final after delivery | — |
| Rider position and freshness | `rider_location{lat,lng,observed_at,stale}` | customer, admin | Marker with stale styling and "updated N s ago" | `TrackingMap.jsx`, `LivePanel.jsx` | F1 | E: the rider marker appears; position text updates | No rider identity is shown (privacy) |
| Map | — | customer, admin | MapLibre GL with OpenFreeMap vector tiles (light/dark). Markers for kitchen, drop-off and rider. A **dashed straight line labelled "for illustration, not a road route"**. Text fallback if WebGL or the style fails | `TrackingMap.jsx`, `services/maplibre.js` | F1 | E: `visual.spec.js` asserts a real canvas plus kitchen, drop-off and rider markers | **GAP**: no route geometry API, so no road polyline is drawn. Tiles come from the public OpenFreeMap service (external dependency) |

## Restaurant, rider and operations

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Kitchen actions | `POST /api/orders/{id}/status` ACCEPTED (409 `PAYMENT_REQUIRED` if unpaid) / READY / CANCELLED | restaurant | Kitchen board | `app/PlannedPage.jsx` (honest placeholder listing the supported actions) | F2 | E: driven through the API in tests | **GAP**: no restaurant order list or feed endpoint; F2 needs one agreed with the backend owners |
| Rider location pings | `POST /api/riders/{id}/location` | rider | Rider app | placeholder | F2 | E: driven through the API | — |
| Rider offers | `GET /api/riders/{id}/offers`, `POST …/accept`, `POST …/decline` (30 s DB deadline) | rider | Offer card with countdown | placeholder | F2 | E: accept driven through the API | — |
| Pickup and delivery | `POST /api/orders/{id}/status` PICKED_UP / DELIVERED (optional `assignment_id` / `offer_id` fence) | rider | Rider app | placeholder | F2 | E: driven through the API | — |
| Admin order lookup and tracking | `GET /api/orders/{id}`, `GET /api/orders/{id}/track` | admin | Look up any order by UUID; the full order page with live tracking; no pay button | `features/operations/OpsLookupPage.jsx`, `OrderPage.jsx` (`operator`) | F1 | E: admin opens a customer's order live | **GAP**: no admin order-list endpoint |
| Surge heatmap (H3) | `GET /api/admin/surge` (FEATURE_SURGE_HEATMAP; `enabled:false` when off) | admin | Control tower heatmap | — | F2 | — | Off in the evaluator baseline. Flags-on views go in a separate flags-on test set |
| Support assistant | `POST /api/support/ask` → SupportAnswer (resolution, intent, answer, evidence, tool_calls, mode, as_of) | customer, admin | Grounded support chat | — | F2 | — | — |
| Batching / VROOM (P5) | internal (dispatch); route proposals are not exposed over HTTP | — | Demo or evidence pages | — | F3 | — | No route or plan API. Anything shown in F3 will come from recorded evidence, not live data |
| Simulator and research evidence | artifacts (`artifacts/P3`, `artifacts/P5`) | — | Evidence pages | — | F3 | — | Read-only documents. No load can be launched from a browser |
| Runtime feature flags | none (environment variables at start-up) | — | — | — | GAP / N/A | — | No runtime flag API exists, and none is invented |
| Health and API docs | `GET /health/live`, `/health/ready`, `/docs`, `/openapi.json` | public | Footer link to the API docs | `AppShell.jsx`; proxied in `vite.config.js` | F1 | — | — |
| Metrics, DB, Redis, Prometheus | internal listeners only | — | — | — | N/A | — | Never exposed to public users |
| Minimal backend tracker page | `GET /track` (ADR D37) | — | Superseded for customers by this app; kept as the dependency-free fallback | — | unchanged | — | — |

## Observations recorded during F1 (backend not changed; it is frozen)

1. **Two names for the rider id.**
   - REST `Order.assignment.rider_id` vs the stream's `order_status.assignment.assigned_rider_id`. Both are in the source (`internal/application/orders/service.go`, `internal/application/tracking/tracking.go`).
   - The reducer accepts both. This is not a correctness defect, and there is no change request.
2. **The backend tracker page stops on any lifetime cap.**
   - `internal/transport/http/web/state.mjs` treats `LIFETIME_OR_TOKEN_EXPIRY` as final. A stream that only hit the maximum lifetime, with a still-valid token, therefore stops instead of resuming.
   - The new client resumes in that case. This is minor and optional: do not change the frozen backend for it.
3. **The idempotency gap in practice.** The frontend can't list orders, so it can't prove "exactly one order" by listing. The E2E proves it instead: the dropped-response order id equals the retried response's id, and the same `Idempotency-Key` was sent both times.
