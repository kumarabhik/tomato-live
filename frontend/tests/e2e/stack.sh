#!/usr/bin/env bash
# Isolated real backend for the frontend E2E suite.
#   tests/e2e/stack.sh up [flags-off|flags-on]   start PostgreSQL + Redis + migrate + api + worker (project tomato-fe)
#   tests/e2e/stack.sh down                      stop it and delete ITS OWN volumes (project tomato-fe only)
# Secrets are generated per stack into frontend/.e2e/stack.env (gitignored,
# never printed). EVAL_MODE=true always.
#   flags-off (default): every optional feature flag off (evaluator baseline).
#   flags-on: compose.fe.flags.yaml adds rate limiting, surge heatmap, VROOM
#   batching, a self-hosted OSRM on a synthetic grid and a private Prometheus.
# TOMATO_FE_IMAGE selects the backend image (default tomato:fe-f2), built from
# an exact commit: git archive <sha> | docker build -t tomato:fe-f2 -
set -euo pipefail
cd "$(dirname "$0")/../.."               # frontend/
ROOT="$(cd .. && pwd)"
ENV_FILE=".e2e/stack.env"
IMAGE="${TOMATO_FE_IMAGE:-tomato:fe-f2}"
PROFILE="${2:-flags-off}"
OSRM_DIR="$(pwd)/.e2e/osrm"
OSRM_IMAGE="ghcr.io/project-osrm/osrm-backend:v6.0.0"
export TOMATO_FE_IMAGE="$IMAGE" OSRM_DATA_DIR="$OSRM_DIR"
DC=(docker compose -p tomato-fe -f "$ROOT/deploy/compose.yaml" -f tests/e2e/compose.fe.yaml --env-file "$ENV_FILE")
case "$PROFILE" in
  flags-off) ;;
  flags-on) DC+=(-f "$ROOT/deploy/compose.vroom.yaml" -f tests/e2e/compose.fe.flags.yaml) ;;
  *) echo "profile must be flags-off or flags-on" >&2; exit 2 ;;
esac

# Synthetic OSRM grid (deploy/osrm/make_grid.py; no real map data), built once.
prepare_osrm() {
  [ -f "$OSRM_DIR/grid.osrm.mldgr" ] && return 0
  mkdir -p "$OSRM_DIR"
  python "$ROOT/deploy/osrm/make_grid.py" "$OSRM_DIR/grid.osm"
  for step in "osrm-extract -p /opt/car.lua /data/grid.osm" "osrm-partition /data/grid.osrm" "osrm-customize /data/grid.osrm"; do
    MSYS_NO_PATHCONV=1 docker run --rm -v "$OSRM_DIR:/data" "$OSRM_IMAGE" $step >/dev/null
  done
}

rand() { node -e "process.stdout.write(require('crypto').randomBytes($1).toString('hex'))"; }

case "${1:-}" in
  up)
    docker image inspect "$IMAGE" >/dev/null 2>&1 || { echo "missing $IMAGE: build it with: git archive <sha> | docker build -t $IMAGE -" >&2; exit 1; }
    mkdir -p .e2e
    [ "$PROFILE" = flags-on ] && prepare_osrm
    if [ ! -f "$ENV_FILE" ]; then
      umask 077
      {
        echo "POSTGRES_PASSWORD=$(rand 16)"
        echo "JWT_SIGNING_KEY=$(rand 32)"
        echo "PAYMENT_WEBHOOK_SECRET=whsec_fe_$(rand 16)"
        echo "ADMIN_PASSWORD=$(rand 12)"
        echo "ADMIN_USERNAME=ops-e2e"
        echo "EVAL_MODE=true"
        echo "API_PORT=18190"
        echo "PG_PORT=55590"
        echo "REDIS_PORT=56590"
      } > "$ENV_FILE"
    fi
    # --remove-orphans: switching flags-on -> flags-off drops osrm/vroom/prometheus.
    "${DC[@]}" up -d --wait --no-build --remove-orphans
    # Provision the operator account used by the admin tests.
    set -a; . "./$ENV_FILE"; set +a
    MSYS_NO_PATHCONV=1 "${DC[@]}" exec -T -e ADMIN_PASSWORD="$ADMIN_PASSWORD" api /tomato provision-admin --username "$ADMIN_USERNAME" >/dev/null
    curl -fsS "http://127.0.0.1:${API_PORT}/health/ready" >/dev/null
    echo "tomato-fe backend ready on http://127.0.0.1:${API_PORT} (profile $PROFILE, image $IMAGE $(docker image inspect -f '{{.Id}}' "$IMAGE" | cut -c1-19))"
    ;;
  down)
    [ -f "$ENV_FILE" ] || { echo "no stack env; nothing to stop"; exit 0; }
    # Include every overlay so flags-on services are removed too.
    docker compose -p tomato-fe -f "$ROOT/deploy/compose.yaml" -f tests/e2e/compose.fe.yaml -f "$ROOT/deploy/compose.vroom.yaml" -f tests/e2e/compose.fe.flags.yaml --env-file "$ENV_FILE" down -v --remove-orphans
    rm -f "$ENV_FILE"
    ;;
  *) echo "usage: $0 up|down" >&2; exit 2 ;;
esac
