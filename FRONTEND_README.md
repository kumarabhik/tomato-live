# Tomato Live web app (frontend)

This is an optional web client for the Tomato Live backend.

- **The backend does not need it.** The evaluator, the API and `/docs` work with or without the frontend, and nothing in the backend depends on it.
- **The backend is the authority.** It decides every order, payment, status, position and ETA. The frontend only displays and requests.

Batch F1 covers:

- Authentication (operator password login and evaluator demo access).
- The customer journey: browse, basket, idempotent checkout, demo payment, order details, cancellation and history.
- Live tracking: an authenticated stream, reconnect and resume, a map, and ETA freshness.

Batch F2 adds:

- **Kitchen** (`/kitchen`): the restaurant's order queue by stage, prep timers, payment and rider state, accept / mark ready / cancel only.
- **Rider** (`/rider`, mobile first): presence, capacity slots, offers with the database deadline, accept/decline, stops in the server's order with pickup and delivery confirmation, a route map labelled by geometry source, and location sharing (device or a labelled simulator) over the real session protocol.
- **Operations** (`/ops`): control tower with measured KPIs and a layered map, orders and riders tables, H3 surge heatmap and batching, system health from sanitized metrics.
- **Support chat** on the order page, grounded in `POST /api/support/ask`.
- Customer order history from the server instead of this browser.

Batch F3 adds:

- **Showcase** (`/showcase`, public):
  - **Guided journey:** one order through twelve server-confirmed steps, with the customer's live map, ETA and a labelled rider simulator.
  - **Feature scenarios:** idempotency, payment replay, offer expiry and the next rider, full capacity and the two-order route plan, rate limits, SSE recovery, grounded support and the H3 heatmap.
  - **Engineering evidence:** recorded results, each labelled by evidence class and source.
  - **Research and open source.**
- **Server-signed mock payment** for isolated demo deployments: `POST /api/demo/orders/{id}/pay` (ADR D43). The web app uses it first and falls back to the dev signer only when the route does not exist.
- **Deployment profiles:** the evaluator profile (`deploy/compose.prod.yaml`, every optional flag off) and a separate bonus demo overlay (`deploy/compose.demo.yaml`).

[FRONTEND_COVERAGE.md](FRONTEND_COVERAGE.md) maps every backend capability to the UI, its status and its tests.

## Run it locally

Prerequisites: Node 24, npm 11, a running backend (for example the `deploy/compose.yaml` stack on `127.0.0.1:8080`).

```bash
cd frontend
npm ci
npm run dev                      # http://127.0.0.1:5173
```

The browser talks to a single origin. Vite proxies `/api`, `/health`, `/openapi.json` and `/docs` to the backend, so no CORS setup is needed and the tracking stream passes through unbuffered.

| Variable | Default | Purpose |
|---|---|---|
| `TOMATO_BACKEND` | `http://127.0.0.1:8080` | Backend base URL for the proxy |
| `TOMATO_DEMO_WEBHOOK_SECRET` | unset (demo payment off) | Enables the operator-side demo payment signer. Set it to the backend's `PAYMENT_WEBHOOK_SECRET`, **only for an isolated EVAL_MODE deployment**. It stays in the Node process and is never sent to the browser |

How each kind of user gets in:

- **Demo access** (`/demo`) needs a backend with `EVAL_MODE=true`. It calls the evaluator hook `POST /api/eval/actors` and signs in with the real tokens it returns.
- **Operators** sign in at `/login` with an admin created by `tomato provision-admin --username <name>`. The password is read from `ADMIN_PASSWORD`.
- **Without EVAL_MODE**, the demo page says demo access is turned off.
- **Showcase** (`/showcase/journey`, `/showcase/scenarios`): "Create demo city" calls the same hook for a fresh cohort (2 customers, 5 kitchens, 4 riders), and every step runs as one of those accounts. The surge scenario also needs an operator sign-in. On a server without `EVAL_MODE` the page says the showcase is turned off.

## Architecture

```
frontend/
  index.html               theme pre-paint script, root
  server/demoPayment.js    Vite dev/preview middleware: POST /demo/payments (Node only)
  src/
    app/                   providers (TanStack Query, toasts), routes (role workspaces lazy-loaded), welcome/404
    components/            AppShell (responsive header, role nav, account sheet), shared UI primitives,
                           data tiles/freshness/tabs (data.jsx), WorkspaceMap (GeoJSON points/lines/H3 polygons)
    features/
      auth/                session store (sessionStorage), RequireRole guard, login, demo access
      customer/            demo catalogue, basket, checkout, order page, history
      tracking/            reducer (from state.mjs), useOrderTracking, LivePanel, TrackingMap
      kitchen/             order queue, stage logic and allowed actions (lanes.js)
      rider/               workspace, location session protocol, device/simulated location driver
      ops/                 control tower, orders, riders, surge & batching, system health, bounded data hooks
      support/             grounded support chat
      shared/              order/payment/presence vocabulary and map colours
    hooks/useTheme.js      shared light/dark/system theme store
    services/              api client + error mapping, jwt helpers, SSE parser, stream client, MapLibre loader
    styles/index.css       design tokens and components (Tailwind v4 @theme)
    utils/                 integer-cents money, checkout idempotency keys, server-anchored time, geo helpers
  tests/e2e/               Playwright suite + isolated real backend (stack.sh)
```

Design choices:

- **One API client** (`services/api.js`). It sends the bearer token in the header, maps the backend's single error envelope to `ApiError{status, code, requestId}`, and ends the session on any authenticated 401.
- **State:**
  - TanStack Query holds server state.
  - Zustand is used only where several distant components share client state: the session, the basket and the theme.
  - The backend's state is never copied into a store and treated as truth.
- **Tracking:**
  - `fetch` streaming with a WHATWG SSE parser copied from the backend's own tracker (`internal/transport/http/web/sse.mjs`, ADR D37).
  - A pure reducer adapted from `state.mjs`, which applies monotone versions and fences positions to the current assignment.
  - Bounded exponential backoff with jitter, `Last-Event-ID` resume, `Retry-After` support, a keepalive watchdog, and pause/resume on browser offline/online.
- **Money:** amounts are integer cents, and the order total is the exact sum of unit price × quantity. That makes it valid in both EVAL_MODE and normal mode.
- **Idempotency:** one `Idempotency-Key` per logical checkout, stored with a fingerprint of the canonical request body. A retry of the same basket reuses the key; a changed basket gets a new one.
- **Maps:**
  - MapLibre GL JS 6 is loaded lazily. Its worker is emitted as a Vite asset and registered with `setWorkerUrl`; without that, the map stays blank.
  - Tiles are OpenFreeMap vector tiles (positron/dark).
  - The customer map draws a dashed straight connection, captioned "for illustration, not a road route".
  - Rider and operations maps draw a solid road line only when `GET /api/riders/{id}/route` returns `geometry.source = osrm` from the server's self-hosted OSRM; otherwise a dashed line captioned "not a road route" with the server's reason.
- **Workspaces refresh, they are not pushed:** kitchen every 5 s, rider every 2 s, operations every 5–15 s, each with a freshness badge. Countdowns and ages are anchored to the server's clock (ADR D41).

## Security

- **Tokens** live in `sessionStorage` for the current tab only. They are never put in a URL, cookie, localStorage or log. The tracking stream sends the token in the `Authorization` header, and the backend refuses query-string tokens anyway.
- **Rider location-session tokens** are kept in memory only and used only for location pings. A 401 on one rotates or stops the location session; it never signs the rider out.
- **Operations data** comes only through the admin APIs (`/api/admin/overview`, `/riders`, `/surge`, `/metrics`). The browser never reaches Prometheus, the metrics listener, PostgreSQL or Redis, and no feature flag can be changed from the UI.
- **Demo payment on a deployment (F3, ADR D43)** goes through the backend route `POST /api/demo/orders/{id}/pay`, which exists only with `DEMO_PAYMENTS=true` and `EVAL_MODE=true`.
  - It accepts the order's owner only.
  - The server signs its own canonical body, using the stored total and the fixed event id `evt_demo_<order>`, and passes it through the unchanged webhook path. A replay is a duplicate.
  - It takes no input and returns no signature, so it is not a signing oracle.
- **No secrets in the browser bundle.** In dev and preview, the webhook secret is used only by the Node-side demo signer, which:
  - is disabled unless configured;
  - checks that the caller can read the order, using their own token;
  - pays the backend's stored total, never a browser-supplied amount;
  - uses one deterministic event id per order, so retries are fresh duplicates.
- **Role guards are presentation only.** The backend authorizes every call, and the UI has no client-side role switch. Switching demo identity swaps in another real backend-issued token.
- **Rendering:** no `dangerouslySetInnerHTML`. The map markers' `innerHTML` uses static SVG constants only.
- **Page cursors** from `GET /api/orders` and `GET /api/admin/riders` are signed and bound to the caller, role, endpoint, cohort and filters (ADR D42). The app treats them as opaque and only sends them back with the same filters; changing a filter restarts from page one.
- **Production packaging (prepared, not deployed; ADR D42):**
  - `deploy/Caddyfile` serves `frontend/dist` on the API's origin. Backend paths (`/api`, `/api/*`, `/health/*`, `/docs`, `/openapi.json`, `/track`, `/track/*`) are proxied first, so the SPA fallback never answers them; SSE is unbuffered.
  - `/demo/*` reports demo payments disabled. The demo signer exists only in the Vite dev and preview server.
  - The theme script is the same-origin `/theme-init.js`. The CSP is `script-src 'self'`, and `style-src 'self'` plus the two exact hashes of the toast library's injected `<style>`. There is no `'unsafe-inline'` or `'unsafe-eval'`.
  - `npm test` recomputes those hashes (`src/test/deployGuard.test.js`). `bash tests/deploy/caddy-check.sh` rehearses the packaging locally (127.0.0.1, plain HTTP) against the real `tomato-fe` API, including a real-browser CSP-violation check on every role page.

## Tests

```bash
cd frontend
npm test                         # Vitest: unit + component tests (fixtures; not live)
npm run lint:licenses            # direct dependency licenses against the allowlist
npm run build                    # production build

# Live end-to-end against a REAL backend (PostgreSQL + Redis + API + worker):
git -C .. archive <backend-sha> | docker build -t tomato:fe-f3 -   # exact backend commit (TOMATO_FE_IMAGE overrides)
bash tests/e2e/stack.sh up flags-off   # isolated compose project "tomato-fe", ports 18190/55590/56590
npx playwright install chromium        # first time only
npx playwright test                    # builds, serves `vite preview`, runs the suite
bash tests/e2e/stack.sh up flags-on    # same project, recreated with the optional features on
npx playwright test
npm run scan:secrets                   # bundle, reports and evidence must contain no secrets
bash tests/deploy/caddy-check.sh       # production Caddyfile + dist in front of tomato-fe (local only)
bash tests/e2e/stack.sh down           # removes only tomato-fe and its own volumes
```

About the live stack:

- `stack.sh` generates random per-stack secrets into `frontend/.e2e/stack.env` (gitignored, never printed) and provisions an operator account.
- It always runs with EVAL_MODE on.
  - **flags-off** (default): every optional feature flag off, the evaluator baseline.
  - **flags-on**: `compose.fe.flags.yaml` adds rate limiting, the surge heatmap (display; the assignment policy stays nearest), VROOM batching, a self-hosted OSRM on the synthetic grid from `deploy/osrm/make_grid.py` (no map data) and a private Prometheus. None of those services has a host port.
  - Specs read the server's start-up flags from `/api/admin/overview` and assert the matching behaviour, so the same suite runs in both profiles.
- It never touches the shared `tomato` dev stack.

What the live suite proves:

- **Customer journey:** idempotent retry after a lost response; demo payment to PAID; the kitchen and the rider driven through the real API; live status, rider position and ETA; browser offline/online; a real API container restart; delivery.
- **Ownership:** a second customer can neither view nor track the order.
- **Refunds:** a paid order is cancelled and then REFUNDED.
- **Payments:** a duplicate payment has no effect.
- **Admin:** sign-in, lookup, live follow, role refusal and sign-out.
- **Visual capture:** 1440, 1024 and 390 px, light and dark, with a no-horizontal-overflow assertion and real map markers (customer screens and, in `visual-f2.spec.js`, every workspace).
- **F2 journeys** (`f2-journey.spec.js`): order → pay → kitchen accepts and marks ready → rider accepts the offer → simulated movement with real pings → customer sees it live → pickup → delivery, all through the UIs; and two orders batched onto one capacity-2 rider, where pickup keeps both slots and each delivery frees one.
- **F3 showcase** (`f3-showcase.spec.js`):
  - **Guided journey:** all twelve steps at x10 simulator speed, then an independent re-read of DELIVERED and PAID, the freed slot, no remaining stop, and the accepted pings.
  - **Scenarios:**
    - idempotency, replay, SSE, expiry (409 `OFFER_EXPIRED`) and capacity (2 of 2) pass;
    - rate limit passes with the flag on and is "unavailable" with it off;
    - support is observed;
    - surge is unavailable without an operator, then observed or unavailable per flag.
  - **Evidence and research pages:** render with no console errors.
- **F3 visual QA** (`visual-f3.spec.js`): every showcase page and every workspace at 1440, 1024 and 390 px with no horizontal overflow (the failure names the offending elements); keyboard operation of the showcase; compressed JPEG captures in `artifacts/frontend/F3/screens/`.
- **F2 access** (`f2-access.spec.js`): role scoping, redaction, cohort isolation, validation (including malformed query encoding) and pagination bounds of the read APIs, payment-gated acceptance, unauthorized access, decline/expiry refusals, sanitized metrics, and rate-limit feedback (flags-on only).

## Known limitations (backend gaps, stated in the UI)

- **No catalogue API.** Kitchens and menus are labelled demo content, bound to real restaurant actors.
- **No push channel for kitchens, riders or operators.** Their views refresh on a timer and show when they were last updated.
- **Road geometry needs a self-hosted OSRM.** Without one, rider and operations maps draw labelled straight lines; the customer map always does.
- **Device location is foreground-only.** Browsers pause it in the background; the simulator is labelled as simulated.
- **No customer self-signup and no token revocation.**
- **Demo payment** exists only in dev/preview when the operator enables the signer, or on a demo deployment with `DEMO_PAYMENTS=true` (never in the evaluator profile).
- **Showcase evidence is recorded, not live.** The evidence and research pages show committed results with their sources. Only the journey and scenarios call the server.

## Third-party code and assets

See `THIRD_PARTY_NOTICES.md` (frontend section) and `frontend/public/photos/CREDITS.md`. Food photos are from Unsplash under the Unsplash License. Map data is © OpenStreetMap contributors (ODbL), with tiles by OpenFreeMap and styles from OpenMapTiles; attribution is shown on the map.
