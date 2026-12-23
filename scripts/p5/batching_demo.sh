#!/usr/bin/env bash
# P5 live batching demo (batch 9). Needs a target with EVAL_MODE=true and
# FEATURE_BATCHING=true. One rider of capacity 2 at the restaurant takes
# order A, then order B is dispatched while A is still on the rider's route:
# the worker plans B into the route (exact or VROOM) and, if feasible, the
# offer carries a route_version-fenced proposal that accept applies.
# If B's route is infeasible the rider is skipped for that attempt and the
# 90 s age guard falls back to nearest + FIFO — both outcomes are legal; the
# demo reports which one happened. Never prints tokens or secrets.
#
#   WEBHOOK_SECRET=... scripts/p5/batching_demo.sh <base_url>
set -euo pipefail
B="$1"
: "${WEBHOOK_SECRET:?set WEBHOOK_SECRET}"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
PY=python3; command -v python3 >/dev/null 2>&1 && python3 -c 'import sys' 2>/dev/null || PY=python
fail=0; passed=0
check() { if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; passed=$((passed+1)); else echo "FAIL $1 -> got $3, want $2"; fail=1; fi; }
req() {
  local m=$1 p=$2 tok=$3 bf=$4; shift 4
  local args=(-s -o "$TMP/out" -w '%{http_code}' -X "$m" "$B$p" -H 'Content-Type: application/json')
  [ -n "$tok" ] && args+=(-H "Authorization: Bearer $tok")
  [ -n "$bf" ] && args+=(--data-binary "@$bf")
  curl "${args[@]}" "$@"
}
js() { "$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); print($1)" "$TMP/out" | tr -d '\r'; }
body() { printf '%s' "$1" > "$TMP/$2"; echo "$TMP/$2"; }
hook() {
  local ts mac; ts=$(date +%s)
  mac=$( { printf '%s.' "$ts"; cat "$1"; } | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | sed 's/^.*= *//')
  req POST /api/payments/webhook "" "$1" -H "X-Signature: t=$ts,v1=$mac"
}
echo "# batching demo base=$B at $(date -u +%FT%TZ)"
N_LAT=12.9101; N_LNG=77.6012
check "eval actors (1 rider cap 2, 1 restaurant, 2 customers)" 201 "$(req POST /api/eval/actors "" "$(body "{\"riders\":1,\"restaurants\":1,\"customers\":2,\"near\":{\"lat\":$N_LAT,\"lng\":$N_LNG},\"rider_capacity\":2}" a.json)")"
"$PY" - "$TMP" <<'PYEOF'
import json, sys
d = json.load(open(sys.argv[1] + "/out"))
with open(sys.argv[1] + "/ids", "w", newline="\n") as f:
    f.write("\n".join([d["riders"][0]["id"], d["riders"][0]["token"], d["restaurants"][0]["id"], d["restaurants"][0]["token"],
                       d["customers"][0]["token"], d["customers"][1]["token"]]))
PYEOF
mapfile -t Y < <(tr -d '\r' < "$TMP/ids")
R=${Y[0]}; RT=${Y[1]}; REST=${Y[2]}; TR=${Y[3]}; C1=${Y[4]}; C2=${Y[5]}
P=$(body "{\"lat\":$N_LAT,\"lng\":$N_LNG}" p.json)
ping() { req POST "/api/riders/$R/location" "$RT" "$P" >/dev/null; }
order() { # customer-token suffix -> order id in $OID
  req POST /api/orders "$1" "$(body "{\"restaurant_id\":\"$REST\",\"total\":180.00}" o$2.json)" -H "Idempotency-Key: b9demo-$2-$(date +%s%N)" >"$TMP/code"
  check "order $2 created" 201 "$(cat "$TMP/code")"
  OID=$(js 'd["id"]')
  check "order $2 paid" 200 "$(hook "$(body "{\"id\":\"evt_b9demo_$2_$(date +%s%N)\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID\",\"amount\":180.00}}" pay$2.json)")"
  check "order $2 ACCEPTED" 200 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"ACCEPTED"}' acc.json)")"
  ping
  check "order $2 READY" 200 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"READY"}' rdy.json)")"
}
await_offer() { # order id -> offer id in $OFF (polls up to 150 s, pinging)
  OFF=""
  for _ in $(seq 1 300); do
    ping
    req GET "/api/riders/$R/offers" "$RT" "" >/dev/null
    OFF=$(js 'next((o["offer_id"] for o in d["offers"] if o["order_id"]=="'"$1"'"), "")')
    [ -n "$OFF" ] && return 0
    sleep 0.5
  done
}
order "$C1" A; OA=$OID
await_offer "$OA"; check "rider offered order A" yes "$([ -n "$OFF" ] && echo yes || echo no)"
check "rider accepts A" 200 "$(req POST "/api/riders/$R/offers/$OFF/accept" "$RT" "")"
T0=$(date +%s)
order "$C2" B; OB=$OID
await_offer "$OB"; T1=$(date +%s)
check "rider (holding A) offered order B" yes "$([ -n "$OFF" ] && echo yes || echo no)"
echo "INFO order B offered $((T1 - T0)) s after READY (>= 90 s means the age guard fell back to nearest + FIFO)"
check "rider accepts B" 200 "$(req POST "/api/riders/$R/offers/$OFF/accept" "$RT" "")"
check "B assignment active" "True" "$(req GET "/api/orders/$OB" "$C2" "" >/dev/null; js 'd["assignment"]["active"]')"
# Finish both orders in the rider's planned order is not observable over the
# public API; complete them pickup-first, which every plan allows.
for o in "$OA" "$OB"; do
  check "pickup $o" 200 "$(req POST "/api/orders/$o/status" "$RT" "$(body '{"status":"PICKED_UP"}' pu.json)")"
done
for o in "$OA" "$OB"; do
  check "deliver $o" 200 "$(req POST "/api/orders/$o/status" "$RT" "$(body '{"status":"DELIVERED"}' dl.json)")"
done
echo "# batching demo done: passed=$passed failed=$fail"
exit $fail
