# FINAL-09: public deployment evidence (2026-12-27)

- **Web app:** https://tomato-live-weld-ten.vercel.app (Vercel Hobby, `frontend/`, proxies the backend paths; `frontend/vercel.json`)
- **API:** https://devoted-generosity-production-e9f378e2.up.railway.app (Railway: API, worker, Redis; PostgreSQL on Supabase Singapore)
- **Commit:** `d3c9924` on `main`; GitHub Actions run 52131899788: frontend and backend jobs success. Railway reports the API on this commit; the worker's commit was not checked.
- **Profile:** evaluator (`EVAL_MODE=true`), optional features, demo payments and LLM provider off.
- **Data created:** two evaluator cohorts and two orders, `4b8b709b…` (Railway) and `8b96a31b…` (Vercel), both DELIVERED and PAID. No tokens or secrets are in these files.

| Check | Railway | Vercel |
|---|---|---|
| Routes, headers, caching, exposure (`01-readonly.txt`) | as expected | as expected; CSP identical to `deploy/Caddyfile`; source maps 404 |
| One-order lifecycle (`02-lifecycle.*`) | 38/38 | **37/38**, see below |
| SSE stream held open | 150.5 s | 165 s (past Vercel's documented 120 s proxy limit), closed by the server at DELIVERED |
| Public browser tests (`03-playwright-public.txt`) | n/a | 12/12 |
| The same order watched live in desktop and phone browsers (`04-browser.*`, screenshots) | n/a | 10/10 |
| Last-Event-ID replay on the finished order (`vercel/05-reconnect-probe.txt`) | 4/4 | 4/4 |
| Login refusal, tampered token, role refusals, deterministic support (`06-auth-support.txt`) | n/a | 9/9 |

## The failed check: Vercel can delay the tail of an event burst

On one live reconnect through Vercel the first replayed event arrived at once, and the rest of the burst was not readable within the check's window. The next read returned after about 15 s, which matches the server's 15 s keepalive. On the long stream some `eta_update` events likewise arrived only with the next keepalive or event (for example 27.39, 72.29 and 87.26 s). The same script saw neither on Railway directly. The likely cause is buffering in Vercel's proxy; this is inferred from the timing, not documented by Vercel.

- Effect: an event can appear up to about 15 s late in the web app. No event was lost, and all seven status changes on the long stream arrived within about a second.
- The Railway URL is not affected. Nothing was changed to hide it, and the check was not loosened.

## Not verified

- Operator (admin) login: no operator account was provisioned when these checks ran.
- SQL invariants on the live database, the full contract smoke (`scripts/public/public_smoke.sh`, which creates many orders) and any public load.
- Streams longer than 165 s, and the app's automatic reconnect after a real network drop (a page reload was tested).
