# Frontend deployment prerequisites (prepared in F2; nothing deployed)

Written for: the project owner and whoever packages the deployment (F3 or the P0-15 hosting step). **No deployment or publication was done.** Each item needs owner approval of a hosting target first (ROADMAP P0-15).

## 1. What exists today

- `deploy/compose.prod.yaml` runs PostgreSQL, Redis, migrate, api, worker and Caddy (TLS). `deploy/Caddyfile` proxies everything to `api:8080`, with `flush_interval -1` for SSE.
- `frontend/` builds to static files (`npm ci && npm run build` → `frontend/dist`). The app uses relative URLs (`/api`, `/health`, `/docs`), so it must be served from the **same origin** as the API, or CORS must be configured (`CORS_ALLOWED_ORIGINS`, exact origins).
- The demo payment signer (`POST /demo/payments`) is a Vite dev/preview middleware. **It is not part of a production build**: a static deployment has no demo payment.

## 2. Decisions the owner must make

| # | Decision | Options | Notes |
|---|---|---|---|
| 1 | Serve the frontend at all? | (a) no frontend, the evaluator only needs the API; (b) static `dist/` behind Caddy on the same domain | The evaluator never depends on the frontend |
| 2 | Same-origin path layout | Caddy `handle /api/* /health/* /docs* /openapi.json /track*` → `api:8080`; everything else → `file_server` from `frontend/dist` with SPA fallback to `index.html` | Keeps SSE unbuffered and avoids CORS |
| 3 | Demo payments in a public demo | (a) off (default: static build); (b) a separate signer service, **only** for an isolated EVAL_MODE deployment with the eval secret, never with a real secret | (b) is new code; not built |
| 4 | Map tiles | public OpenFreeMap (no key, external dependency) or self-hosted tiles | Attribution is already shown |
| 5 | Road geometry | `ROUTING_PROVIDER=osrm` + a self-hosted OSRM with a real extract (ODbL attribution), or none (labelled straight lines) | The synthetic grid is for tests only |
| 6 | Operations metrics | `PROMETHEUS_URL` to a private Prometheus on the compose network (no public port), or unset (the health page says "not configured") | Never expose `:9090` or Prometheus publicly |

## 3. Required before a public frontend

1. **CSP.** `index.html` has one inline theme script. Either add its SHA-256 hash to a `Content-Security-Policy` header in Caddy, or move it to a file. Suggested policy: `default-src 'self'; script-src 'self' 'sha256-…'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https://tiles.openfreemap.org; connect-src 'self' https://tiles.openfreemap.org; worker-src 'self' blob:; font-src 'self' https://tiles.openfreemap.org`. Test it with the maps before enabling.
2. **Cache headers.** `dist/assets/*` are content-hashed (long cache). `index.html` should be `no-cache`.
3. **Source maps.** The build currently emits `.map` files. Decide whether to publish them; the secret scan covers them either way.
4. **Secret scan gate.** Run `npm run scan:secrets` on `frontend/dist` before every publish. It must exit 0.
5. **Admin access.** Provision the operator with `tomato provision-admin` and a strong `ADMIN_PASSWORD`, kept outside the repo.
6. **EVAL_MODE.** Demo access (`/demo`) works only on an isolated EVAL_MODE deployment. A normal deployment shows it as turned off.
7. **Smoke after deploy.** Check `/health/ready`, `/docs`, the SPA routes (`/`, `/login`, `/kitchen`, `/rider`, `/ops`) returning `index.html`, `GET /api/orders` returning 401 without a token, and a live tracking stream through Caddy.

## 4. Not done here (needs approval)

Choosing or creating a hosting target, DNS, publishing images, creating the public repository, enabling CI, and changing `deploy/compose.prod.yaml` or `deploy/Caddyfile`.
