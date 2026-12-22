#!/usr/bin/env bash
# P0 end-to-end smoke for a running deployment (local or public).
#
#   WEBHOOK_SECRET=... scripts/smoke.sh [base_url]
#
# base_url defaults to http://127.0.0.1:8080. WEBHOOK_SECRET must be the
# deployment's PAYMENT_WEBHOOK_SECRET (the eval deployment uses the
# evaluator's documented test secret). Requires EVAL_MODE=true on the target
# (it provisions actors through the hook) and a running worker (it waits for a
# mock refund to complete).
#
# Requires curl, openssl and python3. Never prints tokens, secrets or
# signatures. Runs every check; exits 1 if any check failed.
set -euo pipefail
B="${1:-http://127.0.0.1:8080}"
: "${WEBHOOK_SECRET:?set WEBHOOK_SECRET to the deployment webhook secret}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
PY=""
for cand in python3 python; do
  if command -v "$cand" >/dev/null 2>&1 && "$cand" -c 'import sys' >/dev/null 2>&1; then PY="$cand"; break; fi
done
[ -n "$PY" ] || { echo "python3 is required"; exit 2; }
command -v openssl >/dev/null || { echo "openssl is required"; exit 2; }

fail=0; passed=0
check() { # name expected actual
  if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; passed=$((passed+1)); else echo "FAIL $1 -> got $3, want $2"; fail=1; fi
}
# req METHOD PATH TOKEN BODYFILE [extra curl args...] -> prints status, body in $TMP/out
req() {
  local m=$1 p=$2 tok=$3 bf=$4; shift 4
  local args=(-s -o "$TMP/out" -w '%{http_code}' -X "$m" "$B$p" -H 'Content-Type: application/json')
  [ -n "$tok" ] && args+=(-H "Authorization: Bearer $tok")
  [ -n "$bf" ] && args+=(--data-binary "@$bf")
  curl "${args[@]}" "$@"
}
# File paths go in argv (not inline code) so Git Bash converts them for a
# Windows Python too.
js() { "$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); print($1)" "$TMP/out"; }
body() { printf '%s' "$1" > "$TMP/$2"; echo "$TMP/$2"; }
sig() { # ts file -> header value t=..,v1=..
  local mac
  mac=$( { printf '%s.' "$1"; cat "$2"; } | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | sed 's/^.*= *//')
  printf 't=%s,v1=%s' "$1" "$mac"
}
hook() { # file [ts]
  local ts=${2:-$(date +%s)}
  req POST /api/payments/webhook "" "$1" -H "X-Signature: $(sig "$ts" "$1")"
}

echo "# smoke base=$B at $(date -u +%FT%TZ)"
check "GET /health/live" 200 "$(req GET /health/live "" "")"
check "GET /health/ready" 200 "$(req GET /health/ready "" "")"
check "GET /docs" 200 "$(req GET /docs "" "")"
check "GET /openapi.json" 200 "$(req GET /openapi.json "" "")"
check "unknown path envelope" 404 "$(req GET /definitely/not/here "" "")"
check "envelope keys" "['code', 'details', 'message', 'request_id']" "$(js 'sorted(d["error"])')"

# --- evaluator actor hook (exact shape, no auth header) ---
check "POST /api/eval/actors 100/10/200" 201 "$(req POST /api/eval/actors "" "$(body '{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}' hook.json)")"
"$PY" - "$TMP" <<'EOF'
import json, sys
d = json.load(open(sys.argv[1] + "/out"))
assert sorted(d) == ["customers", "restaurants", "riders"], sorted(d)
assert [len(d[k]) for k in ("riders", "restaurants", "customers")] == [100, 10, 200]
assert all(sorted(r) == ["capacity", "id", "token"] and r["capacity"] == 2 for r in d["riders"])
assert all(sorted(x) == ["id", "token"] for k in ("restaurants", "customers") for x in d[k])
with open(sys.argv[1] + "/ids", "w", newline="\n") as f:
    f.write("\n".join([d["riders"][0]["id"], d["riders"][0]["token"], d["riders"][1]["id"],
                       d["customers"][0]["token"], d["customers"][1]["token"],
                       d["restaurants"][0]["id"], d["restaurants"][0]["token"], d["restaurants"][1]["token"]]))
print("PASS actor hook exact shape and counts 100/10/200")
EOF
passed=$((passed+1))
mapfile -t X < <(tr -d '\r' < "$TMP/ids")
RA=${X[0]}; TA=${X[1]}; RB=${X[2]}; TC=${X[3]}; TC2=${X[4]}; REST=${X[5]}; TR=${X[6]}; TR2=${X[7]}

# --- roles ---
check "rider A -> rider B offers (ownership)" 403 "$(req GET "/api/riders/$RB/offers" "$TA" "")"
check "rider A own offers (P1, honest 501)" 501 "$(req GET "/api/riders/$RA/offers" "$TA" "")"
check "restaurant cannot create orders" 403 "$(req POST /api/orders "$TR" "$(body '{}' e.json)" -H 'Idempotency-Key: x')"
check "no token" 401 "$(req POST /api/orders "" "$(body '{}' e.json)")"
check "forged token" 401 "$(req GET "/api/riders/$RA/offers" "${TA%?}x" "")"

# --- orders + idempotency ---
KEY="smoke-$(date +%s)-$RANDOM"
OB=$(body "{\"restaurant_id\":\"$REST\",\"total\":499.00,\"dropoff\":{\"lat\":12.9761,\"lng\":77.6012},\"items\":[{\"name\":\"Meal\",\"quantity\":1,\"price\":449.00}]}" order.json)
check "create order" 201 "$(req POST /api/orders "$TC" "$OB" -H "Idempotency-Key: $KEY")"
OID=$(js 'd["id"]'); cp "$TMP/out" "$TMP/first.json"
check "order shape id/status/total" "PLACED 499.00 PENDING 1" "$("$PY" -c "import json,sys;d=json.load(open(sys.argv[1]),parse_float=str);print(d['status'],d['total'],d['payment_status'],d['version'])" "$TMP/first.json")"
check "missing Idempotency-Key" 400 "$(req POST /api/orders "$TC" "$OB")"
check "identical retry replays" 201 "$(req POST /api/orders "$TC" "$OB" -H "Idempotency-Key: $KEY")"
check "replay is byte-identical" same "$(cmp -s "$TMP/out" "$TMP/first.json" && echo same || echo different)"
EQ=$(body "{\"restaurantId\":\"$REST\",\"total\":499,\"delivery_location\":{\"lng\":77.6012,\"lat\":12.9761},\"items\":[{\"price\":449,\"name\":\"Meal\",\"quantity\":1}]}" eq.json)
check "equivalent normalized retry" 201 "$(req POST /api/orders "$TC" "$EQ" -H "Idempotency-Key: $KEY")"
check "equivalent retry -> same order id" "$OID" "$(js 'd["id"]')"
CB=$(body "{\"restaurant_id\":\"$REST\",\"total\":500.00,\"dropoff\":{\"lat\":12.9761,\"lng\":77.6012}}" conflict.json)
check "same key, different body" 409 "$(req POST /api/orders "$TC" "$CB" -H "Idempotency-Key: $KEY")"
check "GET own order" 200 "$(req GET "/api/orders/$OID" "$TC" "")"
check "GET other customer's order (no leak)" 404 "$(req GET "/api/orders/$OID" "$TC2" "")"
check "GET as owning restaurant" 200 "$(req GET "/api/orders/$OID" "$TR" "")"
check "GET as other restaurant" 404 "$(req GET "/api/orders/$OID" "$TR2" "")"

# --- paid gate + signed webhook ---
check "accept before payment" 409 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"ACCEPTED"}' acc.json)")"
check "accept before payment code" PAYMENT_REQUIRED "$(js 'd["error"]["code"]')"
EV="evt_smoke_$(date +%s)_$RANDOM"
PB=$(body "{\"id\":\"$EV\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID\",\"amount\":499.00}}" pay.json)
check "forged signature" 401 "$(req POST /api/payments/webhook "" "$PB" -H "X-Signature: t=$(date +%s),v1=$(printf '0%.0s' $(seq 64))")"
check "stale signature (400s old)" 401 "$(hook "$PB" $(( $(date +%s) - 400 )))"
cp "$PB" "$TMP/mod.json"; sed -i 's/499.00/499.01/' "$TMP/mod.json"
check "body modified after signing" 401 "$(req POST /api/payments/webhook "" "$TMP/mod.json" -H "X-Signature: $(sig "$(date +%s)" "$PB")")"
check "valid signed payment" 200 "$(hook "$PB")"
check "payment outcome" "APPLIED False" "$(js 'd["outcome"], d["duplicate"]' | tr -d "(),'")"
check "fresh duplicate" 200 "$(hook "$PB")"
check "duplicate has no effect" "APPLIED True" "$(js 'd["outcome"], d["duplicate"]' | tr -d "(),'")"
CONF=$(body "{\"id\":\"$EV\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID\",\"amount\":498.00}}" payc.json)
check "same event id, different content" 409 "$(hook "$CONF")"
check "order is PAID, version 2" "PAID 2" "$(req GET "/api/orders/$OID" "$TC" "" >/dev/null; js 'd["payment_status"], d["version"]' | tr -d "(),'")"
EX=$(body "{\"id\":\"${EV}_extra\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID\",\"amount\":499}}" extra.json)
check "distinct extra payment" 200 "$(hook "$EX")"
check "extra payment outcome" EXTRA_PAYMENT "$(js 'd["outcome"]')"

# --- amount correction keeps the event id usable ---
check "create second order" 201 "$(req POST /api/orders "$TC" "$OB" -H "Idempotency-Key: ${KEY}-2")"
OID2=$(js 'd["id"]')
BAD=$(body "{\"id\":\"${EV}_fix\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID2\",\"amount\":1.00}}" bad.json)
check "wrong amount rejected" 422 "$(hook "$BAD")"
FIX=$(body "{\"id\":\"${EV}_fix\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID2\",\"amount\":499.00}}" fix.json)
check "corrected event, same id" 200 "$(hook "$FIX")"
check "corrected event applied" APPLIED "$(js 'd["outcome"]')"

# --- lifecycle ---
check "restaurant ACCEPTED after payment" 200 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"ACCEPTED"}' acc.json)")"
check "READY (dispatcher is P1)" 501 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"READY"}' ready.json)")"
check "READY code" DISPATCH_NOT_READY "$(js 'd["error"]["code"]')"
check "customer cancels paid order" 200 "$(req POST "/api/orders/$OID/status" "$TC" "$(body '{"status":"CANCELLED"}' can.json)")"
check "cancel -> refund pending" "CANCELLED REFUND_PENDING" "$(js 'd["status"], d["payment_status"]' | tr -d "(),'")"
check "repeat cancel is a no-op" 200 "$(req POST "/api/orders/$OID/status" "$TC" "$(body '{"status":"CANCELLED"}' can.json)")"
st=""
for _ in $(seq 1 40); do
  req GET "/api/orders/$OID" "$TC" "" >/dev/null
  st=$(js 'd["payment_status"]')
  [ "$st" = REFUNDED ] && break
  sleep 0.5
done
check "worker completes the mock refund" REFUNDED "$st"
LATE=$(body "{\"id\":\"${EV}_late\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID\",\"amount\":499.00}}" late.json)
check "late payment on cancelled order" 200 "$(hook "$LATE")"
check "late payment does not resurrect" LATE_PAYMENT_CANCELLED "$(js 'd["outcome"]')"
check "order still CANCELLED" CANCELLED "$(req GET "/api/orders/$OID" "$TC" "" >/dev/null; js 'd["status"]')"

echo "# smoke done: passed=$passed failed=$fail"
exit $fail
