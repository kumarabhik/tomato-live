#!/usr/bin/env bash
# FINAL-09 public smoke, run from the operator's machine against a DEPLOYED
# profile. Writes one evidence file per check into <evidence dir> and a
# summary; never prints tokens, passwords, secrets or signatures.
#
#   evaluator host (profile A):
#     WEBHOOK_SECRET='<brief test secret>' [ADMIN_USER=.. ADMIN_PASSWORD=..] \
#       bash scripts/public/public_smoke.sh eval https://<eval-host> <evidence dir>
#   demo host (profile B):
#     WEBHOOK_SECRET='<demo host secret>' ADMIN_USER=.. ADMIN_PASSWORD=.. [PROVIDER_CHECK=1] \
#       bash scripts/public/public_smoke.sh demo https://<demo-host> <evidence dir>
#
# Covered remotely: TLS and HTTP->HTTPS, exposure (DB/Redis/metrics/API ports
# closed, /metrics not Prometheus), every mandatory endpoint, auth and role
# isolation, order lifecycle, idempotency, signed payment webhook, dispatch and
# acceptance, SSE tracking through Caddy (smoke.sh), the brief's exact contract
# (brief_conformance.sh), deterministic support (eval) or one live provider
# question (demo, PROVIDER_CHECK=1, owner-authorized only), batching (demo),
# unknown API routes -> JSON 404, and the web app's public accessibility checks
# (Playwright, when a web build is deployed).
# Host-side checks (need docker on the host: SQL invariants, rate-limit 429 and
# demo payments with database assertions) are listed in the runbook and are run
# on the host itself; this script prints the commands.
set -uo pipefail
PROFILE=$1; B=${2%/}; OUT=$3
: "${WEBHOOK_SECRET:?set WEBHOOK_SECRET}"
case "$PROFILE" in eval|demo) ;; *) echo "profile must be eval or demo"; exit 2 ;; esac
case "$B" in https://*) ;; *) echo "base must be https://"; exit 2 ;; esac
HOSTPORT=${B#https://}; HOSTPORT=${HOSTPORT%%/*}; HOST=${HOSTPORT%%:*}
PORT=443; [ "$HOSTPORT" != "$HOST" ] && PORT=${HOSTPORT##*:}
PY=""; for c in python3 python; do command -v "$c" >/dev/null 2>&1 && "$c" -c "import sys" >/dev/null 2>&1 && { PY=$c; break; }; done
[ -n "$PY" ] || { echo "python3 is required"; exit 2; }
HTTP_URL=${HTTP_URL:-http://$HOST}   # override only for a local rehearsal with a remapped port 80
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
mkdir -p "$OUT"; SUM="$OUT/00-summary.txt"
echo "# public smoke profile=$PROFILE base=$B sha=$(git -C "$ROOT" rev-parse --short HEAD) $(date -u +%FT%TZ)" > "$SUM"
run() { # name file cmd...
  local name=$1 f="$OUT/$2"; shift 2
  { echo "# $name $(date -u +%FT%TZ)"; "$@"; echo "exit=$?"; } > "$f" 2>&1
  echo "$name: $(tail -1 "$f") $(grep -E '^# .*(passed|done|overall)' "$f" | tail -1)" | tee -a "$SUM"
}

tls() {
  curl -sS -o /dev/null -w 'https %{http_code} ssl_verify=%{ssl_verify_result}\n' "$B/health/ready" || return 1
  curl -sS -o /dev/null -w 'http -> %{http_code} %{redirect_url}\n' "$HTTP_URL/health/ready"
  echo | openssl s_client -connect "$HOST:$PORT" -servername "$HOST" 2>/dev/null | openssl x509 -noout -subject -issuer -enddate
}
exposure() {
  local bad=0
  for p in 5432 6379 8080 9090; do
    if (exec 3<>"/dev/tcp/$HOST/$p") 2>/dev/null; then echo "OPEN $p (wrong)"; bad=1; else echo "closed $p"; fi
  done
  local m; m=$(curl -s "$B/metrics" | grep -c '^# HELP' || true)
  echo "/metrics Prometheus HELP lines: $m (must be 0)"; [ "$m" = 0 ] || bad=1
  for p in /health/live /health/ready /docs /openapi.json; do printf '%s -> ' "$p"; curl -s -o /dev/null -w '%{http_code}\n' "$B$p"; done
  return $bad
}
api404() {
  local bad=0
  for m in GET POST; do
    r=$(curl -s -X "$m" -o "$OUT/.404" -w '%{http_code} %{content_type}' -H 'Content-Type: application/json' "$B/api/definitely/not/here")
    k=$("$PY" -c "import json,sys;print(sorted(json.load(open(sys.argv[1]))['error']))" "$OUT/.404" 2>/dev/null || echo none)
    echo "$m /api/definitely/not/here -> $r keys=$k"
    case "$r $k" in "404 application/json"*"['code', 'details', 'message', 'request_id']") ;; *) bad=1 ;; esac
  done
  rm -f "$OUT/.404"; return $bad
}

run "TLS and redirect" 01-tls.txt tls
run "exposure" 02-exposure.txt exposure
run "unknown API routes -> JSON 404" 03-api-404.txt api404
# SSE through Caddy: smoke.sh opens authenticated streams and asserts that
# status, location and ETA frames arrive while the stream is open (unbuffered).
run "contract smoke (smoke.sh)" 05-smoke.txt bash "$ROOT/scripts/smoke.sh" "$B"
run "brief conformance" 06-brief-conformance.txt bash "$ROOT/artifacts/release/R2/gate/brief_conformance.sh" "$B"
if [ "$PROFILE" = eval ]; then
  run "support (deterministic)" 07-support.txt env MODE=deterministic bash "$ROOT/artifacts/release/R2/gate/support_live.sh" "$B"
else
  run "batching demo" 08-batching.txt bash "$ROOT/scripts/p5/batching_demo.sh" "$B"
  if [ "${PROVIDER_CHECK:-0}" = 1 ]; then
    run "support live provider (1 question)" 09-support-provider.txt bash "$ROOT/scripts/public/support_provider_once.sh" "$B"
  else
    echo "support live provider: skipped (set PROVIDER_CHECK=1 only with owner authorization)" | tee -a "$SUM"
  fi
fi
if curl -s "$B/" | grep -qi '<div id="root"'; then
  run "web app public checks (Playwright)" 10-frontend-public.txt sh -c "cd '$ROOT/frontend' && PUBLIC_URL='$B' npx playwright test -c playwright.public.config.js --reporter=line"
else
  echo "web app public checks: skipped (no web build deployed at $B/)" | tee -a "$SUM"
fi
cat >> "$SUM" <<EOF
# host-side checks (run ON the host, from the repository at the deployed tag):
#   SQL invariants + cmd/invariantcheck: docs/DEPLOYMENT.md §7
#   demo host only: NET=<project>_backend PGC=<project>-postgres-1 bash artifacts/release/R1/gate/bonus_live.sh $B
#                   ADMIN_USER=.. ADMIN_PASSWORD=.. PGC=<project>-postgres-1 bash artifacts/release/R2/gate/demopay_live.sh $B https://<eval-host> <curl home>
EOF
echo "summary: $SUM"; ! grep -q 'exit=[1-9]' "$SUM"
