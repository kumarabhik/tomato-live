#!/usr/bin/env bash
# Run one simulator scenario against a FRESH, isolated compose project
# (own volumes, own ports), capture independent evidence, then remove only
# that project and its volumes. The shared dev stack (project "tomato") is
# never touched.
#
# usage: scripts/p3/run_scenario.sh <name> <outdir> [simulator flags...]
# env:   P3_API_PORT (default 18180), P3_PG_PORT (55480), P3_REDIS_PORT (56480),
#        P3_KEEP=1 keeps the stack for inspection,
#        P3_SIM=docker (default) runs the simulator in a golang container on the
#        stack's own network (http://api:8080, no Windows port proxy in the
#        path); P3_SIM=host runs it on the host through 127.0.0.1:$P3_API_PORT.
set -euo pipefail
name="$1"; out="$2"; shift 2
proj="tomato-p3-${name}"
api="${P3_API_PORT:-18180}"; pg="${P3_PG_PORT:-55480}"; rd="${P3_REDIS_PORT:-56480}"
mkdir -p "$out"
compose() { EVAL_MODE=true API_PORT="$api" PG_PORT="$pg" REDIS_PORT="$rd" docker compose -p "$proj" -f deploy/compose.yaml --env-file deploy/.env "$@"; }
pw="$(grep '^POSTGRES_PASSWORD=' deploy/.env | cut -d= -f2- | tr -d '\r')"
secret="$(grep '^PAYMENT_WEBHOOK_SECRET=' deploy/.env | cut -d= -f2- | tr -d '\r')"

compose down -v --remove-orphans >/dev/null 2>&1 || true
compose up -d --wait >"$out/stack-up.txt" 2>&1
echo "backend_sha=$(git rev-parse --short HEAD) dirty=$(git status --porcelain -- cmd internal migrations | wc -l)" >"$out/run-info.txt"
echo "project=$proj api=127.0.0.1:$api started=$(date -u +%FT%TZ)" >>"$out/run-info.txt"
docker info --format 'docker_ncpu={{.NCPU}} docker_mem_bytes={{.MemTotal}} os={{.OperatingSystem}}' >>"$out/run-info.txt"
echo "image=$(docker image inspect tomato:local --format {{.Id}} | cut -c1-19)" >>"$out/run-info.txt"
echo "limits: api 2 CPU/512M, worker 1 CPU/256M (deploy/compose.yaml)" >>"$out/run-info.txt"
echo "simulator flags: $*" >>"$out/run-info.txt"
# Other containers sharing the Docker VM (contention evidence; never touched).
echo "other running containers at start:" >>"$out/run-info.txt"
docker ps --format '  {{.Names}} {{.Status}}' | grep -v "^  ${proj}-" >>"$out/run-info.txt" || true

# Stall diagnostics for this ephemeral project only: checkpoints, lock waits
# and statements slower than 500 ms go to the postgres log.
compose exec -T postgres psql -U tomato -d tomato -q -c "ALTER SYSTEM SET log_checkpoints=on" -c "ALTER SYSTEM SET log_lock_waits=on" \
  -c "ALTER SYSTEM SET log_min_duration_statement='500ms'" -c "ALTER SYSTEM SET log_autovacuum_min_duration='1s'" -c "ALTER SYSTEM SET log_parameter_max_length=0" -c "SELECT pg_reload_conf()" >/dev/null
echo "pg diagnostics: log_checkpoints, log_lock_waits, log_min_duration_statement=500ms, log_autovacuum_min_duration=1s" >>"$out/run-info.txt"

# Resource sampler: docker stats of ALL running containers (this project and
# any other agent's stacks on the shared VM) every 2 s while the simulator runs.
( while true; do docker stats --no-stream --format '{{.Name}},{{.CPUPerc}},{{.MemUsage}}' 2>/dev/null | sed "s/^/$(date -u +%T),/"; sleep 2; done ) >"$out/docker-stats.csv" &
sampler=$!
# Queue-depth sampler from PostgreSQL every 2 s.
( while true; do compose exec -T postgres psql -U tomato -d tomato -At -F, -c "SELECT to_char(clock_timestamp(),'HH24:MI:SS'), (SELECT count(*) FROM dispatch_jobs WHERE state IN ('QUEUED','RUNNING') AND run_at<=clock_timestamp()), (SELECT coalesce(extract(epoch FROM clock_timestamp()-min(run_at)),0)::int FROM dispatch_jobs WHERE state='QUEUED' AND run_at<=clock_timestamp()), (SELECT count(*) FROM orders d WHERE d.status='READY' AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id=d.id AND c.state IN ('RESERVED','ASSIGNED'))), (SELECT count(*) FROM outbox_events WHERE published_at IS NULL)" 2>/dev/null; sleep 2; done ) >"$out/queue-depth.csv" &
qsampler=$!
# Active-session sampler: what non-idle PostgreSQL sessions wait on, every 2 s.
( while true; do compose exec -T postgres psql -U tomato -d tomato -At -F, -c "SELECT to_char(clock_timestamp(),'HH24:MI:SS'), coalesce(wait_event_type,'CPU'), coalesce(wait_event,'-'), state, count(*), round(max(extract(epoch FROM clock_timestamp()-query_start))::numeric,2) FROM pg_stat_activity WHERE datname='tomato' AND state<>'idle' AND pid<>pg_backend_pid() GROUP BY 2,3,4" 2>/dev/null; sleep 2; done ) >"$out/pg-activity.csv" &
asampler=$!
trap 'kill $sampler $qsampler $asampler 2>/dev/null || true' EXIT

echo "simulator_mode=${P3_SIM:-docker}" >>"$out/run-info.txt"
# Optional P3-05 fault schedule (e.g. P3_CHAOS=scripts/p3/chaos_events.sh),
# sourced in a subshell so it can use `compose` on THIS project only.
chaos=""
if [ -n "${P3_CHAOS:-}" ]; then
  echo "chaos_schedule=$P3_CHAOS" >>"$out/run-info.txt"
  ( source "$P3_CHAOS" ) >"$out/chaos.log" 2>&1 &
  chaos=$!
fi
set +e
if [ "${P3_SIM:-docker}" = "host" ]; then
  go run ./cmd/simulator --base-url "http://127.0.0.1:$api" --webhook-secret "$secret" --metrics-out "$out/simulator.json" "$@" >"$out/simulator-stdout.txt" 2>"$out/simulator-stderr.txt"
  simexit=$?
else
  repo="$(pwd -W 2>/dev/null || pwd)"; outabs="$(cd "$out" && (pwd -W 2>/dev/null || pwd))"
  MSYS_NO_PATHCONV=1 docker run --rm --name "${proj}-sim" --network "${proj}_default" -v "$repo:/src:ro" -v "$outabs:/out" -v tomato-gomod:/go/pkg/mod \
    -w /src -e GOFLAGS=-buildvcs=false -e GOCACHE=/tmp/gocache golang:1.26.3-bookworm \
    sh -c 'go build -o /tmp/sim ./cmd/simulator && exec /tmp/sim "$@"' sim --base-url http://api:8080 --webhook-secret "$secret" --metrics-out /out/simulator.json "$@" \
    >"$out/simulator-stdout.txt" 2>"$out/simulator-stderr.txt"
  simexit=$?
fi
set -e
echo "simulator_exit=$simexit finished=$(date -u +%FT%TZ)" >>"$out/run-info.txt"
if [ -n "$chaos" ]; then
  # Let the schedule finish so the stack is whole before final checks.
  wait "$chaos" || echo "chaos schedule exited non-zero" >>"$out/run-info.txt"
  compose up -d --wait >>"$out/stack-up.txt" 2>&1 || echo "stack not healthy after chaos" >>"$out/run-info.txt"
fi
kill $sampler $qsampler $asampler 2>/dev/null || true
sed -i '1i time,wait_event_type,wait_event,state,sessions,max_query_age_s' "$out/pg-activity.csv"
# Final Prometheus scrape of the internal metrics listeners (never published).
MSYS_NO_PATHCONV=1 docker run --rm --network "${proj}_default" golang:1.26.3-bookworm sh -c \
  'curl -sf http://api:9090/metrics > /dev/stdout; echo "# ---- worker"; curl -sf http://worker:9090/metrics' 2>/dev/null \
  | grep -E '^(# ----|tomato_)' >"$out/metrics-final.prom" || echo "metrics scrape failed (image without metrics listener?)" >"$out/metrics-final.prom"
sed -i '1i time,due_unfinished_jobs,oldest_due_job_age_s,ready_without_live_claim,outbox_unpublished' "$out/queue-depth.csv"

compose exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 <scripts/p3/accounting.sql >"$out/db-accounting.txt" 2>&1
{ for f in tests/sql/p0_invariants.sql tests/sql/p1_invariants.sql; do echo "== $f"; compose exec -T postgres psql -U tomato -d tomato -v ON_ERROR_STOP=1 <"$f"; echo "exit=$?"; done
  echo "== cmd/invariantcheck"; DATABASE_URL="postgres://tomato:$pw@127.0.0.1:$pg/tomato?sslmode=disable" go run ./cmd/invariantcheck; echo "exit=$?"; } >"$out/invariants.txt" 2>&1 || true
compose logs --no-color api worker 2>&1 | grep -E '"level":"(ERROR|WARN)"' | sed -E 's/"(token|authorization)":"[^"]*"/"\1":"[redacted]"/g' | head -200 >"$out/app-warnings-errors.txt" || true
compose logs --no-color api worker 2>&1 | grep -cE '"level":"ERROR"' >"$out/app-error-count.txt" || true
compose logs --no-color api worker 2>&1 | grep -cE '"msg":"client closed request"' >"$out/app-client-closed-count.txt" || true
# Keep matching records together with their continuation lines (multi-line
# statement text, DETAIL/CONTEXT/STATEMENT), so slow statements are identifiable.
compose logs --no-color postgres 2>&1 | awk '
  /\| [0-9]{4}-[0-9]{2}-[0-9]{2} [0-9:.]+ UTC/ {
    keep = ($0 ~ /checkpoint|duration:|lock|still waiting|deadlock|automatic/) || (keep && $0 ~ /(DETAIL|CONTEXT|STATEMENT|HINT):/)
  }
  keep' | sed -E 's/(password|secret)=[^ ]*/\1=[redacted]/g' | head -2000 >"$out/pg-diagnostics.log" || true
if [ "${P3_KEEP:-0}" != "1" ]; then compose down -v --remove-orphans >"$out/stack-down.txt" 2>&1; fi
echo "scenario $name done (simulator exit $simexit); evidence in $out"
exit $simexit
