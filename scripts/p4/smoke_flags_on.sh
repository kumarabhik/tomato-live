#!/usr/bin/env bash
# P4-04 flags-on smoke: the full local M1–M7 smoke (scripts/smoke.sh) against
# a FRESH isolated compose project with FEATURE_RATE_LIMIT=true and
# FEATURE_SURGE=true (heatmap implied), then:
#   - the admin heatmap endpoint (401 without a token, 200 with an admin);
#   - a live 429 + Retry-After from the IP-scoped login budget;
#   - a scrape of the internal metrics listeners (rate-limit and surge series);
#   - the independent P0/P1 invariant SQL.
# Only the project "tomato-p4-flags" is created and removed; the dev stack
# and other agents' stacks are never touched. Nothing secret is written:
# the admin password is random and only held in a shell variable.
#
# usage: scripts/p4/smoke_flags_on.sh <outdir>
set -euo pipefail
cd "$(dirname "$0")/../.."
out="$1"; mkdir -p "$out"
proj="tomato-p4-flags"; api=18190; pg=55490; rd=56490
compose() { EVAL_MODE=true API_PORT="$api" PG_PORT="$pg" REDIS_PORT="$rd" FEATURE_RATE_LIMIT=true FEATURE_SURGE=true \
  docker compose -p "$proj" -f deploy/compose.yaml --env-file deploy/.env "$@"; }
timeout 20 docker info >/dev/null 2>&1 || { echo "docker engine not healthy; refusing to start" >&2; exit 3; }
compose down -v --remove-orphans >/dev/null 2>&1 || true
compose up -d --wait >"$out/stack-up.txt" 2>&1
echo "backend_sha=$(git rev-parse --short HEAD) image=$(docker image inspect tomato:local --format {{.Id}} | cut -c1-19)" >"$out/run-info.txt"
compose logs --no-color api worker 2>&1 | grep -o '"config":"[^"]*"' | sort -u >"$out/effective-config.txt"
grep -q 'feature_rate_limit=true feature_surge=true feature_surge_heatmap=true' "$out/effective-config.txt"

rc=0
WEBHOOK_SECRET="$(grep '^PAYMENT_WEBHOOK_SECRET=' deploy/.env | cut -d= -f2- | tr -d '\r')" \
  bash scripts/smoke.sh "http://127.0.0.1:$api" >"$out/smoke.txt" 2>&1 || rc=$?
echo "smoke_exit=$rc" >>"$out/run-info.txt"

# Admin heatmap (after at least one 10 s aggregation interval).
sleep 12
pass="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
compose run --rm -T -e ADMIN_PASSWORD="$pass" migrate provision-admin --username p4-smoke-admin >/dev/null 2>&1
tok="$(curl -sf -X POST "http://127.0.0.1:$api/api/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"p4-smoke-admin\",\"password\":\"$pass\"}" | python -c 'import json,sys;print(json.load(sys.stdin)["token"])')"
unset pass
{
  echo "GET /api/admin/surge without token -> $(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$api/api/admin/surge")"
  echo "GET /api/admin/surge as admin:"
  curl -s -w '\nstatus=%{http_code}\n' "http://127.0.0.1:$api/api/admin/surge" -H "Authorization: Bearer $tok"
} >"$out/admin-surge.txt"
unset tok

# Live 429 from the IP-scoped login budget (10/s, burst 30): 60 failed
# logins sent 20 at a time from a container on the project network. (A
# sequential loop never exceeds the budget: each failed login costs a bcrypt
# comparison, which paces one client below 10/s; run1 evidence.)
MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" -v "$(pwd -W 2>/dev/null || pwd)/scripts/p4:/p4:ro" \
  golang:1.26.3-bookworm sh /p4/login_burst.sh http://api:8080/api/auth/login 60 20 >"$out/login-burst.txt" 2>&1
{ echo "login burst (60 requests): $(grep -c 'status=401' "$out/login-burst.txt") x 401, $(grep -c 'status=429' "$out/login-burst.txt") x 429";
  echo "distinct Retry-After values on 429: $(grep 'status=429' "$out/login-burst.txt" | grep -oi 'retry-after: [0-9]*' | sort -u | paste -sd, -)"; } >>"$out/run-info.txt"

# Live 429 from a cheap actor-scoped budget: one evaluator rider (eval hook,
# token kept in a variable) sends 60 offer polls 20 at a time; the default
# offer_poll budget is 5/s burst 10 per rider.
read -r rid RIDER_TOKEN < <(curl -sf -X POST "http://127.0.0.1:$api/api/eval/actors" -H 'Content-Type: application/json' \
  -d '{"riders":1,"restaurants":1,"customers":1,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}' \
  | python -c 'import json,sys;r=json.load(sys.stdin)["riders"][0];print(r["id"],r["token"])' | tr -d '\r')
export RIDER_TOKEN
MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" -e RIDER_TOKEN -v "$(pwd -W 2>/dev/null || pwd)/scripts/p4:/p4:ro" \
  golang:1.26.3-bookworm sh /p4/poll_burst.sh "http://api:8080/api/riders/$rid/offers" 60 20 >"$out/poll-burst.txt" 2>&1
unset RIDER_TOKEN
{ echo "offer-poll burst, one rider (60 requests, 20 concurrent): $(grep -c 'status=200' "$out/poll-burst.txt") x 200, $(grep -c 'status=429' "$out/poll-burst.txt") x 429";
  echo "distinct Retry-After values on 429: $(grep 'status=429' "$out/poll-burst.txt" | grep -oi 'retry-after: [0-9]*' | sort -u | paste -sd, -)"; } >>"$out/run-info.txt"

MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" golang:1.26.3-bookworm sh -c \
  'curl -sf http://api:9090/metrics; echo "# ---- worker"; curl -sf http://worker:9090/metrics' 2>/dev/null \
  | grep -E '^(# ----|tomato_(rate_limit|surge|dispatch_surge)|tomato_http_requests_total.*status="429")' >"$out/metrics-bonus.prom" || true

{ for f in tests/sql/p0_invariants.sql tests/sql/p1_invariants.sql; do echo "== $f"; compose exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 <"$f"; done; } >"$out/invariants.txt" 2>&1
compose down -v --remove-orphans >"$out/stack-down.txt" 2>&1
tail -1 "$out/smoke.txt"
cat "$out/run-info.txt"
exit $rc
