# Frontend batch F1: evidence

Status: **VERIFIED locally.** Not deployed or published. Waiting for user approval; F2 and F3 not started.

## Versions under test

| Item | Value |
|---|---|
| Backend commit | `e84ec41016179fcfafd141722fe07be80f36e886` (`integration/p1`; this batch does not change the backend) |
| Backend image | `tomato:fe-f1` = `sha256:cab30106ad8e1a2a6ef9a9b759111374f83cbe386c4d843046e1fac4ffe8dfb9`, built with `git archive e84ec41 \| docker build -` (label `org.opencontainers.image.revision=e84ec41…`) |
| Frontend code commit | `078ef5c` on branch `frontend/f1` (after `15894de`) |
| Toolchain | Node v24.5.0, npm 11.5.1, Playwright 1.66.1 (Chromium headless shell v1260), Vitest 5.1.2, Vite 8.4.5 |
| Backend for E2E | Isolated compose project `tomato-fe` (PostgreSQL 17.2, Redis 7.4.2, migrate, api, worker): API `127.0.0.1:18190`, migrations `{1..9}`, `EVAL_MODE=true`, **all optional feature flags off**, random per-stack secrets in `frontend/.e2e/stack.env` (gitignored, never printed), operator account provisioned by the real CLI. The shared `tomato` dev stack was not touched |

## Commands and exit codes (final run at `078ef5c`, fresh stack)

| Command (in `frontend/`) | Exit | Result | Log |
|---|---|---|---|
| `bash tests/e2e/stack.sh down` then `up` | 0 / 0 | backend ready, image `sha256:cab30106ad8e` | `logs/stack-down.log`, `logs/stack-up.log` |
| `npm ci` | 0 | lockfile install | `logs/npm-ci.log` |
| `npx vite build` | 0 | production build | `logs/build.log` |
| `npx vitest run` | 0 | **7 files, 57/57 tests passed** | `logs/vitest.log` |
| `node scripts/licenses.mjs` | 0 | 21 direct dependencies, all on the allowlist | `logs/licenses.log` |
| `npx playwright test` | 0 | **6/6 passed** against the real backend | `logs/playwright.log`, `logs/e2e-results.json` |

## What the tests prove

**Vitest (unit and component, with fixtures; not live):**

- SSE parser: chunking, CR/LF/CRLF, comments, ids.
- Tracking reducer:
  - monotone versions and duplicate counting;
  - assignment fence and reassignment;
  - stale/ETA interplay and rough basis;
  - terminal clearing and final `stream_end`;
  - REST seed.
- Stream client:
  - token in the header and never in the URL;
  - `Last-Event-ID` resume;
  - backoff 1 → 2 → 4 → 8 → 15 → 15 s with jitter bounds;
  - `kick`, terminal stop, and 401/403/404 stops;
  - expired token never connects;
  - REVOKED is final while a lifetime cap resumes;
  - `Retry-After`, the idle watchdog, and offline pause/resume.
- Money: exact cents.
- Idempotency keys: reuse, rotation, per-customer, cleared.
- API client: envelope, 401 handler, network failure, Idempotency-Key and replay header.
- JWT helpers.
- Demo payment signer:
  - exact HMAC and body;
  - disabled without a secret;
  - pass-through, method, auth and body validation;
  - uses the caller's token;
  - backend refusal → no payment.
- App components:
  - guards, expired session, login by server role, credential error, 401 ends the session;
  - demo hook request and its 404;
  - filters, exact order body;
  - retry after a network failure sends the **same** Idempotency-Key;
  - replace-basket dialog;
  - PAID only after the backend says so;
  - another customer's order → unavailable;
  - live frames update status and ETA;
  - cancel with refund state.

**Playwright, against the real backend:**

1. `admin.spec.js` › wrong password refused with the server's error.
2. `admin.spec.js` › the provisioned admin signs in and the URL never carries a token. Then: UUID validation, lookup of a customer's order, live stream connected, no pay button for operators, customer area refused, sign out, and guarded again.
3. `journey.spec.js` › full customer journey:
   - demo city, then search;
   - basket: 2 × Margherita + garlic knots = ₹847.00;
   - checkout, where **the first response is dropped after the backend created the order, and the retry returns the same order id with the same Idempotency-Key**;
   - PENDING → demo pay → PAID (from the backend);
   - kitchen ACCEPTED and READY via the API;
   - a rider accepts a real offer, then position and ETA are shown live;
   - **browser offline → "offline", online → live again with `Last-Event-ID`**;
   - **real `docker restart tomato-fe-api-1` → the client reconnects and state survives**;
   - pickup, mid-route position, delivery → finished, ETA final;
   - history shows it as delivered;
   - **a second demo customer sees "order unavailable", and their track request gets 404**;
   - a query-string token is refused.
4. `journey.spec.js` › a paid order cancelled by the customer → CANCELLED, then **REFUNDED by the worker's durable refund job**.
5. `journey.spec.js` › a second demo payment for the same order is `duplicate: true` and the order stays PAID; another customer's demo payment request → 404.
6. `visual.spec.js` › 33 captures across 9 pages and one sheet at 1440, 1024 and 390 px, light and dark, plus:
   - a **no-horizontal-overflow** assertion at every capture;
   - a real MapLibre canvas with kitchen, drop-off and rider markers on a live order.

Captures are in `screens/`.

## Visual QA: what was inspected and fixed

The captures were reviewed image by image. These defects were found and fixed before this run:

1. **MapLibre v6 failures**, each causing the map to fall back to its text panel:
   - *No default export:* `default` was undefined, so the map always fell back. Fixed: use the module namespace.
   - *Worker not loading:* the worker file could not be found in the build ("Worker failed to load"). Fixed: emit it as a Vite asset and register it with `setWorkerUrl` (`src/services/maplibre.js`).
   - *Stale timer after a theme switch:* a failure timer from the previous map was never cleared and later forced the fallback. Fixed: clear it on cleanup and track style load explicitly.
2. **Theme not shared.** Each `useTheme()` call had its own state, so maps ignored the header toggle. Fixed with a shared store.
3. **Order page layout:**
   - the "Order placed. Pay below…" banner persisted after payment;
   - the left column stretched an empty log card;
   - on phones, ETA came after the map.

   Fixed: the banner shows only while unpaid; the columns no longer stretch; phones show arrival first.
4. **Map caption overlap and framing.** The caption overlapped the attribution, and markers went out of frame after a resize. Fixed: caption moved to the top, the map refits on resize unless the user moved it, and padding increased.
5. **Inconsistent mobile checkout rows.** Fixed with a grid layout.
6. **Overclaiming copy.** "tracked to the second" and "never charges twice" became "tracked live" and "never creates a second order".
7. **Live reconnect gap.** Chromium's offline emulation did not break an open localhost stream. The client now listens to `offline`/`online`: it pauses, then resumes at once with `Last-Event-ID`. A real API container restart was added to the E2E.

## Security checks

- The webhook secret is used only server-side (`frontend/server/demoPayment.js`, started by `tests/e2e/serve.mjs`).
- **Found and fixed before any commit:**
  - The first evidence run's Playwright JSON report contained the isolated stack's random webhook secret, because the reporter serializes `webServer.env`.
  - Fix: the secret now never enters the Playwright config.
  - Both uncommitted copies were deleted. This was a throwaway local secret of the `tomato-fe` stack, which is recreated with fresh secrets on every `up`.
- **Final scans:**
  - every `PASSWORD|KEY|SECRET` value from `stack.env` against `artifacts/frontend/` and the committed tree: **0 hits**;
  - JWT-shaped strings in `artifacts/frontend/`: **0 hits**.
- Customer, restaurant and rider tokens appear only in browser sessionStorage and in test memory. Screenshots show actor ids, never tokens.

## Limitations and deviations

- Backend gaps, stated in the UI and in `FRONTEND_COVERAGE.md`: no catalogue, no order-list endpoints, no route geometry, no self-signup or token revocation, no runtime flag API.
- **Demo-only pieces:**
  - The demo payment signer exists only in Vite dev/preview, when the operator sets `TOMATO_DEMO_WEBHOOK_SECRET`. It is not production packaging (F3).
  - The demo catalogue is frontend content bound to real restaurant actors.
- **Not exercised live in F1:**
  - the map pin drop-off path (built; covered only by the build);
  - the EXTRA_PAYMENT / LATE_PAYMENT_CANCELLED messages;
  - `LOGIN_BUSY`.
- No flags-on tests in F1; a separate set is planned for F2.
- The map depends on the public OpenFreeMap tile service at runtime. If it is unavailable, the UI shows the text fallback.
- Browser coverage: Chromium only. Accessibility auditing beyond semantic markup, focus styles and keyboard-reachable controls is F3.
- Not merged into `integration/p1`: kept on `frontend/f1` until the user approves.
