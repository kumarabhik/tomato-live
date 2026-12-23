#!/usr/bin/env bash
# P4-04 A/B run: one seeded simulator scenario on a FRESH isolated compose
# project with the given feature flags, plus A/B metrics extracted from that
# project's database before it is removed. Wraps scripts/p3/run_scenario.sh
# (which only ever creates/removes its own project "tomato-p3-<name>").
#
# usage: scripts/p4/run_ab.sh <name> <outdir> <FEATURE_SURGE true|false> <FEATURE_RATE_LIMIT true|false> [simulator flags...]
set -euo pipefail
name="$1"; out="$2"; surge="$3"; rl="$4"; shift 4
mkdir -p "$out"
# Refuse to start while the Docker engine is unhealthy (batch 7 safety rule).
timeout 20 docker info >/dev/null 2>&1 || { echo "docker engine not healthy; refusing to start" >&2; exit 3; }
export FEATURE_SURGE="$surge" FEATURE_RATE_LIMIT="$rl"
# The surge policy needs the heatmap; with surge off the heatmap is still on
# in both arms so the zone metrics are observed under identical conditions.
export FEATURE_SURGE_HEATMAP=true
echo "flags: FEATURE_SURGE=$surge FEATURE_SURGE_HEATMAP=true FEATURE_RATE_LIMIT=$rl" >"$out/flags.txt"
set +e
P3_KEEP=1 scripts/p3/run_scenario.sh "$name" "$out" "$@"
simexit=$?
set -e
proj="tomato-p3-${name}"
api="${P3_API_PORT:-18180}"; pg="${P3_PG_PORT:-55480}"; rd="${P3_REDIS_PORT:-56480}"
compose() { EVAL_MODE=true API_PORT="$api" PG_PORT="$pg" REDIS_PORT="$rd" docker compose -p "$proj" -f deploy/compose.yaml --env-file deploy/.env "$@"; }
compose exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 <scripts/p4/ab_metrics.sql >"$out/ab-metrics.json" 2>"$out/ab-metrics.err" || true
# The DB-side metrics are the A/B result: if they did not parse, keep the
# project for inspection instead of destroying the data (batch-8 run 1 lost
# them to a SQL type error).
if ! python -I -c 'import json,sys; json.load(open(sys.argv[1], encoding="utf-8"))' "$out/ab-metrics.json" 2>>"$out/ab-metrics.err"; then
  echo "ab metrics invalid; project $proj KEPT for inspection" | tee -a "$out/ab-metrics.err" >&2
  exit 4
fi
# Effective flags as the running processes logged them (no secrets: config
# String() redacts them).
compose logs --no-color api worker 2>&1 | grep -o '"config":"[^"]*"' | sort -u >"$out/effective-config.txt" || true
compose exec -T redis redis-cli GET surge:snapshot >"$out/surge-snapshot-final.json" 2>/dev/null || true
compose down -v --remove-orphans >"$out/stack-down.txt" 2>&1
echo "ab run $name done (simulator exit $simexit)"
exit $simexit
