# FINAL-09 public smoke: coverage and how to run it

**Status: prepared and rehearsed against both profiles locally behind Caddy TLS. Not run against a public host, because none exists.** FINAL-09 stays open until this smoke passes against the real public URLs.

## Run

From a clone of the deployed tag on the operator's machine (needs `bash`, `curl`, `openssl`, `python3`, plus Node with the frontend dependencies for the web checks):

```sh
# evaluator host
WEBHOOK_SECRET='<brief test secret>' ADMIN_USER=ops-admin ADMIN_PASSWORD='<read from a prompt>' \
  bash scripts/public/public_smoke.sh eval https://<eval-host> artifacts/release/FINAL-09/public/eval
# demo host (PROVIDER_CHECK=1 only after the owner authorizes Groq use, decision H4)
WEBHOOK_SECRET='<demo host secret>' ADMIN_USER=ops-admin ADMIN_PASSWORD='<read from a prompt>' \
  bash scripts/public/public_smoke.sh demo https://<demo-host> artifacts/release/FINAL-09/public/demo
```

Then run the host-side checks the summary prints, on each host from the deployed tag:
- SQL invariants and `cmd/invariantcheck` (DEPLOYMENT.md §7);
- on the demo host, `scripts/public/bonus_live.sh` and `artifacts/release/R2/gate/demopay_live.sh`.

Every script prints key names and statuses only, never tokens, passwords or signatures.

## Coverage

| Area (FINAL-09 item 12) | Check | Script |
|---|---|---|
| All mandatory API endpoints | health, docs, OpenAPI, eval actor hook, orders create and read, status updates, offers, accept, decline, location, tracking, payment webhook, support; exact paths, methods, headers and shapes from the brief | `smoke.sh`, `brief_conformance.sh` |
| Authentication and role isolation | no token 401, forged token 401, rider A ↔ rider B 403, restaurant cannot create orders 403, customer ownership; admin-role checks with `ADMIN_USER` | `smoke.sh`, `brief_conformance.sh` |
| Order lifecycle | PLACED → paid → ACCEPTED → READY → assigned → PICKED_UP → DELIVERED; accept before payment refused; no cancellation after pickup; paid cancel → refund completed by the worker; a late payment does not resurrect a cancelled order | `smoke.sh` |
| Idempotency | missing key 400; identical retry replays byte-identically; equivalent normalized retry returns the same order; same key with a different body is refused | `smoke.sh` |
| Payment webhook | raw-body HMAC, timestamp window, stale and forged 401, duplicate 200 with no effect, processed-ID conflict 409, wrong amount rejected and audited, refund per receipt | `smoke.sh`, `brief_conformance.sh` |
| Dispatch and acceptance | READY returns before dispatch; the nearest rider gets the offer asynchronously and a farther rider does not; another rider cannot accept; expiry at the deployed 30 s deadline re-offers to the next rider and the expired offer cannot be accepted; accept and replays; decline re-offers; cancel releases a pending offer | `smoke.sh`; demo also `batching_demo.sh` |
| SSE tracking | authenticated stream through Caddy; status, location and ETA frames arrive while the stream is open (proves unbuffered proxying); no frame IDs on location and ETA; only the current assignment's locations | `smoke.sh` |
| AI support | eval: deterministic mode with grounded tool calls (51 checks). Demo with Groq: one synthetic question (at most two provider requests) answered in `provider` mode with tool calls, or a labelled `deterministic_fallback` | `support_live.sh`, `support_provider_once.sh` |
| Bonus functionality (demo) | route-aware batching with VROOM; rate limit 429 with `Retry-After`; demo payment route with a server-authoritative amount; surge and heatmap flags in the start-up line | `batching_demo.sh`; host-side `scripts/public/bonus_live.sh`, `demopay_live.sh` |
| Frontend accessibility | on 8 public pages: `lang`, one `main`, one `h1`, skip link as the first Tab stop, image alt text, named buttons and links, no overflow at 390 px, no page errors. Also CSP without `unsafe-inline`, HSTS, nosniff, `X-Frame-Options`, no public source maps | `frontend/tests/public/public.spec.js` |
| Exposure and TLS | valid certificate, HTTP → HTTPS, ports 5432, 6379, 8080 and 9090 closed, `/metrics` serves no Prometheus text | `public_smoke.sh` |

## Item 13: SPA fallback kept, API 404 verified

Caddy proxies `/api /api/* /health/* /docs /openapi.json /track /track/*` to the API before the SPA fallback. So:
- An unknown `/api/...` route (GET or POST) returns the API's JSON 404 envelope `{"error":{"code","message","request_id","details"}}` on every deployment.
- An unknown non-API path returns the JSON 404 when the API is served alone. With the web build mounted, it returns Caddy's documented SPA fallback (200 `text/html`, the app root), and the app renders its own "not found" page.

`smoke.sh` now asserts exactly this, and any other answer fails. Earlier evidence (R1, R2 and the final candidate) recorded the old single check "unknown path envelope" as the one known failure. With the new checks the rehearsal smoke is **127/127** on both profiles.

## Local rehearsal results (2026-12-26, image `tomato:pub-final`, `rehearsal/`)

| Profile | TLS and redirect | Exposure | API 404 JSON | Smoke | Brief | Support / batching | Web public checks | Host-side |
|---|---|---|---|---|---|---|---|---|
| Evaluator | pass | pass | pass | 127/127 | 68/68 | support 51/51 | 12/12 | — |
| Demo | pass | pass | pass | 127/127 | 68/68 | batching 18/18; provider check skipped (not authorized) | 12/12 | invariants PASS; bonus isolation fixed in `scripts/public/bonus_live.sh` (waits for the rider's bucket to refill before the burst; assertions unchanged): 17/17 in 3 of 3 runs, burst 11 × 200 and 49 × 429 each (`rehearsal/public-demo/11b-hostside-bonus-isolated.txt`). The first rehearsal with the R1 script gave 16/17, because the previous phase had drained the same bucket |

Locally, the redirect and certificate checks ran against Caddy's local CA, with the HTTP port remapped (`HTTP_URL`), and Chromium accepted the local CA through `PUBLIC_INSECURE_TLS=1`. The public run uses neither override.
