#!/usr/bin/env bash
# FINAL-05: local rehearsal of both release profiles at the final candidate.
#   profile A (evaluator): compose.prod.yaml, EVAL_MODE=true, every bonus flag off, SUPPORT_PROVIDER=none
#   profile B (demo):      compose.prod.yaml + compose.demo.yaml, --profile vroom --profile osrm --profile metrics,
#                          synthetic OSRM grid (no real map data), DEMO_PAYMENTS, SUPPORT_PROVIDER=none
# Own project names (claude-final-eval / claude-final-demo), loopback ports only. Secrets are generated into
# $RC_SCRATCH (mode 700/600) and never printed. No GroqCloud request is made (no key is passed).
# usage (worktree root): bash rc_stack.sh {a-up|a-check|a-down|b-up|b-check|b-down} <gate_dir>
set -u
W=$(pwd); CMD=$1; G=$2; SC=${RC_SCRATCH:?set RC_SCRATCH}; R2=$W/artifacts/release/R2/gate; R1=$W/artifacts/release/R1/gate
SHA=$(git rev-parse --short HEAD)
mkdir -p "$SC" && chmod 700 "$SC"; umask 077
DCA() { docker compose -p claude-final-eval -f deploy/compose.prod.yaml --env-file "$(cygpath -m "$SC/eval.env")" "$@"; }
DCB() { docker compose -p claude-final-demo -f deploy/compose.prod.yaml -f deploy/compose.demo.yaml --env-file "$(cygpath -m "$SC/demo.env")" --profile vroom --profile osrm --profile metrics "$@"; }
secret() { grep "^$1=" "$2" | cut -d= -f2-; }
curlrc() { mkdir -p "$1"; printf 'ssl-no-revoke\ncacert = "%s"\n' "$(cygpath -m "$2")" > "$1/.curlrc"; export CURL_HOME="$1"; }  # $1 dir, $2 CA
metrics() { # $1 network, $2 label: FINAL-04 presence check of existing series on the private metrics port
  echo "## FINAL-04 observability: series present on api :9090/metrics and worker :9090/metrics ($2, private network $1)"
  for h in api worker; do
    MSYS_NO_PATHCONV=1 docker run --rm --network "$1" golang:1.26.3-alpine wget -qO- "http://$h:9090/metrics" 2>/dev/null > "$SC/m-$h.txt"
    printf '%s: %s series lines; ' "$h" "$(grep -vc '^#' "$SC/m-$h.txt")"
    for m in http_requests_total support_answers_total support_fallbacks_total support_tool_calls_total eta_computations_total \
             eta_provider_requests_total dispatch_attempts_total offer_outcomes_total worker_executions_total sse_events_total; do
      grep -q "^tomato_$m\|^$m" "$SC/m-$h.txt" && printf '%s ' "$m"; done; echo
  done
  echo "(no model / ML series exist or were added; ML not adopted)"; grep -ci 'lightgbm\|ml_model\|lade' "$SC/m-api.txt" || true
}
case "$CMD" in
a-up)
  cat > "$SC/eval.env" <<EOF
DOMAIN=localhost
TLS_DIRECTIVE=tls internal
HTTP_PORT=127.0.0.1:18982
HTTPS_PORT=127.0.0.1:18945
POSTGRES_PASSWORD=$(openssl rand -hex 24)
JWT_SIGNING_KEY=$(openssl rand -hex 32)
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test
LOG_LEVEL=info
IMAGE_TAG=${RC_IMAGE_TAG:-final-rc}
EOF
  { echo "# sha=$SHA image tomato:${RC_IMAGE_TAG:-final-rc} profile A $(date -Iseconds) (Claude-executed)"
    echo "# docker compose -p claude-final-eval -f deploy/compose.prod.yaml --env-file <scratch eval.env: DOMAIN=localhost, tls internal, 127.0.0.1:18982/18945, EVAL_MODE=true, evaluator webhook secret, generated DB/JWT secrets, IMAGE_TAG=final-rc> up -d --wait"
    DCA up -d --wait 2>&1 | grep -v -i -E 'password|secret'; echo "exit=${PIPESTATUS[0]}"
    docker logs claude-final-eval-api-1 2>&1 | grep '"starting api"' | python -I -c "import sys,json; [print({k:v for k,v in json.loads(l).items() if k in ('msg','config')}) for l in sys.stdin]"
    docker logs claude-final-eval-migrate-1 2>&1 | grep -i -E 'migrat|appl' | tail -3
  } > "$G/06-profile-A-up.txt"; tail -4 "$G/06-profile-A-up.txt" ;;
a-check)
  B=https://localhost:18945
  docker cp claude-final-eval-caddy-1:/data/caddy/pki/authorities/local/root.crt "$SC/rootA.crt" >/dev/null; curlrc "$SC/ca-a" "$SC/rootA.crt"
  { echo "# smoke scripts/smoke.sh, sha=$SHA profile A via Caddy $B (local CA, no -k). Claude-executed. $(date -Iseconds)"
    WEBHOOK_SECRET=whsec_aiopen_r2_test bash scripts/smoke.sh "$B" 2>&1; echo "exit=$?"; } > "$G/07-smoke-profile-A.txt"
  { echo "# brief conformance artifacts/release/R2/gate/brief_conformance.sh, sha=$SHA profile A via Caddy. Claude-executed. $(date -Iseconds)"
    WEBHOOK_SECRET=whsec_aiopen_r2_test bash "$R2/brief_conformance.sh" "$B" 2>&1; echo "exit=$?"; } > "$G/08-brief-conformance-profile-A.txt"
  { echo "# support live (deterministic) artifacts/release/R2/gate/support_live.sh, sha=$SHA profile A. Claude-executed. $(date -Iseconds)"
    WEBHOOK_SECRET=whsec_aiopen_r2_test bash "$R2/support_live.sh" "$B" 2>&1; echo "exit=$?"; } > "$G/09-support-live-profile-A.txt"
  { echo "# SQL invariants + cmd/invariantcheck on profile A after smoke/conformance/support (inv.sh). sha=$SHA. Claude-executed, not an independent Codex run. $(date -Iseconds)"
    PGPASSWORD=$(secret POSTGRES_PASSWORD "$SC/eval.env") bash "$R2/inv.sh" claude-final-eval-postgres-1 claude-final-eval_backend postgres tomato 2>&1; echo "exit=$?"; } > "$G/10-invariants-profile-A.txt"
  { echo "# exposure + observability, profile A. sha=$SHA. $(date -Iseconds)"
    echo "## published host ports (expect caddy only, loopback)"; docker ps --filter name=claude-final-eval --format '{{.Names}} {{.Ports}}'
    echo "## through Caddy"; for p in /metrics /api/admin/copilot/ask /demo/payments; do printf '%s -> ' "$p"; curl -s -o /dev/null -w '%{http_code}\n' "$B$p"; done
    echo "## config: support provider and copilot in the evaluator profile"; docker logs claude-final-eval-api-1 2>&1 | grep -o 'support=[a-z]*\|feature_ops_copilot=[a-z]*\|eval_mode=[a-z]*' | sort -u
    echo "## GROQ_API_KEY presence in containers (expect absent/empty)"; for s in api worker; do printf '%s: ' $s; docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' claude-final-eval-$s-1 | python -I -c "import sys; e=dict(l.rstrip('\n').split('=',1) for l in sys.stdin if '=' in l); k=e.get('GROQ_API_KEY'); print('absent' if k is None else ('empty' if k=='' else 'SET'))"; done
    metrics claude-final-eval_backend "profile A"
  } > "$G/11-exposure-observability-profile-A.txt" 2>&1
  for f in 07-smoke-profile-A 08-brief-conformance-profile-A 09-support-live-profile-A 10-invariants-profile-A; do printf '%s: ' $f; tail -1 "$G/$f.txt"; grep -E '^# .*(passed|overall)' "$G/$f.txt" | tail -1; done ;;
a-down)
  { echo "# teardown claude-final-eval only $(date -Iseconds)"; DCA down -v 2>&1 | tail -2; echo "exit=$?"; } >> "$G/11-exposure-observability-profile-A.txt" ;;
b-up)
  OSRM="$SC/osrm"
  if [ ! -f "$OSRM/region.osrm.mldgr" ]; then
    mkdir -p "$OSRM"; python -I deploy/osrm/make_grid.py "$(cygpath -m "$OSRM/region.osm")" >/dev/null
    for step in "osrm-extract -p /opt/car.lua /data/region.osm" "osrm-partition /data/region.osrm" "osrm-customize /data/region.osrm"; do
      MSYS_NO_PATHCONV=1 docker run --rm -v "$(cygpath -w "$OSRM"):/data" ghcr.io/project-osrm/osrm-backend:v6.0.0 $step >/dev/null 2>&1; done
  fi
  cat > "$SC/demo.env" <<EOF
DOMAIN=localhost
TLS_DIRECTIVE=tls internal
HTTP_PORT=127.0.0.1:18983
HTTPS_PORT=127.0.0.1:18946
POSTGRES_PASSWORD=$(openssl rand -hex 24)
JWT_SIGNING_KEY=$(openssl rand -hex 32)
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=whsec_$(openssl rand -hex 16)
LOG_LEVEL=info
IMAGE_TAG=${RC_IMAGE_TAG:-final-rc}
FRONTEND_DIST=$(cygpath -m "$W/frontend/dist")
FEATURE_SURGE=true
BATCHING_ENGINE=vroom
VROOM_URL=http://vroom:3000
BATCHING_SOLVER_TIMEOUT_MS=1500
ROUTING_PROVIDER=osrm
OSRM_URL=http://osrm:5000
OSRM_DATA_DIR=$(cygpath -m "$OSRM")
PROMETHEUS_URL=http://prometheus:9090
EOF
  { echo "# sha=$SHA image tomato:${RC_IMAGE_TAG:-final-rc} profile B: compose.prod.yaml + compose.demo.yaml --profile vroom --profile osrm --profile metrics (synthetic OSRM grid; BATCHING_SOLVER_TIMEOUT_MS=1500; SUPPORT_PROVIDER=none: no GroqCloud request in this rehearsal). $(date -Iseconds)"
    echo "## docker compose config validation (both profiles)"
    DCA config -q 2>&1; echo "profile A config exit=$?"; DCB config -q 2>&1; echo "profile B config exit=$?"
    DCB up -d --wait 2>&1 | grep -v -i -E 'password|secret'; echo "exit=${PIPESTATUS[0]}"
    sleep 15; echo "## engine containers after 15 s (restart counts must be 0)"
    for c in osrm vroom; do docker inspect claude-final-demo-$c-1 --format "$c: {{.State.Status}} restarts={{.RestartCount}}"; done
    docker logs claude-final-demo-api-1 2>&1 | grep '"starting api"' | python -I -c "import sys,json; [print({k:v for k,v in json.loads(l).items() if k in ('msg','config')}) for l in sys.stdin]"
  } > "$G/12-profile-B-up.txt"; tail -3 "$G/12-profile-B-up.txt" ;;
b-check)
  B=https://localhost:18946; WS=$(secret PAYMENT_WEBHOOK_SECRET "$SC/demo.env")
  docker cp claude-final-demo-caddy-1:/data/caddy/pki/authorities/local/root.crt "$SC/rootB.crt" >/dev/null; curlrc "$SC/ca-b" "$SC/rootB.crt"
  AP=$(openssl rand -hex 16); DCB run --rm -e ADMIN_PASSWORD="$AP" migrate provision-admin --username ops-final 2>&1 | grep -v -i password | sed -E 's/id=[0-9a-f-]+/id=<redacted>/' | tail -1
  { echo "# smoke scripts/smoke.sh, sha=$SHA profile B via Caddy $B (web app mounted: 'unknown path envelope' gets the SPA page, documented in R1 gate/07 and R2 gate/18). $(date -Iseconds)"
    WEBHOOK_SECRET="$WS" bash scripts/smoke.sh "$B" 2>&1 | sed -E 's#[A-Za-z]:\\[^"]*\\Python3[0-9]*#<python>#g'; echo "exit=${PIPESTATUS[0]}"; } > "$G/13-smoke-profile-B.txt"
  { echo "# batching demo scripts/p5/batching_demo.sh, sha=$SHA profile B (VROOM engine). $(date -Iseconds)"
    WEBHOOK_SECRET="$WS" bash scripts/p5/batching_demo.sh "$B" 2>&1; echo "exit=$?"; } > "$G/14-batching-demo-profile-B.txt"
  { echo "# bonus live artifacts/release/R1/gate/bonus_live.sh NET=claude-final-demo_backend PGC=claude-final-demo-postgres-1, sha=$SHA profile B. $(date -Iseconds)"
    NET=claude-final-demo_backend PGC=claude-final-demo-postgres-1 PGPASSWORD=$(secret POSTGRES_PASSWORD "$SC/demo.env") WEBHOOK_SECRET="$WS" bash "$R1/bonus_live.sh" "$B" 2>&1; echo "exit=$?"; } > "$G/15-bonus-live-profile-B.txt"
  { echo "# demo payments artifacts/release/R2/gate/demopay_live.sh, sha=$SHA: profile B (DEMO_PAYMENTS on) and profile A https://localhost:18945 (off; still up for this check only). $(date -Iseconds)"
    ADMIN_USER=ops-final ADMIN_PASSWORD="$AP" PGC=claude-final-demo-postgres-1 WEBHOOK_SECRET="$WS" bash "$R2/demopay_live.sh" "$B" https://localhost:18945 "$SC/ca-a" 2>&1; echo "exit=$?"; } > "$G/16-demopay-profile-B.txt"
  { echo "# SQL invariants + cmd/invariantcheck on profile B after smoke/batching/bonus/demopay (inv.sh). sha=$SHA. Claude-executed. $(date -Iseconds)"
    PGPASSWORD=$(secret POSTGRES_PASSWORD "$SC/demo.env") bash "$R2/inv.sh" claude-final-demo-postgres-1 claude-final-demo_backend postgres tomato 2>&1; echo "exit=$?"
    metrics claude-final-demo_backend "profile B"; } > "$G/17-invariants-observability-profile-B.txt" 2>&1
  for f in 13-smoke-profile-B 14-batching-demo-profile-B 15-bonus-live-profile-B 16-demopay-profile-B 17-invariants-observability-profile-B; do printf '%s: ' $f; grep -E '^# .*(passed|overall)|^exit=' "$G/$f.txt" | tr '\n' ' '; echo; done ;;
b-down)
  { echo "# teardown claude-final-demo only $(date -Iseconds)"; DCB down -v 2>&1 | tail -2; echo "exit=$?"; } >> "$G/17-invariants-observability-profile-B.txt" ;;
esac
