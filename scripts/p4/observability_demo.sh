#!/usr/bin/env bash
# P4-04 observability evidence: actual emitted metrics and traces for the P4
# features. A FRESH isolated project ("tomato-p4-obs") with the local
# observability overlay (Prometheus + OTel collector) and both bonus flags on
# runs the M1–M7 smoke, one rider's offer-poll burst (429s) and an admin
# heatmap read; then Prometheus is queried for the P4 series and the
# collector's span log is filtered for the P4 routes. Only this project is
# created and removed. Tokens and passwords are held in shell variables only.
#
# usage: scripts/p4/observability_demo.sh <outdir>
set -euo pipefail
cd "$(dirname "$0")/../.."
out="$1"; mkdir -p "$out"
proj="tomato-p4-obs"; api=18195; pg=55495; rd=56495; prom=19095
compose() { EVAL_MODE=true API_PORT="$api" PG_PORT="$pg" REDIS_PORT="$rd" PROM_PORT="$prom" FEATURE_RATE_LIMIT=true FEATURE_SURGE=true \
  docker compose -p "$proj" -f deploy/compose.yaml -f deploy/compose.observability.yaml --env-file deploy/.env "$@"; }
timeout 20 docker info >/dev/null 2>&1 || { echo "docker engine not healthy; refusing to start" >&2; exit 3; }
compose down -v --remove-orphans >/dev/null 2>&1 || true
compose up -d --wait >"$out/stack-up.txt" 2>&1
echo "backend_sha=$(git rev-parse --short HEAD) image=$(docker image inspect tomato:local --format {{.Id}} | cut -c1-19)" >"$out/run-info.txt"
compose logs --no-color api worker 2>&1 | grep -o '"config":"[^"]*"' | sort -u >"$out/effective-config.txt"

rc=0
WEBHOOK_SECRET="$(grep '^PAYMENT_WEBHOOK_SECRET=' deploy/.env | cut -d= -f2- | tr -d '\r')" \
  bash scripts/smoke.sh "http://127.0.0.1:$api" >"$out/smoke.txt" 2>&1 || rc=$?
echo "smoke_exit=$rc $(tail -1 "$out/smoke.txt")" >>"$out/run-info.txt"

read -r rid RIDER_TOKEN < <(curl -sf -X POST "http://127.0.0.1:$api/api/eval/actors" -H 'Content-Type: application/json' \
  -d '{"riders":1,"restaurants":1,"customers":1,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}' \
  | python -c 'import json,sys;r=json.load(sys.stdin)["riders"][0];print(r["id"],r["token"])' | tr -d '\r')
export RIDER_TOKEN
MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" -e RIDER_TOKEN -v "$(pwd -W 2>/dev/null || pwd)/scripts/p4:/p4:ro" \
  golang:1.26.3-bookworm sh /p4/poll_burst.sh "http://api:8080/api/riders/$rid/offers" 60 20 >"$out/poll-burst.txt" 2>&1
unset RIDER_TOKEN
echo "poll burst: $(grep -c 'status=200' "$out/poll-burst.txt") x 200, $(grep -c 'status=429' "$out/poll-burst.txt") x 429" >>"$out/run-info.txt"

sleep 12
pass="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
compose run --rm -T -e ADMIN_PASSWORD="$pass" migrate provision-admin --username p4-obs-admin >/dev/null 2>&1
tok="$(curl -sf -X POST "http://127.0.0.1:$api/api/auth/login" -H 'Content-Type: application/json' \
  -d "{\"username\":\"p4-obs-admin\",\"password\":\"$pass\"}" | python -c 'import json,sys;print(json.load(sys.stdin)["token"])' | tr -d '\r')"
unset pass
curl -s -o /dev/null -w "admin surge -> %{http_code}\n" "http://127.0.0.1:$api/api/admin/surge" -H "Authorization: Bearer $tok" >>"$out/run-info.txt"
unset tok

sleep 15 # at least two Prometheus scrapes (5 s) after the last request
python -I - "$prom" >"$out/promql-p4.txt" <<'EOF'
import json, sys, urllib.parse, urllib.request
base = f"http://127.0.0.1:{sys.argv[1]}/api/v1/query?query="
queries = [
    'sum by (category, backend, result) (tomato_rate_limit_decisions_total)',
    'sum by (route) (tomato_http_requests_total{status="429"})',
    'sum by (result) (tomato_surge_aggregations_total)',
    'max(tomato_surge_snapshot_timestamp_seconds)',
    'max by (reason) (tomato_surge_supply_excluded_riders{job="tomato-worker"})',
    'max by (level) (tomato_surge_zones{job="tomato-worker"})',
    'max(tomato_surge_free_slots{job="tomato-worker"})',
    'sum by (result) (tomato_dispatch_surge_policy_total)',
    'count(tomato_surge_zone_smoothed_ratio)',
]
for q in queries:
    with urllib.request.urlopen(base + urllib.parse.quote(q), timeout=10) as r:
        d = json.load(r)
    print(q)
    res = d["data"]["result"]
    if not res:
        print("    (no series)")
    for s in res:
        print("   ", s["metric"], s["value"][1])
EOF
# Spans of the P4 routes and every 429 (collector debug exporter, detailed).
compose logs --no-color otel-collector 2>&1 | sed -E 's/^[^|]*\| //; s/^[[:space:]]+//' >"$out/otel-collector-raw.log" || true
grep -E '^(Trace ID|Name|-> (service.name|http\.))' "$out/otel-collector-raw.log" >"$out/otel-spans-all.txt" || true
python -I - "$out/otel-spans-all.txt" >"$out/otel-spans-p4.txt" <<'EOF'
import sys
lines = open(sys.argv[1], encoding="utf-8", errors="replace").read().splitlines()
spans, cur = [], []
for l in lines:
    if l.startswith("Trace ID") and cur:
        spans.append(cur); cur = []
    cur.append(l)
if cur:
    spans.append(cur)
keep = [s for s in spans if any("Int(429)" in l for l in s) or any("/api/admin/surge" in l for l in s)]
print(f"spans parsed: {len(spans)}; spans with status 429: {sum(any('Int(429)' in l for l in s) for s in spans)}; admin surge spans: {sum(any('/api/admin/surge' in l for l in s) for s in spans)}")
attrs = sorted({l.split(':')[0].strip() for s in spans for l in s if l.startswith('->')})
print("distinct span attribute keys:", attrs)
for s in keep[:6]:
    print("\n".join(s))
EOF
compose down -v --remove-orphans >"$out/stack-down.txt" 2>&1
cat "$out/run-info.txt"; head -2 "$out/otel-spans-p4.txt"
exit $rc
