# Frontend F3 evidence (local; not deployed, not published)

**Branch:** `frontend/f3`, from `integration/p1` @ `2679d2a`.
**Status:** F3-01 … F3-12 verified locally. Nothing is deployed or published. I stopped after F3 to wait for owner approval.

## Revisions

| SHA | What |
|---|---|
| `c5af622` | F3-01: merge `codex/frontend-f1-verification` @ `8880b63` (adds two Codex reports only) |
| `97efa10` | F3-01: merge `codex/frontend-f2-verification` @ `091821d` (adds the Codex final handoff only) |
| `7768fde` | F3-07 backend: `POST /api/demo/orders/{id}/pay` behind `DEMO_PAYMENTS` and `EVAL_MODE` (ADR D43), config, OpenAPI `0.7.0-f3`, integration test |
| `59205f4` | F3-02 … F3-08: showcase (guided journey, scenarios, engineering evidence, research and OSS), web app pays through the server route, demo deployment overlay |
| `e4b6db1` | F3-09: phone layout fixes, F3 browser specs, compressed screenshots |
| `b233daf` | F3-10/11/12, part 1: flags-off regression, security scans, documentation |
| `e590b96` | F3-04 fix: rate-limit scenario uses a budget a short burst can exceed; honest no-429 wording |
| *(final commit)* | F3-10/12, part 2: both final browser runs, vitest record, final documentation |

**Backend image for every browser run:** `tomato:fe-f3` (`sha256:a78967e0e1a1`), built with `git archive 59205f4 | docker build`. No backend file changed after `59205f4`; check with `git diff --stat 59205f4..HEAD -- '*.go' api migrations deploy`.

## F3-01 integration checkpoint

- **Ancestry.**
  - `codex/frontend-f1-verification` (`8880b63`) is based on `3b75cce`.
  - `codex/frontend-f2-verification` (`091821d`) is a child of `5027d6c`, an F2 commit already in `integration/p1`. It does not contain `8880b63`; the two Codex branches are independent, so both were merged.
  - Both were merged with `--no-ff`. Each merge adds only files under `artifacts/codex/` that `integration/p1` did not have. `git diff` of each merge against its first parent lists no other path.
- **Ownership.** No Codex-owned file was edited: `docs/CODEX_STATUS.md`, `spikes/`, `internal/simulator/*`, `internal/invariantcheck`, `artifacts/codex/*`.
- **Baseline.** `integration/p1` stays at `2679d2a` (the stable baseline) until the F3 candidate passes the combined regression.

## Commands and results (actual exit codes)

| Check | Command | Result | Evidence |
|---|---|---|---|
| Format, vet | `gofmt -l cmd internal tests`; `go vet ./...`; `go vet -tags integration ./tests/...` | no files; exit 0; exit 0 | `regression/go-unit.txt` |
| Go unit | `go test -count=1 ./...` | exit 0, 40 packages ok | `regression/go-unit.txt` |
| Demo payment (targeted) | `go test -tags integration -run 'TestDemoPayment\|TestWebhookSignatureAndFreshness'` | PASS; negative control detected | `backend/demo-payment-tests.txt` |
| Host integration | `go test -tags integration -count=1 -p 2 ./...` against the real PostgreSQL, Redis, OSRM (synthetic grid) and **real VROOM** (`claude-f3-vroom`) | exit 0, 41 packages ok (`tests/integration` 412 s) | `regression/integration-host.txt` |
| Race | `go test -race -tags integration -count=1 -p 2 ./...` in `golang:1.26.3-bookworm` (`--cpus 4`, network `tomato_default`) | exit 0, 41 ok, **0 DATA RACE**, 0 FAIL (`tests/integration` 714 s) | `regression/race-full.txt` |
| Vitest | `npx vitest run` | 13 files, **104/104** (on `e590b96`; 103/103 before the rate-limit test was added) | `regression/vitest.txt` |
| Build, licenses | `npm run build`; `npm run lint:licenses` | exit 0; exit 0 | `regression/frontend-build.txt` |
| Browser, flags off | `npx playwright test` (19 tests) | before the fix: 19 passed (16.9 min, `playwright-flags-off-attempt1-prefix.txt`); final run on `e590b96`: **19 passed** (15.3 min), exit 0 | `regression/playwright-flags-off.txt` |
| Browser, flags on | `stack.sh up flags-on`; `npx playwright test` | attempt 1: 18 passed, **1 failed** (rate-limit scenario defect, see below); after fix `e590b96`: **19 passed** (15.8 min), exit 0 | `regression/playwright-flags-on.txt` |
| Caddy packaging | `bash tests/deploy/caddy-check.sh` (flags-off stack) | **5 passed**, exit 0 (rerun on `e590b96`) | `regression/caddy-check-flags-off.txt` |
| Compose profiles | `docker compose … config` for evaluator, demo, demo + `--profile vroom` | exit 0 ×3; evaluator has no optional flag | `deploy-profiles.txt` |
| Secret scan (frontend) | `npm run scan:secrets` (dist, test-results, playwright-report, `artifacts/frontend`) | 0 secrets, exit 0 | `security/secret-scan-frontend.txt` |
| Secret scan (tracked) | `python -I scripts/p4/secret_scan.py <every tracked entry> frontend/dist` | 3 hits, all synthetic scanner fixtures (classified) | `security/secret-scan-tracked.txt` |
| Secret scan (history) | every blob reachable from every ref: deploy values and key, JWT, `whsec_` and credentialed-URL shapes | no real credential; no `.env` ever committed; hits classified | `security/secret-scan-history.txt` |

## What the browser suite proves in F3 (both profiles)

**`f3-showcase.spec.js`, guided journey:** all twelve steps end "Confirmed by the server" at x10 simulator speed, and the stream ends "finished". An independent re-read through the API then confirms:
- the order is DELIVERED and PAID;
- the rider's slots no longer hold the order;
- the route has no stop for it;
- the simulator's pings were accepted.

**`f3-showcase.spec.js`, scenarios:**

| Scenario | Expected result |
|---|---|
| Idempotency, payment replay, SSE recovery | pass |
| Offer expiry | pass, with 409 `OFFER_EXPIRED` |
| Full capacity | pass, "2 of 2 taken" |
| Rate limit | pass with the flag on; "unavailable" with it off |
| Support | observed, mode `deterministic` (no provider key) |
| Surge | "unavailable" without an operator; after operator sign-in, observed (flag on) or unavailable (flag off) |

**`f3-showcase.spec.js`, evidence and research:** every section heading renders, with no console errors.

**`visual-f3.spec.js`:**
- **Overflow:** none on any showcase page or role workspace at 1440, 1024 or 390 px. A failure names the offending elements.
- **Keyboard:** the showcase navigation and the journey controls are reachable and operable.
- **Captures:** JPEGs in `screens/`.

## Attempts that failed, kept as evidence

1. **Integration test names (F3-07).** The first draft of `demopay_test.go` used a wrong table name (`payment_refunds` instead of `refunds`) and a wrong error code (`ORDER_NOT_FOUND` instead of `NOT_FOUND`). It failed and was fixed before the recorded run. gofmt flagged two files, which were fixed.
2. **Guessed field names in the scenarios.** The surge scenario first read `cells` instead of `zones`/`as_of`, and the support scenario misread the tool-call fields. Both were corrected from the OpenAPI schemas before any browser run.
3. **Showcase unit tests.**
   - The driver test used a 10 ms tick, i.e. 1 m per tick, so the simulated rider never arrived. The test now uses the real 1 s tick with fake timers.
   - A text match spanned a `<strong>` element.
   - Both were fixed: 17/17.
4. **Visual QA at 390 px (F3-09).**
   - **First failure.** `/showcase` was 399 px wide: the signed-out header held the Showcase link and Sign in. The finished journey was 404 px: the live-view column was an implicit `auto` grid track, and the cast rows' buttons ran past their card.
   - **Fixes.** The header link is hidden below `sm`; it stays in the welcome page, the footer and the account sheet. The grids are pinned to `minmax(0,1fr)` and the cast rows wrap.
   - **Found by eye.** Reviewing the 390 px capture also showed that a delivered order still said "Rider position appears once a rider is assigned". It now says tracking ended, covered by a unit test with a negative control.
5. **Flags-on attempt 1 failed: a real scenario defect (`regression/playwright-flags-on-attempt1-FAILED.txt`).**
   - **Result:** 18 passed, 1 failed.
   - **Cause.** With `FEATURE_RATE_LIMIT=true`, the rate-limit scenario's 60 × `GET /api/orders` burst never exceeded the `order_read` budget (20/s, burst 40). The browser sends only about 6 requests at a time, so the budget refilled before the burst ended. The card then said "Rate limiting is off on this server", which was false.
   - **Fix (`e590b96`).**
     - The scenario now sends 24 × `GET /api/riders/{id}/overview` as one demo rider. That is the `offer_poll` budget (5/s, burst 10), so even a slow burst exceeds it.
     - Without a 429, the card now says the limiter did not engage, and no longer claims to know the flag.
     - Unit tests cover both outcomes, with a negative control.
     - The targeted flags-on rerun passed. The full suite was then rerun in **both** profiles on the final code.
6. **F2 screenshots overwritten (housekeeping).** The full suite reruns the older visual specs, which overwrote the committed F2 screenshots in `artifacts/frontend/F2/screens/`. They were restored with `git checkout`, and this run's 60 regenerated workspace PNGs were deleted. F2 evidence is unchanged and Git history was not rewritten.

## Security review (F3-11), summary

| Area | Finding |
|---|---|
| JWT, roles, ownership | Unchanged. The demo route checks the customer role and order visibility. Its 401/403/404 matrix is integration-tested. |
| Cohorts | Every showcase city is a fresh eval cohort. Scenarios use their own accounts (customer 2, later kitchens), so they never disturb the tour. |
| Signed pagination | Unchanged since D42. F3 adds no paged API. |
| Location data | The simulator sends real authorized pings for the demo rider only. The customer map shows only the assigned rider's fenced position from the stream. |
| Tokens | sessionStorage only. Not in URLs, localStorage, logs or reports (scans clean). localStorage holds only the theme and the customer's own order ids. |
| CSP and bundles | `script-src 'self'` unchanged. The showcase pages run under the production CSP behind Caddy with no violations (`caddy-check`). No secret is in `dist`. |
| CORS | Unchanged (empty, so CORS is disabled). |
| Demo actors | Created only through the eval hook (EVAL_MODE). There is no demo admin, so the surge scenario needs a real operator sign-in. |
| Mock payments | Server-signed and owner-only, using the stored amount and a fixed event id. No body, no signature returned, so it is not an oracle. Absent in the evaluator profile. The webhook is unchanged. |
| Admin metrics | Unchanged: an allowlisted summary through `/api/admin/metrics`. Prometheus is never exposed. |
| Evaluator compatibility | No evaluator route or shape changed. OpenAPI only adds a path. The compose evaluator profile has no optional flag. |
| Load controls | One scenario at a time, each a fixed request sequence. The largest burst is 24 reads by one demo rider (to show 429); every wait polls one read at a time (at most every 200 ms) with a timeout of 50 s or less. There is no load generator and no flag toggles. |

Blockers and the rollback and recovery procedure: `docs/SUBMISSION_CHECKLIST.md`.

## Deployment prerequisites (unchanged: owner authorization needed)

- **Evaluator host:** `compose.prod.yaml` + `prod.env`. Every optional flag is off and the demo payment route is absent.
- **Optional demo host:** `compose.prod.yaml` + `compose.demo.yaml` + `demo.env`, on a separate host with a private webhook secret.
- **Open owner decisions:** the brief diff, the project license, whether to ship the web app, whether to publish source maps, backups. See `docs/SUBMISSION_CHECKLIST.md` A1, A3, A8, A9 and Rollback.

## Demo instructions (local)

```bash
# backend for the browser (isolated project tomato-fe, EVAL_MODE + DEMO_PAYMENTS on)
git archive 59205f4 | docker build -t tomato:fe-f3 -
bash frontend/tests/e2e/stack.sh up flags-off        # or flags-on
cd frontend && TOMATO_BACKEND=http://127.0.0.1:18190 npm run dev
# open http://127.0.0.1:5173/showcase → Guided journey → Create demo city → Run all remaining
```

## Limitations

- **Movement is simulated** (labelled). There is no real device in the journey.
- **The surge scenario needs an operator account,** provisioned out of band. There is no demo admin by design.
- **Support runs without a provider key:** the deterministic mode was observed, and no live Anthropic call was made.
- **Recorded evidence pages are not live.** Their numbers were spot-checked against the cited sources: the k6 table matches `docs/P3_RESULTS.md` row for row, and the capacity-scenario table matches its per-run rows. A full independent check is listed for Codex.
- **50 000 orders/day is a projection only.**
- **`go.mod` minor finding:** two direct imports are marked `// indirect`. Not changed, because the file is shared with Codex (see `CODEX_HANDOFF.md`).
- **`TEST_OSRM_REAL_URL` was not set,** so the real-road-network OSRM test skips, as in earlier batches. The synthetic-grid OSRM and real VROOM tests ran.
