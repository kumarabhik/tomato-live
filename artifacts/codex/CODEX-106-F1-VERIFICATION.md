# CODEX-106 independent F1 verification and F2 read-API review

Date: 2026-12-24 (Asia/Calcutta)

## Immutable scope

- Frontend implementation: `078ef5c` on `frontend/f1`.
- Frontend evidence checkout: `3b75cce`.
- Verification worktree: detached from `3b75cce`, then branch
  `codex/frontend-f1-verification`.
- Claude's `frontend/f1` worktree was not modified.
- The backend reference in the F1 evidence is `integration/p1 @ e84ec41`.

## Independent F1 verification

The committed F1 evidence was read in full, including the coverage matrix,
workflow tests, screenshots, E2E report, build logs, license log and secret
scan notes. The source checkout was then installed and tested independently.

| Command | Result |
|---|---|
| `npm ci` | exit 0; 209 packages added, 0 vulnerabilities |
| `npm run build` | exit 0; Vite production build succeeded |
| `npx vitest run --pool=threads --maxWorkers=1` | exit 0; 7 files, 57/57 tests passed |
| `npm run lint:licenses` | exit 0; all 21 direct dependencies matched the allowlist |

The first default Vitest invocation was not counted as a test result: six fork
workers timed out during local startup while one file passed. The serial/single-
worker rerun passed all 57 tests, so this was recorded as a host worker-resource
issue rather than hidden or retried as a false green.

The 57-test suite independently covers the requested workflows at the frontend
logic/component level:

- checkout body construction, exact-cent money and idempotency-key reuse/
  rotation after a dropped response;
- demo payment HMAC/body validation, caller-token forwarding, backend refusal,
  and the rule that an acknowledgement does not itself mark an order PAID;
- SSE parsing, monotone versions, assignment fencing, `Last-Event-ID`, retry
  and offline/online behavior, terminal handling, and session expiry/401
  recovery;
- role guards and login routing.

The F1 evidence's real-backend Playwright run was also inspected: it reports
6/6 passed against isolated PostgreSQL/Redis/API/worker, including the dropped
checkout response, PAID/refund workflows, admin lookup, live SSE, API restart
reconnect, cross-customer 404 privacy, and query-token refusal. I did not rerun
that Docker/browser suite against the existing `tomato-fe` stack because it
contains an intentional `docker restart tomato-fe-api-1` step and that stack is
owned by the frontend implementation work; restarting it would create avoidable
contention. The independent unit/component run and the committed live evidence
are therefore reported separately.

## Secret/publication verification

Scans over the committed tree and publishable `artifacts/` found:

- no generated `whsec_fe_*`, JWT, database-password or admin-password values;
- zero JWT-shaped strings in `artifacts/` and frontend source/evidence;
- no concrete values from the prior uncommitted Playwright report leak.

Matches remaining in the source are expected non-secret material only: variable
names and generated-secret templates in `tests/e2e/stack.sh`, `.env.example`
files, documentation, and the evaluator contract's explicitly documented
`whsec_aiopen_r2_test` identifier. The F1 fix that removed the Playwright
report's serialized `webServer.env` secret is present in `078ef5c`/`3b75cce`.

## Review of proposed F2 additive read APIs

F1 itself does not implement these APIs. The current checkout still honestly
labels the catalogue, customer order list, restaurant incoming-order list,
rider workspace and admin order list as backend gaps. The following contract is
the minimum safe shape for F2.

### Common rules

1. Keep all existing evaluator routes and response shapes unchanged. Add new
   paths only; do not make the frontend infer lists by guessing IDs or scraping
   SSE.
2. Derive the subject from the verified JWT. Never accept `customer_id`,
   `restaurant_id`, `rider_id` or `admin_id` as an authorization selector. A
   path ID may identify the resource, but must equal the authenticated owner
   where the route is owner-scoped.
3. Return the same nonexistence response for an unauthorized resource as for an
   unknown resource (`404` under the existing contract). Do not expose whether
   another customer, restaurant or rider has an order.
4. Use bounded opaque cursors, not unbounded offset pagination. The cursor must
   bind to subject, endpoint, filters, sort direction and deployment/cohort
   scope; reject a cursor used with different filters. Use a stable key such as
   `(created_at,id)` and a hard limit (recommended default 25, maximum 100).
   Do not return an unbounded `total` count.
5. Return summary DTOs from list endpoints. Do not include webhook signatures,
   tokens, customer dropoff coordinates, unrelated route stops, or private SSE
   fields. Detail and tracking authorization remains enforced by the existing
   `GET /api/orders/{id}` and `/track` policies.
6. Enforce authorization and cohort scope in the SQL query/transaction, not in
   a frontend filter. Parameterize all predicates. Add negative tests with two
   customers, two restaurants and two riders in distinct eval cohorts.
7. Keep normal mode and `EVAL_MODE` behavior compatible: no hidden auth header,
   no changed actor-hook shape, no geofence invented for evaluator traffic, and
   no requirement that an optional frontend feature be enabled for the backend
   evaluator.

### Proposed endpoint matrix

| Workspace | Safe additive route | Authorization and isolation | Pagination/privacy requirements |
|---|---|---|---|
| Customer | `GET /api/orders?status=&cursor=&limit=` | `customer_id = JWT subject`; never trust a customer query parameter | Own order summaries only; no other customer/order existence, no unrelated stops or rider location; stable created/id cursor |
| Restaurant | `GET /api/restaurants/{id}/orders?status=&cursor=&limit=` or, preferably, `GET /api/restaurant/orders?...` with subject-derived restaurant | restaurant role and actor/restaurant row must match; orders filtered by stored `restaurant_id`; do not use cohort alone as ownership | Incoming orders for that restaurant only; expose item/status/paid/prep fields needed for kitchen actions, not customer dropoff or rider live location; cursor bound to restaurant and status |
| Rider | `GET /api/riders/{id}/assignments?state=&cursor=&limit=` | rider role and path ID must equal JWT subject; current/historical assignment rows must belong to that rider | Own offers/assignments and own route stops only; route stops for other orders carried by this rider may be visible only as operationally necessary, with no unrelated customer PII; fence current actions with assignment/offer ID |
| Admin | `GET /api/admin/orders?status=&restaurant_id=&customer_id=&cursor=&limit=` | admin role only; audit-log reads and bind filters to the authenticated admin request | Explicitly broad operational view, but bounded and redacted; never return tokens, webhook material or secrets; filters must not silently cross deployment/cohort boundaries unless the admin contract explicitly permits that scope |
| Catalogue (if F2 needs real data) | `GET /api/restaurants?cursor=&limit=` and a restaurant menu subresource | Public fields only, or authenticated customer access if the product chooses that contract; no actor token leakage | Stable public IDs and menu/currency fields only; do not fabricate ratings, distance or ETA; no cross-cohort evaluator assumptions |

### Required regression coverage before F2 is accepted

- customer A cannot list or page into customer B's orders;
- restaurant A cannot read restaurant B's incoming orders, including by changing
  a cursor or status filter;
- rider A cannot read rider B's assignments or route stops;
- non-admin roles cannot call the admin list; admin reads are audited;
- cursors cannot be replayed under another subject, endpoint or filter;
- page boundaries do not duplicate or skip rows when equal timestamps occur;
- list DTOs contain no bearer token, webhook secret, customer dropoff for the
  wrong role, or private SSE location fields;
- existing evaluator smoke, order detail, offers, payment and SSE contract
  tests remain byte/authorization compatible.

## Disposition

CODEX-106: **VERIFIED for F1; F2 API review complete, implementation not
approved by this memo.** F1 is safe to carry forward at its immutable revision.
F2 should implement the smallest owner-filtered, cursor-paginated read surface
above and add real PostgreSQL authorization/isolation tests before frontend
workspace UI is connected.

