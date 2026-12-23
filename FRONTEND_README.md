# Tomato Live web app (frontend)

This is an optional web client for the Tomato Live backend.

- **The backend does not need it.** The evaluator, the API and `/docs` work with or without the frontend, and nothing in the backend depends on it.
- **The backend is the authority.** It decides every order, payment, status, position and ETA. The frontend only displays and requests.

Batch F1 covers:

- Authentication (operator password login and evaluator demo access).
- The customer journey: browse, basket, idempotent checkout, demo payment, order details, cancellation and history.
- Live tracking: an authenticated stream, reconnect and resume, a map, and ETA freshness.

The restaurant, rider and operations workspaces are planned for F2. [FRONTEND_COVERAGE.md](FRONTEND_COVERAGE.md) maps every backend capability to the UI, its status and its tests.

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

## Architecture

```
frontend/
  index.html               theme pre-paint script, root
  server/demoPayment.js    Vite dev/preview middleware: POST /demo/payments (Node only)
  src/
    app/                   providers (TanStack Query, toasts), routes, welcome/404/planned pages
    components/            AppShell (responsive header, role nav, account sheet), shared UI primitives
    features/
      auth/                session store (sessionStorage), RequireRole guard, login, demo access
      customer/            demo catalogue, basket, checkout, order page, history
      tracking/            reducer (from state.mjs), useOrderTracking, LivePanel, TrackingMap
      operations/          admin order lookup
    hooks/useTheme.js      shared light/dark/system theme store
    services/              api client + error mapping, jwt helpers, SSE parser, stream client, MapLibre loader
    styles/index.css       design tokens and components (Tailwind v4 @theme)
    utils/                 integer-cents money, checkout idempotency keys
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
  - The backend exposes no route geometry. The only line drawn is a dashed straight connection, captioned "for illustration, not a road route".

## Security

- **Tokens** live in `sessionStorage` for the current tab only. They are never put in a URL, cookie, localStorage or log. The tracking stream sends the token in the `Authorization` header, and the backend refuses query-string tokens anyway.
- **No secrets in the browser bundle.** The webhook secret is used only by the Node-side demo signer, which:
  - is disabled unless configured;
  - checks that the caller can read the order, using their own token;
  - pays the backend's stored total, never a browser-supplied amount;
  - uses one deterministic event id per order, so retries are fresh duplicates.
- **Role guards are presentation only.** The backend authorizes every call, and the UI has no client-side role switch. Switching demo identity swaps in another real backend-issued token.
- **Rendering:** no `dangerouslySetInnerHTML`. The map markers' `innerHTML` uses static SVG constants only.
- **Production CSP:** `index.html` has one small inline script that applies the theme before first paint. A strict CSP would need its hash; nothing is published yet (F3 deployment packaging).

## Tests

```bash
cd frontend
npm test                         # Vitest: unit + component tests (fixtures; not live)
npm run lint:licenses            # direct dependency licenses against the allowlist
npm run build                    # production build

# Live end-to-end against a REAL backend (PostgreSQL + Redis + API + worker):
git -C .. archive <backend-sha> | docker build -t tomato:fe-f1 -   # exact backend commit
bash tests/e2e/stack.sh up       # isolated compose project "tomato-fe", ports 18190/55590/56590
npx playwright install chromium  # first time only
npx playwright test              # builds, serves `vite preview`, runs the suite
bash tests/e2e/stack.sh down     # removes only tomato-fe and its own volumes
```

About the live stack:

- `stack.sh` generates random per-stack secrets into `frontend/.e2e/stack.env` (gitignored, never printed) and provisions an operator account.
- It runs with EVAL_MODE on and **all optional feature flags off**. F1 has no flags-on tests; they will live in a separate set in F2.
- It never touches the shared `tomato` dev stack.

What the live suite proves:

- **Customer journey:** idempotent retry after a lost response; demo payment to PAID; the kitchen and the rider driven through the real API; live status, rider position and ETA; browser offline/online; a real API container restart; delivery.
- **Ownership:** a second customer can neither view nor track the order.
- **Refunds:** a paid order is cancelled and then REFUNDED.
- **Payments:** a duplicate payment has no effect.
- **Admin:** sign-in, lookup, live follow, role refusal and sign-out.
- **Visual capture:** 1440, 1024 and 390 px, light and dark, with a no-horizontal-overflow assertion and real map markers.

## Known limitations (backend gaps, stated in the UI)

- **No catalogue API.** Kitchens and menus are labelled demo content, bound to real restaurant actors.
- **No order-list endpoints.** Customer history shows only orders placed from this browser, and operators look orders up by id.
- **No route geometry.** The map draws a straight illustrative line only.
- **No customer self-signup and no token revocation.**
- **Demo payment** exists only in dev/preview, and only when the operator enables it.

## Third-party code and assets

See `THIRD_PARTY_NOTICES.md` (frontend section) and `frontend/public/photos/CREDITS.md`. Food photos are from Unsplash under the Unsplash License. Map data is © OpenStreetMap contributors (ODbL), with tiles by OpenFreeMap and styles from OpenMapTiles; attribution is shown on the map.
