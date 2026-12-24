#!/usr/bin/env bash
# Local, unpublished rehearsal of the production web packaging (ADR D42):
# runs the pinned Caddy image with the real deploy/Caddyfile and frontend/dist
# on the tomato-fe network (upstream "api" is the tomato-fe API), then runs
# playwright.deploy.config.js against it. Binds 127.0.0.1 only; plain HTTP
# (TLS issuance is not exercised locally). Removes only its own container.
set -euo pipefail
cd "$(dirname "$0")/../.."
NAME=tomato-fe-caddy
PORT="${CADDY_PORT:-18380}"
IMAGE="caddy:2.8.4-alpine@sha256:af32e97399febea808609119bb21544d0265c58a02836576e32a2d082c262c17"
ROOT="$(cd .. && pwd -W 2>/dev/null || pwd)"
[ -f dist/index.html ] || { echo "build first: npx vite build" >&2; exit 1; }
docker rm -f "$NAME" >/dev/null 2>&1 || true
MSYS_NO_PATHCONV=1 docker run -d --name "$NAME" --network tomato-fe_default -p "127.0.0.1:${PORT}:80" \
  -e DOMAIN=":80" -e TLS_DIRECTIVE= \
  -v "$ROOT/deploy/Caddyfile:/etc/caddy/Caddyfile:ro" -v "$ROOT/frontend/dist:/srv/web:ro" \
  "$IMAGE" >/dev/null
trap 'docker rm -f "$NAME" >/dev/null 2>&1 || true' EXIT
for i in $(seq 1 30); do curl -fsS "http://127.0.0.1:${PORT}/health/ready" >/dev/null 2>&1 && break; sleep 1; done
CADDY_URL="http://127.0.0.1:${PORT}" npx playwright test -c playwright.deploy.config.js
