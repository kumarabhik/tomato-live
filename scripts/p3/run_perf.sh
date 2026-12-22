#!/usr/bin/env bash
# P3-06 performance run on a FRESH isolated compose project. Each phase runs
# in-network (no Windows port proxy in the path) with fixed open-loop rates;
# results are what was measured at those rates, never extrapolated.
#
# usage: scripts/p3/run_perf.sh <outdir>
# env:   (an explicitly empty rate list skips that phase; defaults stay below the
#        rates at which a 5 s probe took down the shared Docker Desktop VM, see
#        artifacts/P3/batch-07/perf/aborted-5s-steps)
#        PERF_ORDERS_RATES ("10 25 50"/s), PERF_GPS_RATES ("100 250 500"), PERF_OFFERS_RATES
#        ("100 250 500 1000"), PERF_READ_RATES ("200"), PERF_SUPPORT_RATES ("10 25"),
#        PERF_DURATION (60s per step), PERF_SSE_STREAMS (1000), PERF_SSE_HOLD (60s)
set -euo pipefail
out="$1"; mkdir -p "$out"
proj="${PERF_PROJECT:-tomato-p3-perf}"
compose() { EVAL_MODE=true API_PORT=${PERF_API_PORT:-18185} PG_PORT=${PERF_PG_PORT:-55485} REDIS_PORT=${PERF_REDIS_PORT:-56485} docker compose -p "$proj" -f deploy/compose.yaml --env-file deploy/.env "$@"; }
secret="$(grep '^PAYMENT_WEBHOOK_SECRET=' deploy/.env | cut -d= -f2- | tr -d '\r')"
dur="${PERF_DURATION:-60s}"
repo="$(pwd -W 2>/dev/null || pwd)"; outabs="$(cd "$out" && (pwd -W 2>/dev/null || pwd))"

compose down -v --remove-orphans >/dev/null 2>&1 || true
compose up -d --wait >"$out/stack-up.txt" 2>&1
{ echo "backend_sha=$(git rev-parse --short HEAD) dirty=$(git status --porcelain -- cmd internal migrations | wc -l)"
  echo "image=$(docker image inspect tomato:local --format {{.Id}} | cut -c1-19) started=$(date -u +%FT%TZ)"
  docker info --format 'docker_ncpu={{.NCPU}} docker_mem_bytes={{.MemTotal}}'
  echo "limits: api 2 CPU/512M, worker 1 CPU/256M; load generators run as separate containers on the same VM"
  echo "other running containers:"; docker ps --format '  {{.Names}}' | grep -v "^  ${proj}-" || true; } >"$out/run-info.txt"

( while true; do docker stats --no-stream --format '{{.Name}},{{.CPUPerc}},{{.MemUsage}}' 2>/dev/null | sed "s/^/$(date -u +%T),/"; sleep 2; done ) >"$out/docker-stats.csv" &
sampler=$!
trap 'kill $sampler 2>/dev/null || true' EXIT

# Safety guards (the shared Docker Desktop VM hung once under a 5000/s probe):
# every step first checks the engine answers, and a phase stops escalating at
# the first step that misses its rate or fails requests (its ceiling).
engine_ok() { timeout 20 docker info >/dev/null 2>&1; }
ceiling=""
step_ok() { # summary json -> exit 0 when no dropped iterations and no failed checks
  python - "$1" <<'PY'
import json,sys
try: m=json.load(open(sys.argv[1]))["metrics"]
except Exception: sys.exit(1)
d=m.get("dropped_iterations",{}).get("values",{}).get("count",0)
f=m.get("checks",{}).get("values",{}).get("fails",0)
sys.exit(0 if d==0 and f==0 else 1)
PY
}
k6phase() { # name rate [extra env...]; one k6 run per (phase, rate)
  local name=$1 rate=$2; shift 2
  if [ "$ceiling" = "$name" ]; then echo "$(date -u +%T) skip $name rate=$rate (ceiling reached at a lower rate)" >>"$out/phases.txt"; return; fi
  if ! engine_ok; then echo "$(date -u +%T) ABORT: docker engine not answering before $name $rate" >>"$out/phases.txt"; exit 3; fi
  echo "$(date -u +%T) phase $name rate=$rate/s duration=$dur" >>"$out/phases.txt"
  MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" -v "$repo/tests/load/k6:/scripts:ro" -v "$outabs:/out" \
    grafana/k6:0.55.0 run --quiet -e BASE_URL=http://api:8080 -e WEBHOOK_SECRET="$secret" -e PHASE="$name" -e RATE="$rate" \
    -e DURATION="$dur" -e SUMMARY_OUT="/out/k6-$name-$rate.json" "$@" /scripts/p3-perf.js >"$out/k6-$name-$rate.log" 2>&1 || echo "k6 $name $rate exit=$?" >>"$out/phases.txt"
  echo "$(date -u +%T) phase $name rate=$rate done" >>"$out/phases.txt"
  if ! step_ok "$out/k6-$name-$rate.json"; then ceiling=$name; echo "$(date -u +%T) $name rate=$rate missed its rate or failed checks: ceiling" >>"$out/phases.txt"; fi
  sleep 5
}
# Stepped open-loop rates: each step is a separate measurement; a step that
# misses its rate or errors is reported as such (the ceiling), not hidden.
for r in ${PERF_ORDERS_RATES-10 25 50}; do k6phase orders "$r"; done
for r in ${PERF_GPS_RATES-100 250 500}; do k6phase gps "$r" -e RIDERS=1000; done
for r in ${PERF_OFFERS_RATES-100 250 500 1000}; do k6phase offers "$r" -e RIDERS=1000; done
for r in ${PERF_READ_RATES-200}; do k6phase track_snapshot "$r"; done
for r in ${PERF_SUPPORT_RATES-10 25}; do k6phase support "$r"; done

engine_ok || { echo "$(date -u +%T) ABORT: docker engine not answering before sse" >>"$out/phases.txt"; exit 3; }
echo "$(date -u +%T) phase sse streams=${PERF_SSE_STREAMS:-1000} hold=${PERF_SSE_HOLD:-60s}" >>"$out/phases.txt"
MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" -v "$repo:/src:ro" -v "$outabs:/out" -v tomato-gomod:/go/pkg/mod \
  -w /src -e GOFLAGS=-buildvcs=false -e GOCACHE=/tmp/gocache golang:1.26.3-bookworm \
  sh -c 'go build -o /tmp/sse ./tests/load/ssebench && exec /tmp/sse "$@"' sse --base-url http://api:8080 --webhook-secret "$secret" \
  --streams "${PERF_SSE_STREAMS:-1000}" --orders 50 --hold "${PERF_SSE_HOLD:-60s}" --out /out/sse.json >"$out/sse.log" 2>&1 || echo "sse exit=$?" >>"$out/phases.txt"
echo "$(date -u +%T) phase sse done" >>"$out/phases.txt"

kill $sampler 2>/dev/null || true
MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" golang:1.26.3-bookworm sh -c \
  'curl -sf http://api:9090/metrics; echo "# ---- worker"; curl -sf http://worker:9090/metrics' 2>/dev/null | grep -E '^(# ----|tomato_|process_|go_memstats_heap_inuse)' >"$out/metrics-final.prom" || true
compose logs --no-color api worker 2>&1 | grep -cE '"level":"ERROR"' >"$out/app-error-count.txt" || true
compose logs --no-color api worker 2>&1 | grep -E '"level":"(ERROR|WARN)"' | head -100 >"$out/app-warnings-errors.txt" || true
if [ "${PERF_KEEP:-0}" != "1" ]; then compose down -v --remove-orphans >"$out/stack-down.txt" 2>&1; fi
echo "perf done; evidence in $out"
