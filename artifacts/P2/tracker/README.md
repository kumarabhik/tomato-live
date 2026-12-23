# Minimal order tracker page (P2-09 optional item, ADR D37)

Built after batch 8 at the user's request, on branch `web-tracker` (from `integration/p1` @ `9bcf39a`). The page is served at `/track`. Files are in `internal/transport/http/web/` (HTML, CSS and three JS modules), embedded in the binary.

| File | What | Result |
|---|---|---|
| `js-unit.txt` | `node --test tests/web/tracker.test.mjs` (Node v24.5.0): SSE parser and state rules | 10/10 |
| `e2e-tracker.txt` | `tests/web/e2e_tracker.mjs` against the dev stack: a real order through READY → PICKED_UP → DELIVERED, tracked by a client built from the page's own modules; refused without a token (401) and with the rider's token (403); Last-Event-ID replay; no reconnect after delivery | 28/28 |
| `smoke-local.txt` | full local smoke (now with 2 tracker-page checks) | 124/124 |
| `integration-host.txt` | host integration suite (real PostgreSQL/Redis) | 36 packages ok, exit 0 |
| `unit.txt`, `gofmt-vet.txt` | Go unit (incl. 4 tracker tests and archtest), gofmt, vet | 35 packages ok; clean |
| `redocly.txt` | OpenAPI lint with the two new routes | valid; 6 warnings (the new one is the same "no 4xx response" warning `/docs` has) |
| `negative-control.txt` | 8 mutations (CSP, inline code, token storage, allowlist, version monotonicity, stale ETA, reconnect after expiry, CRLF parsing) | 8/8 detected. The first run (`negative-control-FIRST-gap-T8.txt`) found a parser test gap, which was closed |

**Not verified:** visual rendering in a real browser. No browser automation was available in this environment. `app.mjs` (DOM wiring) is syntax-checked, and the logic it delegates to is tested, but the layout itself has not been viewed. Opening `http://127.0.0.1:8080/track` on the local stack is the remaining manual check.
