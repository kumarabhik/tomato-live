#!/usr/bin/env bash
# COPILOT-06/07 targeted ops journey on a disposable NON-eval stack
# (project claude-copilot-ops, 127.0.0.1:18992/18955). SUPPORT_PROVIDER=none:
# no model provider is configured, so no GroqCloud request is made and the
# copilot answers in its deterministic mode. Secrets are generated into a
# scratch dir (mode 600) and removed on exit; nothing secret is echoed.
# usage (worktree root): bash ops_stack.sh <outdir>
set -u
W=$(pwd); OUT=$1; SHA=$(git rev-parse --short HEAD); P=claude-copilot-ops
SC=$(mktemp -d); trap 'rm -rf "$SC"' EXIT
umask 077
PW=$(openssl rand -hex 24); JK=$(openssl rand -hex 32); AP=$(openssl rand -hex 16)
cat > "$SC/ops.env" <<EOF
DOMAIN=localhost
TLS_DIRECTIVE=tls internal
HTTP_PORT=127.0.0.1:18992
HTTPS_PORT=127.0.0.1:18955
POSTGRES_PASSWORD=$PW
JWT_SIGNING_KEY=$JK
EVAL_MODE=false
FEATURE_OPS_COPILOT=true
SUPPORT_PROVIDER=none
PAYMENT_WEBHOOK_SECRET=whsec_$(openssl rand -hex 16)
LOG_LEVEL=info
IMAGE_TAG=copilot-ops
EOF
DC="docker compose -p $P -f deploy/compose.prod.yaml --env-file $(cygpath -m "$SC/ops.env")"
{ echo "# sha=$SHA image tomato:copilot-ops (git archive | docker build) $(date -Iseconds)"; git archive "$SHA" | docker build -q -t tomato:copilot-ops - 2>&1; echo "exit=$?"; } > "$OUT/01-image.txt"
{ echo "# $P up: EVAL_MODE=false FEATURE_OPS_COPILOT=true SUPPORT_PROVIDER=none sha=$SHA $(date -Iseconds)"
  $DC up -d --wait 2>&1 | grep -v -i -E 'password|key'; echo "exit=${PIPESTATUS[0]}"
  docker logs "$P-api-1" 2>&1 | grep '"starting api"' | python -I -c "
import sys,json
for l in sys.stdin:
    d=json.loads(l); print({k:v for k,v in d.items() if k in ('msg','config')})"
  echo "## provision admin (password from env, never argv)"
  $DC run --rm -e ADMIN_PASSWORD="$AP" migrate provision-admin --username ops-journey 2>&1 | grep -v -i password | sed -E 's/id=[0-9a-f-]+/id=<redacted>/'
} > "$OUT/02-stack-up.txt"
docker cp "$P-caddy-1:/data/caddy/pki/authorities/local/root.crt" "$SC/root.crt" >/dev/null
printf 'ssl-no-revoke\ncacert = "%s"\n' "$(cygpath -m "$SC/root.crt")" > "$SC/.curlrc"
export CURL_HOME=$SC
B=https://localhost:18955
{ echo "# API vs SPA fallback (non-eval stack) $(date -Iseconds)"
  c() { printf '%-55s ' "$1 $2"; curl -s -o "$SC/b" -w '%{http_code} %{content_type}' -X "$1" "$B$2" ${3:+-H "content-type: application/json" -d "$3"}; printf ' %s\n' "$(head -c 90 "$SC/b" | tr -d '\n')"; }
  c GET /ops
  c GET /api/definitely-not-a-route
  c POST /api/admin/copilot/ask '{"question":"Summarize dispatch health."}'
  c GET /health/ready
} > "$OUT/03-spa-vs-api.txt"
TOK=$(curl -s -X POST "$B/api/auth/login" -H 'content-type: application/json' -d "{\"username\":\"ops-journey\",\"password\":\"$AP\"}" | python -I -c 'import sys,json; print(json.load(sys.stdin)["token"])')
printf '%s' "$TOK" > "$SC/admin.tok"
cp "$W/artifacts/copilot/batch-01/ops-journey/tools/ops_journey.mjs" frontend/.ops_journey.mjs
(cd frontend && node .ops_journey.mjs "$(cygpath -m "$SC/admin.tok")" "$B" "$(cygpath -m "$W/$OUT")") > "$OUT/04-ops-journey.txt" 2>&1
echo "exit=$?" >> "$OUT/04-ops-journey.txt"
rm -f frontend/.ops_journey.mjs
{ echo "# copilot audit lines from the api log (sanitized by the app) $(date -Iseconds)"
  docker logs "$P-api-1" 2>&1 | grep -i 'copilot' | grep -v -i -E 'token|authorization' | sed -E 's/"actor_id":"[0-9a-f-]+"/"actor_id":"<redacted>"/' ; } > "$OUT/05-api-copilot-log.jsonl"
{ echo "# teardown $P only $(date -Iseconds)"; $DC down -v 2>&1 | tail -2; echo "exit=$?"; } > "$OUT/06-teardown.txt"
tail -3 "$OUT/02-stack-up.txt"; cat "$OUT/03-spa-vs-api.txt" "$OUT/04-ops-journey.txt"
