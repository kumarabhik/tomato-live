# Frontend coverage of backend capabilities

This document maps each backend capability to the frontend: which endpoint or event it uses, which role, where it appears in the UI, its status, and the test that verifies it.

- **Scope:** frontend batches F1 and F2.
- **Backend:** F1 used `integration/p1` @ `e84ec41`. F2 adds the role-scoped read APIs of ADR D40 (branch `frontend/f2`, OpenAPI `0.6.0-f2` in `api/openapi.json`). No evaluator route or shape changed.
- **Frontend:** branch `frontend/f2`. The commits are recorded in `artifacts/frontend/F1/README.md` and `artifacts/frontend/F2/README.md`.

Every endpoint and field below exists in `api/openapi.json` or in the Go source. No endpoint or field was invented. Where the backend has no API for something, the row says so; the UI states the gap rather than faking data.

## Status values

| Status | Meaning |
|---|---|
| **F1** / **F2** | Built and verified in that batch |
| **F3** | Planned for that batch; not built |
| **GAP** | The backend has no API for it; the UI states the gap |
| **N/A** | Deliberately not exposed in a browser (security or ops) |

## Test labels

| Label | What it is | Location |
|---|---|---|
| **U** | Vitest unit test | `frontend/src/**/*.test.js` |
| **C** | Component test with a scripted fetch (fixtures, not live) | `frontend/src/app/app.test.jsx` |
| **C2** | F2 component test with a scripted fetch | `frontend/src/app/f2.test.jsx` |
| **E** | Playwright end-to-end test against a real backend: PostgreSQL, Redis, API and worker, EVAL_MODE on. Run twice: **flags off** (evaluator baseline) and **flags on** (rate limit, surge heatmap, VROOM batching, self-hosted OSRM, private Prometheus) | `frontend/tests/e2e/*.spec.js` |
| **G** | Go integration test on real PostgreSQL/Redis (and real OSRM where noted) | `tests/integration/reads_test.go` |

## Authentication, roles, sessions

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Password login | `POST /api/auth/login` → `LoginResponse{token,token_type,expires_at,actor_id,role}` | admin (the backend provisions only admins: `tomato provision-admin`) | Operator sign-in, routing by the role the server returns | `features/auth/LoginPage.jsx` | F1 | C: login routes by server role; credential error shown. E: `admin.spec.js` (real provisioned admin, wrong password refused) | No customer, restaurant or rider self-signup (**GAP**: no endpoint). `LOGIN_BUSY` (503) is mapped to a message but not exercised live |
| Demo actors (evaluator hook) | `POST /api/eval/actors` (EVAL_MODE only; 404 otherwise) | none (no auth, by contract) | "Open a demo city": a fresh cohort of 2 customers, 5 kitchens and 4 riders (capacity 2). The user acts as the real returned identities. Labelled "Evaluator demo mode · Test hook · not for production" | `features/auth/DemoAccessPage.jsx` | F1 | C: cohort request shape, sign-in as a returned token, 404 shows "turned off". E: every journey creates a cohort | Demo mode depends on EVAL_MODE. A non-eval deployment shows demo access as unavailable |
| Session storage and expiry | JWT `exp` / `expires_at` | all | Token in `sessionStorage` only, never in a URL, cookie or localStorage. Automatic sign-out at expiry. Expired sessions are dropped with a notice | `features/auth/session.js`, `components/AppShell.jsx` | F1 | U: `jwt` helpers. C: expired session redirects with a notice. E: the admin test checks the URL never carries a token | The client reads JWT claims for display only; the backend verifies every request |
| Authorization errors and 401 recovery | error envelope `{error:{code,message,request_id,details}}` | all | One API client maps codes to messages, shows a request reference, and ends the session on any authenticated 401 | `services/api.js`, `services/errors.js`, `components/ui.jsx` (`ErrorNote`) | F1 | U: envelope mapping, 401 handler, network failure. C: 401 → sign-in with the "unauthorized" notice | — |
| Protected routes and role navigation | — | all | `RequireRole` guard and per-role navigation. A wrong role gets an explanation, and the backend still refuses | `features/auth/RequireRole.jsx`, `app/routes.jsx` | F1 | C: signed-out redirect; wrong role shown without any backend call. E: admin refused `/customer` | There is no client-side role switch. Switching demo identity swaps to another real token |
| Logout | — (stateless JWT) | all | Clears the session and cached queries | `AppShell.jsx` | F1 | E: `admin.spec.js` sign out, then guarded | The backend has no token revocation endpoint; a copied token stays valid until it expires |
| Rider session-aware tokens | `POST /api/riders/{id}/session` → `{token, session_epoch, expires_at}` | rider | "Start sharing" opens a location session. The session token is kept in memory only and used only for pings; a 401 on it never signs the rider out | `features/rider/locationSession.js` | F2 | U/C2: seq increments, stale sample skipped, recovery rotates once, superseded stops without sign-out. E: simulated sharing in both journeys | Reloading the page ends sharing (by design: the token is not stored) |

## Customer ordering

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Restaurant and menu catalogue | none | customer | Demo catalogue: 5 kitchens with menus and licensed photos, each bound by position to a real restaurant actor in the cohort. Labelled "Demo catalogue". Search, cuisine and vegetarian filters | `features/customer/catalog.js`, `BrowsePage.jsx`, `RestaurantPage.jsx` | F1 (demo content) | C: filters; replace-basket confirmation. E: search and order from the catalogue | **GAP**: no catalogue or menu API. No ratings, distances or delivery times are shown, because the backend has none and all hook kitchens share one coordinate |
| Basket | — | customer | One-kitchen basket in integer cents, bound to the customer actor | `features/customer/cart.js`, `CartSummary.jsx` | F1 | C: add/quantity; replace-basket dialog | — |
| Create order (idempotent) | `POST /api/orders` + `Idempotency-Key`; replay header `Idempotent-Replayed: true`; 409 `IDEMPOTENCY_KEY_CONFLICT` | customer | One key per logical checkout, stored with a fingerprint of the canonical body, reused on retry and rotated when the basket changes. The total is the exact sum of unit price × quantity, so it is valid outside EVAL_MODE too | `CheckoutPage.jsx` (`buildOrderBody`), `utils/idempotency.js`, `utils/money.js` | F1 | U: key reuse and rotation; exact cents. C: a network failure then retry sends the **same** key. E: the first response is dropped after the backend created the order; the retry gets the same order id (`journey.spec.js`) | — |
| Drop-off | `dropoff` (optional); the server falls back to the customer's seeded location (`dropoff_source`) | customer | "My saved address" (omit `dropoff`) or a pin dropped on the map | `CheckoutPage.jsx`, `DropoffPicker.jsx` | F1 | C/E: the saved-address path. The pin path is built but has no live test | There are no saved-address or geocoding endpoints, so coordinates come only from the map |
| Order details | `GET /api/orders/{id}` | customer (owner), admin | Status, timeline timestamps, items, total, promised time, cancel reason | `features/customer/OrderPage.jsx` | F1 | C/E: status, total and items rendered from the backend | — |
| Order history | `GET /api/orders` (customer scope: own orders, newest first, keyset `next_cursor`) | customer | Active and past orders from the server, "Load older orders" | `OrdersPage.jsx` (`history.js` now only maps an order to a catalogue photo) | F2 | E: a delivered order is listed as past (`journey.spec.js`, `f2-journey.spec.js`); G: role scoping and pagination | — |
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

## Restaurant workspace (`/kitchen`)

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Incoming order queue | `GET /api/orders?active=true&limit=100` (restaurant scope: own kitchen only; no customer id, no drop-off) | restaurant | Stages: awaiting payment, new (paid), preparing, ready/finding a rider, rider assigned, picked up; plus completed/cancelled history (`status=DELIVERED,CANCELLED`, paginated). Refresh every 5 s with freshness badge and manual refresh; search by order number or item; stage filter | `features/kitchen/KitchenPage.jsx`, `lanes.js` | F2 | U: lanes from server state. C2: queue renders, unpaid has no accept. E: both journeys; G: scoping/redaction | Refreshed, not pushed (no restaurant event stream exists). Shows the oldest 100 active orders and says so if there are more |
| Accept, ready, cancel | `POST /api/orders/{id}/status` ACCEPTED (409 `PAYMENT_REQUIRED` when unpaid) / READY / CANCELLED | restaurant | Only the legal transitions are offered; cancel asks for confirmation and explains the refund. **There is no pickup or delivery control**: the rider's app confirms those | `lanes.js` (`actionsFor`), `KitchenPage.jsx` | F2 | U: no PICKED_UP/DELIVERED ever offered; accept only when PAID. C2: accept posts `{status:"ACCEPTED"}`. E: accept and ready through the UI; API check `PAYMENT_REQUIRED` and 403 for PICKED_UP (`f2-access.spec.js`) | — |
| Prep timer, order age, payment, rider | `prep_due_at`, `created_at`, `payment_status`, `assignment`, `pending_offer_expires_at` | restaurant | Prep due/overdue from the server's `prep_due_at`; ages anchored to the server's `as_of`; payment pill; "offered to a rider, answer due in N s" from the DB deadline; assigned rider (short id) | `KitchenPage.jsx` | F2 | U: prep overdue. E: prep timer visible after accept | Rider identity is a short id only (no rider names exist) |
| Detail panel | same list row | restaurant | Items, totals, timeline, rider, actions; states that customer details aren't shared | `KitchenPage.jsx` (`OrderDetail`) | F2 | visual QA | — |

## Rider workspace (`/rider`, mobile first)

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Overview | `GET /api/riders/{id}/overview` (rider-self only): presence, session, slots, pending offers, assignments, route plan | rider | Polled every 2 s; freshness badge | `features/rider/RiderPage.jsx` | F2 | C2, E, G | Polling (no rider event stream exists) |
| Presence | `presence{state ONLINE/OFFLINE/UNKNOWN/UNAVAILABLE, heartbeat_age_seconds, good_fix_age_seconds, position, dispatchable, not_dispatchable_reason, seed_only}` | rider | UNKNOWN is explained as "no evidence", never offline; UNAVAILABLE as "presence store unreadable"; seed positions labelled | `PresenceCard` | F2 | C2: UNKNOWN shown as unknown. E: ONLINE after sharing | — |
| Capacity and slots | `slots[{slot_no, state FREE/RESERVED/ASSIGNED, order_id}]`, `free_slots`, `capacity` | rider | Slot tiles; "a slot stays taken from acceptance until delivery, including after pickup" | `CapacityCard` | F2 | E: pickup keeps the slot, delivery frees it (single order and two-order batch) | — |
| Offers | `offers[{offer_id, order_id, expires_at, expires_in_seconds, restaurant_name, pickup, dropoff, item_count}]`; `POST …/offers/{id}/accept` (409 `OFFER_EXPIRED` / `OFFER_DECLINED` / `ASSIGNMENT_ENDED`), `POST …/decline` (`{state: DECLINED|EXPIRED}`) | rider | Countdown = database `expires_in_seconds` minus local time since the response (no client clock); accept hidden once the server deadline passed; server refusals explained and the view reconciled | `OffersSection` | F2 | C2: deadline shown, expired disables accept, OFFER_EXPIRED explained. E: accept (both journeys), decline then accept → 409 `OFFER_DECLINED`, re-offer expiry → 409 `OFFER_EXPIRED` (`f2-access.spec.js`) | Distances on offers are labelled straight-line |
| Route, stops, pickup and delivery | `route{route_version, stops[{position, type PICKUP/DROPOFF, order_id, lat, lng}]}`; `GET /api/riders/{id}/route` → `geometry{source osrm|none, reason, origin, coordinates, distance_m, duration_s}`; `POST /api/orders/{id}/status` PICKED_UP/DELIVERED with the `assignment_id` fence | rider | Stops in the server's order; confirm pickup/delivery on the stop; map with a **solid line only for an OSRM road route** (caption says so, with distance and duration) and otherwise a dashed line captioned "not a road route" with the server's reason; "How these orders were planned" shows `plan.planner` (baseline FIFO / exact / VROOM) and outcome exactly as reported | `RouteSection` | F2 | E: single order; two-order batch with 4 stops, OSRM caption in flags-on, planner label; G: geometry labels and real OSRM | No turn-by-turn navigation |
| Location sharing | `POST /api/riders/{id}/location {lat, lng, seq, accuracy?}` with the session token; errors STALE_LOCATION_SAMPLE, SESSION_SUPERSEDED, SESSION_RECOVERY_REQUIRED, SESSION_REQUIRED, LOCATION_UNAVAILABLE, RATE_LIMITED | rider | Two labelled sources: **device location** (foreground only; "not reliable background GPS") and **simulation** (labelled "Simulated"; moves along the server's route and sends real authorized pings; no accuracy claimed). Epoch, sequence, accepted/ignored counts and last ack shown | `locationSession.js`, `useLocationDriver.js`, `simulation.js` | F2 | U: simulation halts at the stop and follows OSRM geometry only from the rider's position; protocol tests. E: both journeys | Simulation needs a starting point (server position or a first stop) |

## Operations workspace (`/ops`)

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Control tower KPIs | `GET /api/admin/overview?window=15m|1h|6h|24h&cohort=` | admin | Awaiting acceptance (oldest), ready unassigned, past promise, ready→assigned p50/p95, riders online/dispatchable, slots in use, delivered/late, cancelled, unpaid, jobs due/lag/retrying/dead, offline revokes; workload and offer-state charts; delay reasons; server notes | `features/ops/ControlTowerPage.jsx` | F2 | E: `admin.spec.js`; G: overview measured | Presence counts sampled when riders exceed 5000 (stated) |
| Live map with layers | `GET /api/orders?active=true` (≤3 pages), `GET /api/admin/riders` (≤5 pages), `GET /api/admin/surge` | admin | Orders by status, riders by presence, optional surge cells; click for details; legend in text | `ControlTowerPage.jsx`, `components/WorkspaceMap.jsx` | F2 | visual QA | Bounded: says when more orders exist |
| Exceptions | active order timestamps | admin | Past promise, ready without rider > 2 min, paid not accepted > 5 min (thresholds labelled as display choices) | `ControlTowerPage.jsx` | F2 | visual QA | — |
| Orders table | `GET /api/orders` (admin: all, `status`, `active`, `since`, `cohort`, keyset paging with signed, request-bound cursors, ADR D42) | admin | Filters, time range, cohort, load more, open by id (replaces the F1 lookup page) | `OpsOrdersPage.jsx` | F2 | E: new order listed and opened; G: cursor reuse across user, role, endpoint, cohort and filters refused | A filter change restarts paging |
| Riders table and route | `GET /api/admin/riders`, `GET /api/riders/{id}/route` (admin-readable) | admin | Presence, last ping, slots, stops, eligibility; selected rider's route map | `OpsRidersPage.jsx` | F2 | E: `admin.spec.js`; G | — |
| Surge heatmap (H3) | `GET /api/admin/surge` | admin | H3 cell polygons (h3-js), ordinal blue by level, zero-supply emphasis, table, freshness, resolution, limits, skipped counts, assignment policy. Says surge never changes prices. Disabled state explains the start-up flag; no toggle | `SurgePage.jsx`, `surgeCells.js` | F2 | U: valid cells drawn, invalid counted. C2: disabled state. E: flags-on enabled, flags-off disabled | — |
| Batching and route engine | `GET /api/admin/overview` → `batching{proposals_in_window[{engine,outcome,count}], engine_fallbacks_in_window, matrix_osrm_in_window, matrix_heuristic_in_window}`, `features` | admin | Read-only server configuration and proposal outcomes; per-rider planner in the rider route views | `SurgePage.jsx` (`Batching`) | F2 | E: `admin.spec.js` | — |
| System health | `GET /api/admin/metrics` (allowlisted process summary + 13 fixed server-side Prometheus queries) | admin | Dispatch rate, ready→assigned p95, queue lag, worker results, DB failures, SSE, rate limiting, planner p95 and fallbacks, offers, presence age-outs, delays; process counters; "not configured" / "unreachable" states | `HealthPage.jsx` | F2 | E: flags-on `prom-on`, flags-off `prom-off`; API: no secrets in the response | Historical benchmarks stay in evidence artifacts (F3), never mixed with live values |

## Support

| Capability | Endpoint / event | Role | Frontend feature | Page / component | Status | Verification | Limitations |
|---|---|---|---|---|---|---|---|
| Grounded support chat | `POST /api/support/ask {order_id, question}` → `SupportAnswer{answer, mode provider|deterministic_fallback|deterministic, provider, model, fallback_reason, evidence, tool_calls, unverifiable_claims, as_of}` | customer (owner), admin | On the order page. Suggested questions; ≤2000 characters checked before sending; 20 s timeout; mode badge (AI / fallback / rules); evidence and only the tool calls the server reported; unverifiable claims stated; rate-limit, unavailable and invalid-input messages | `features/support/SupportChat.jsx` | F2 | C2: fallback labelled, tool calls exactly as returned, 429 retry delay, over-long refused. E: visual QA answer | No separate chatbot; answers only from the server |

## Not exposed in the browser

| Capability | Status | Why |
|---|---|---|
| Runtime feature flags | GAP / N/A | Start-up environment only; shown read-only, never toggled |
| Metrics listener, Prometheus, DB, Redis | N/A | Internal only; the browser reads the sanitized `/api/admin/metrics` |
| Simulator and research evidence, load tests | F3 | Read-only documents; no load can be launched from a browser |
| Health and API docs | F1 | Footer link to `/docs` |
| Demo payment signer behind the production Caddy | N/A | `/demo/*` answers `DEMO_PAYMENTS_DISABLED`; the signer exists only in the Vite dev and preview server (ADR D42) |
| Minimal backend tracker page `GET /track` (ADR D37) | unchanged | Kept as the dependency-free fallback |

## Observations recorded during F1 (backend not changed; it is frozen)

1. **Two names for the rider id.**
   - REST `Order.assignment.rider_id` vs the stream's `order_status.assignment.assigned_rider_id`. Both are in the source (`internal/application/orders/service.go`, `internal/application/tracking/tracking.go`).
   - The reducer accepts both. This is not a correctness defect, and there is no change request.
2. **The backend tracker page stops on any lifetime cap.**
   - `internal/transport/http/web/state.mjs` treats `LIFETIME_OR_TOKEN_EXPIRY` as final. A stream that only hit the maximum lifetime, with a still-valid token, therefore stops instead of resuming.
   - The new client resumes in that case. This is minor and optional: do not change the frozen backend for it.
3. **The idempotency gap in practice.** The frontend can't list orders, so it can't prove "exactly one order" by listing. The E2E proves it instead: the dropped-response order id equals the retried response's id, and the same `Idempotency-Key` was sent both times.
