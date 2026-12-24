# Frontend deployment prerequisites (prepared in F2; nothing deployed)

Written for: the project owner and whoever packages the deployment (F3 or the P0-15 hosting step). **No deployment or publication was done.** Each item needs owner approval of a hosting target first (ROADMAP P0-15).

## 1. What exists today

- `deploy/compose.prod.yaml` runs PostgreSQL, Redis, migrate, api, worker and Caddy (TLS). Since `1c73824` (ADR D42, after Codex CODEX-107), `deploy/Caddyfile` proxies `/api`, `/api/*`, `/health/*`, `/docs`, `/openapi.json`, `/track` and `/track/*` to `api:8080` first (SSE unbuffered), then serves `frontend/dist` (mounted from `FRONTEND_DIST`, default `../frontend/dist`) with an SPA fallback. Hashed assets are immutable and a missing asset is a 404. `/demo/*` answers `404 DEMO_PAYMENTS_DISABLED`. The SPA responses carry a strict CSP (`script-src 'self'`, no `'unsafe-inline'`).
- This packaging was checked locally only, never published: `frontend/tests/deploy/caddy-check.sh` runs the pinned Caddy image with the real Caddyfile on 127.0.0.1 in front of the real `tomato-fe` API. Results are in `deploy-check/`.
- `frontend/` builds to static files (`npm ci && npm run build` → `frontend/dist`). The app uses relative URLs (`/api`, `/health`, `/docs`), so it must be served from the **same origin** as the API, or CORS must be configured (`CORS_ALLOWED_ORIGINS`, exact origins).
- The demo payment signer (`POST /demo/payments`) is a Vite dev/preview middleware. **It is not part of a production build**: a static deployment has no demo payment.

## 2. Decisions the owner must make

| # | Decision | Options | Notes |
|---|---|---|---|
| 1 | Serve the frontend at all? | (a) no frontend, the evaluator only needs the API; (b) static `dist/` behind Caddy on the same domain | The evaluator never depends on the frontend |
| 2 | Same-origin path layout | **Prepared** in `deploy/Caddyfile` (ADR D42) | Keeps SSE unbuffered and avoids CORS; only needs approval to use |
| 3 | Demo payments in a public demo | (a) off (default: static build); (b) a separate signer service, **only** for an isolated EVAL_MODE deployment with the eval secret, never with a real secret | (b) is new code; not built |
| 4 | Map tiles | public OpenFreeMap (no key, external dependency) or self-hosted tiles | Attribution is already shown |
| 5 | Road geometry | `ROUTING_PROVIDER=osrm` + a self-hosted OSRM with a real extract (ODbL attribution), or none (labelled straight lines) | The synthetic grid is for tests only |
| 6 | Operations metrics | `PROMETHEUS_URL` to a private Prometheus on the compose network (no public port), or unset (the health page says "not configured") | Never expose `:9090` or Prometheus publicly |

## 3. Required before a public frontend

1. **CSP: done.** The theme script moved to `/theme-init.js`, so no inline script remains. The policy in `deploy/Caddyfile` is `script-src 'self'`, and `style-src 'self'` plus the two exact hashes of the toast library's injected `<style>` (no `'unsafe-inline'`), with `worker-src blob:` for MapLibre and OpenFreeMap allowed for the basemap. A real browser recorded no violations on the customer, kitchen and rider pages (`deploy-check/`). If self-hosted tiles replace OpenFreeMap, update `img-src` and `connect-src`.
2. **Cache headers: done.** `/assets/*` is `public, max-age=31536000, immutable`; everything else is `no-cache`.
3. **Source maps.** The build currently emits `.map` files. Decide whether to publish them; the secret scan covers them either way.
4. **Secret scan gate.** Run `npm run scan:secrets` on `frontend/dist` before every publish. It must exit 0.
5. **Admin access.** Provision the operator with `tomato provision-admin` and a strong `ADMIN_PASSWORD`, kept outside the repo.
6. **EVAL_MODE.** Demo access (`/demo`) works only on an isolated EVAL_MODE deployment. A normal deployment shows it as turned off.
7. **Smoke after deploy.** Check `/health/ready`, `/docs`, the SPA routes (`/`, `/login`, `/kitchen`, `/rider`, `/ops`) returning `index.html`, `GET /api/orders` returning 401 without a token, and a live tracking stream through Caddy.

## 4. Not done here (needs approval)

Choosing or creating a hosting target, DNS and TLS issuance (the local check used plain HTTP on 127.0.0.1), publishing images, creating the public repository and enabling CI. The Caddy and compose changes are prepared and tested locally, but nothing runs publicly.
