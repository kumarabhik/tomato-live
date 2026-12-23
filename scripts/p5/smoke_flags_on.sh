#!/usr/bin/env bash
# P5 flags-on smoke (batch 9): the full M1–M7 smoke (scripts/smoke.sh) on a
# FRESH isolated compose project with EVERY bonus flag on — FEATURE_RATE_LIMIT,
# FEATURE_SURGE (heatmap implied) and FEATURE_BATCHING with the real VROOM
# engine (deploy/compose.vroom.yaml) — then a live two-order batching demo
# (scripts/p5/batching_demo.sh), the proposal table, the internal metrics and
# the independent P0/P1(+P5) invariant SQL.
# Only the project "tomato-p5-flags" is created and removed; the dev stack and
# other agents' stacks are never touched. Nothing secret is written.
#
# usage: scripts/p5/smoke_flags_on.sh <outdir>
set -euo pipefail
cd "$(dirname "$0")/../.."
out="$1"; mkdir -p "$out"
proj="tomato-p5-flags"; api=18195; pg=55495; rd=56495
compose() { EVAL_MODE=true API_PORT="$api" PG_PORT="$pg" REDIS_PORT="$rd" FEATURE_RATE_LIMIT=true FEATURE_SURGE=true \
  FEATURE_BATCHING=true BATCHING_ENGINE=vroom \
  docker compose -p "$proj" -f deploy/compose.yaml -f deploy/compose.vroom.yaml --env-file deploy/.env "$@"; }
timeout 20 docker info >/dev/null 2>&1 || { echo "docker engine not healthy; refusing to start" >&2; exit 3; }
compose down -v --remove-orphans >/dev/null 2>&1 || true
compose up -d --wait >"$out/stack-up.txt" 2>&1
echo "backend_sha=$(git rev-parse --short HEAD) image=$(docker image inspect tomato:local --format {{.Id}} | cut -c1-19)" >"$out/run-info.txt"
compose logs --no-color api worker 2>&1 | grep -o '"config":"[^"]*"' | sort -u >"$out/effective-config.txt"
grep -q 'feature_batching=true batching_engine=vroom' "$out/effective-config.txt"
grep -q 'feature_rate_limit=true feature_surge=true feature_surge_heatmap=true' "$out/effective-config.txt"

rc=0
secret="$(grep '^PAYMENT_WEBHOOK_SECRET=' deploy/.env | cut -d= -f2- | tr -d '\r')"
WEBHOOK_SECRET="$secret" bash scripts/smoke.sh "http://127.0.0.1:$api" >"$out/smoke.txt" 2>&1 || rc=$?
echo "smoke_exit=$rc" >>"$out/run-info.txt"
drc=0
WEBHOOK_SECRET="$secret" bash scripts/p5/batching_demo.sh "http://127.0.0.1:$api" >"$out/batching-demo.txt" 2>&1 || drc=$?
unset secret
echo "batching_demo_exit=$drc" >>"$out/run-info.txt"

{ echo "== route_proposals (no coordinates)";
  compose exec -T postgres psql -U tomato -d tomato -c \
    "SELECT engine, outcome, jsonb_array_length(sequence) AS stops, metrics->>'marginal_s' AS marginal_s, metrics->>'fallback' AS fallback FROM route_proposals ORDER BY created_at";
  echo "== route_plan_decided events";
  compose exec -T postgres psql -U tomato -d tomato -c \
    "SELECT payload->>'outcome' AS outcome, payload->>'engine' AS engine, payload->>'stops_before' AS stops_before FROM order_events WHERE type='route_plan_decided'";
  echo "== batch policy results in offer evidence";
  compose exec -T postgres psql -U tomato -d tomato -c \
    "SELECT payload->'batch'->>'result' AS result, count(*) FROM order_events WHERE type='offer_created' GROUP BY 1 ORDER BY 1";
} >"$out/batching-db.txt" 2>&1

MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" golang:1.26.3-bookworm sh -c \
  'curl -sf http://api:9090/metrics; echo "# ---- worker"; curl -sf http://worker:9090/metrics' 2>/dev/null \
  | grep -E '^(# ----|tomato_(rate_limit|surge|dispatch_surge|dispatch_batch|batch_planner))' >"$out/metrics-bonus.prom" || true

{ for f in tests/sql/p0_invariants.sql tests/sql/p1_invariants.sql; do echo "== $f"; compose exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 <"$f"; done; } >"$out/invariants.txt" 2>&1
compose down -v --remove-orphans >"$out/stack-down.txt" 2>&1
tail -1 "$out/smoke.txt"
tail -1 "$out/batching-demo.txt"
cat "$out/run-info.txt"
[ "$rc" = 0 ] && [ "$drc" = 0 ]
