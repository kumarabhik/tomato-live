# Frontend F2 evidence (local; not deployed)

Written for the project owner and Codex (independent verification). Status: **F2-01 … F2-12 verified locally.** Nothing was deployed or published. F3, public deployment and LaDe ML were not started.

## Revisions

| SHA | Content |
|---|---|
| `5148e0a` | Base: `integration/p1` after F2-01 (F1 + codex/batch-09). `f2-01/combined-regression.txt` |
| `dae5da6` | F2-02 role-scoped read APIs, migration 0010 (indexes only), OpenAPI 0.6.0-f2, ADR D40 |
| `c858344` | F2-03 … F2-10 workspaces, support chat, flags-on E2E stack, ADR D41 |
| `aa33a8a` | Checkpoint during the Docker Desktop outage (`CHECKPOINT.md`) |
| `1c73824` | Codex CODEX-100..107 follow-up: signed request-bound cursors; Caddy packaging, SPA fallback, CSP (ADR D42) |
| `94e902b` | Strict query encoding on read APIs (found by `f2-access`); visual QA reopens modals per theme |
| `42b033d` | Visual QA fixes: 390 px overflow on System health; rider stop card; map captions |
| `f7baf97` | CSP: exact style hashes for the toast library; CSP check covers every role page |
| final commit | This evidence, docs, ROADMAP, and the race-safe expiry assertion in `f2-access` |

Backend image for every E2E run after `94e902b`: `tomato:fe-f2` `sha256:87fcd10a3b23`, built with `git archive 94e902b | docker build`. Go code, migrations and `api/` did not change after `94e902b` (`git diff --stat 94e902b..HEAD -- '*.go' migrations api go.mod go.sum` is empty).

## Docker outage and recovery

The Docker Desktop engine stopped responding during the first batching E2E run. That run was an environment failure, not a product result (`interrupted/`). With the owner's authorization, Docker Desktop was started normally: no reset, prune or deletion. Health and read-only database checks are in `docker-recovery/health.txt`. All 26 volumes were present, and our stacks still had their data and migrations. Other agents' containers were only listed, never modified.

## Commands and results (actual exit codes)

| Check | Command | Result |
|---|---|---|
| Go format, vet | `gofmt -l .`; `go vet ./...` | clean; exit 0 |
| Go unit (all packages) | `go test ./...` | exit 0 |
| Go integration, host, real deps | `go test -tags integration -count=1 -p 2 ./...` with PostgreSQL 17, Redis 7, OSRM (synthetic grid) and VROOM 1.15 (`backend/integration-host.txt`) | **exit 0**; `tests/integration` 449 s |
| Go race + integration | `go test -race -tags integration -count=1 -p 2 ./...` in `golang:1.26.3-bookworm` on the baseline network (`backend/race-full.txt`) | **exit 0**, 0 data races; `tests/integration` 357 s (sha `f7baf97`; backend identical to the final commit) |
| Read API integration (cursor binding) | `go test -tags integration -run 'TestRead\|TestRider(Overview\|Route)\|TestAdminRiders'` | 7 passed (OSRM test skipped in this subset, then exercised in the full host run) |
| Frontend unit | `npx vitest run` | 10 files, **82/82** passed; exit 0 |
| Production build | `npx vite build` | exit 0 |
| Licenses | `node scripts/licenses.mjs` | exit 0 (no new dependencies in this round) |
| E2E flags-off, full | `bash tests/e2e/stack.sh up flags-off && npx playwright test` (`e2e/flags-off/playwright.log`) | **12/12 passed**; exit 0 |
| E2E flags-off, `f2-access` after the expiry-assertion fix | `npx playwright test tests/e2e/f2-access.spec.js` (`e2e/flags-off/f2-access-rerun.log`) | 3/3; exit 0 |
| E2E flags-on, full (final app code) | `bash tests/e2e/stack.sh up flags-on && npx playwright test` (`e2e/flags-on/playwright.log`) | 11/12. One race in the test itself (below) |
| E2E flags-on, `f2-access` after the fix | (`e2e/flags-on/f2-access-rerun.log`) | 3/3; exit 0; the expiry branch ran (no "not re-offered" annotation) |
| Caddy packaging, flags-off | `bash tests/deploy/caddy-check.sh` (`deploy-check/caddy-check.log`) | 5/5; exit 0 |
| Caddy packaging, flags-on | same (`deploy-check/caddy-check-flags-on.log`) | 5/5; exit 0 |
| Secret scan | `npm run scan:secrets` | **exit 0**: 76 text files in `dist`, `test-results`, `playwright-report` and `artifacts/frontend`; no secrets (`secret-scan.txt`). The first scan flagged a redacted password placeholder written in user-and-password URL form in my own log header; the header was reworded, and the scanner rule was not relaxed. The baseline DB password, which the scanner does not know, was checked separately: 0 files. JWT-shaped strings: 0 files. |

### Attempts that failed, kept as evidence

1. `e2e/attempt-1-flags-on-1c73824/` (10/12):
   - `f2-access` found a real backend gap: `cursor=%%%` returned 200 because `r.URL.Query()` silently drops undecodable pairs. Fixed in `94e902b`: the read APIs reject malformed encoding with 400 `INVALID_REQUEST`, with HTTP tests.
   - `visual-f2` waited forever for the theme button behind a modal sheet (test bug). Fixed in `94e902b`.
2. `e2e/attempt-2-flags-on-94e902b/` (11/12): `visual-f2` found 115 px of horizontal overflow on System health at 390 px. The cause was implicit auto grid tracks plus an `sr-only` `<table>`. Fixed in `42b033d`; the `visual-f2-rerun.log` passes.
3. `deploy-check/attempt-1-style-hashes-missing.log` (4/5):
   - The real-browser CSP check showed the toast library's two injected `<style>` elements; fixed in `f7baf97` with their exact hashes.
   - The same round found that the CSP test passed hollowly, because seeded sessions redirected to `/login`. The test now requires each role page to render, and it found no violations on 8 pages.
4. Final flags-on full run: `f2-access` "offer decline and expiry" failed. After the server expired the re-offered offer, it re-offered at once, and `offer.first()` jumped to the new offer. The test now pins the offer id and accepts "Expired with no Accept button" or "removed by the next refresh". The server-side `OFFER_EXPIRED` refusal is still required. It passed in both profiles afterwards. The same test had passed in attempts 1 and 2 and in flags-off.
5. The first flags-on Caddy check from PowerShell resolved `bash` to WSL (`execvpe(/bin/bash) failed`). That was an invocation error; it was re-run from Git Bash.
6. Combined regression, attempt 1 (`combined-regression-attempt-1.txt`): the secret scan flagged this README, which quoted a redacted placeholder in user-and-password URL form. The README was reworded; the rule was not relaxed.
7. Combined regression, attempt 2 (`combined-regression-attempt-2.txt`), Playwright 8/10. Both failures were timing races in the tests:
   - **Batching:** the accept loop clicked `offer.first()`, which could still be the already-accepted card, and then waited on free slots, which a pending second offer had already reserved. The second offer was never accepted.
   - **Expiry:** after the decline, `.first()` could be the declined card, and the poll's `textContent()` waited forever on a card that had vanished.

   Fix: select offers by id, wait for ASSIGNED slots, and give that read a 500 ms timeout. The database shows dispatch behaved correctly: the second offer went to the same capacity-2 rider one second after the first acceptance.
8. Stability run (`e2e/*/stability-repeat3.log`, `--repeat-each=3`): batching and expiry passed 6/6. The first `f2-access` test failed 4/6 because the shared test database now has 277 riders and the test read only one page of 200. It now pages with the signed cursor and passed 9/9 in both profiles (`e2e/*/stability-f2-access-repeat3.log`).

## Required journeys (both profiles)

- **Single order through every UI** (`f2-journey.spec.js`, "one order …"): customer orders and pays, kitchen accepts and marks READY, rider gets the offer and accepts, simulated movement with real pings, customer SSE, pickup, delivery, DELIVERED. Passed flags-on (37.0 s, log kept) and flags-off (39.3 s).
- **Two-order batching** ("two orders batched …"): one capacity-2 rider, the server's route plan, pickup keeps both slots, each delivery frees one. Passed flags-on (26.8 s) and flags-off (1.6 min).
- **Access control** (`f2-access.spec.js`): scoping, redaction, cohort isolation, validation, bounded pagination, payment-gated accept, unauthorized access, decline and expiry, sanitized metrics, rate-limit feedback (flags-on only).
- **F1 regression** (`journey.spec.js`, `admin.spec.js`, `visual.spec.js`): passed in both profiles, including a real API container restart during SSE.

## API changes in F2 (evaluator routes and shapes unchanged)

- Added (D40): `GET /api/orders`, `GET /api/riders/{id}/overview`, `GET /api/riders/{id}/route`, `GET /api/admin/riders`, `GET /api/admin/overview`, `GET /api/admin/metrics`. `GET /api/admin/surge` already existed (P4).
- Cursors (D42): versioned HMAC tokens bound to endpoint, sort, role, subject, cohort and normalized filters. Reuse elsewhere returns 400 `INVALID_REQUEST` before any database read. The key is derived one-way from `JWT_SIGNING_KEY`. Tests:
  - `internal/application/readmodel/cursor_test.go`: cross-user, cross-role, cross-endpoint, cross-cohort, changed filters, malformed and tampered, valid continuation;
  - `tests/integration/reads_test.go`: the same cases over HTTP.
- Strict query encoding (`94e902b`): malformed percent-encoding on the read APIs returns 400 instead of being ignored.
- OpenAPI: the cursor parameter is documented as signed and bound, `maxLength` 256.

## Deployment packaging (prepared, not deployed)

`deploy/Caddyfile` and `deploy/compose.prod.yaml` (ADR D42); see `DEPLOYMENT_PREREQUISITES.md`. The local check ran the pinned Caddy image with the real Caddyfile on 127.0.0.1 (plain HTTP) in front of the real API. It verified:

- backend paths are never answered by the SPA;
- the SPA fallback works for client routes;
- missing assets return 404 and hashed assets are cached immutably;
- `/demo/*` is disabled;
- SSE streams through Caddy;
- there are zero CSP violations on customer, kitchen, rider and four operations pages.

TLS issuance, DNS and hosting were not exercised.

## Visual QA

- `screens/workspaces-flags-on/` (60) and `screens/workspaces-flags-off/` (60) cover kitchen, rider, support and operations at 1440/1024/390 in light and dark. `screens/customer/` (33) covers the F1 customer screens.
- Every capture asserts no horizontal overflow; the kitchen capture also asserts a visible keyboard focus via the skip link.
- I inspected the screens myself and fixed what I found:
  - System health overflow;
  - the rider stop card id overlapping its button at 390 px;
  - map captions hidden under the attribution (surge, rider route).
- Flags-off shows the honest states: "Surge heatmap is off on this server" with no toggle, and "Cluster-wide metrics aren't configured".

## Limitations and deferred items

- Local only. Public smoke, hosting, DNS and TLS need owner approval (`DEPLOYMENT_PREREQUISITES.md`).
- The OSRM used in tests is a synthetic grid; road geometry on real streets needs a real extract.
- Support answers are rules-based in these runs (`SUPPORT_PROVIDER=none`); the AI path is covered by the unit tests only.
- Source maps are still emitted; publishing them is an owner decision.
- F3 (evidence workspace, accessibility audit, demo workflows), LaDe ML and further backend research were not started.
