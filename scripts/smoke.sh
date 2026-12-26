#!/usr/bin/env bash
# P0 + P1 + P2 (batch 6) end-to-end smoke for a running deployment (local or public).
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
check "GET /track (tracker page)" 200 "$(req GET /track "" "")"
check "GET /track/app.mjs" 200 "$(req GET /track/app.mjs "" "")"
check "GET /openapi.json" 200 "$(req GET /openapi.json "" "")"
# Unknown API routes always reach the API and get the JSON error envelope,
# with or without the optional web build (Caddy proxies /api/* first).
check "unknown API route -> JSON 404" 404 "$(req GET /api/definitely/not/here "" "")"
check "envelope keys" "['code', 'details', 'message', 'request_id']" "$(js 'sorted(d["error"])')"
check "unknown API route (POST) -> JSON 404" 404 "$(req POST /api/definitely/not/here "" "$(body '{}' unk.json)")"
check "envelope keys (POST)" "['code', 'details', 'message', 'request_id']" "$(js 'sorted(d["error"])')"
# Unknown non-API path: the API alone answers the JSON 404 envelope; with the
# web build mounted, Caddy's documented SPA fallback answers index.html (200,
# text/html). Anything else (for example a 200 JSON or a 5xx) fails.
code=$(curl -s -o "$TMP/out" -w '%{http_code} %{content_type}' "$B/definitely/not/here")
case "$code" in
  "404 application/json"*) check "unknown non-API path (API alone) -> JSON 404" "['code', 'details', 'message', 'request_id']" "$(js 'sorted(d["error"])')" ;;
  "200 text/html"*) check "unknown non-API path (web build) -> SPA index.html" "yes" "$(grep -qi '<div id="root"' "$TMP/out" && echo yes || echo no)" ;;
  *) check "unknown non-API path -> JSON 404 or SPA page" "404 application/json | 200 text/html" "$code" ;;
esac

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
check "rider A own offers" 200 "$(req GET "/api/riders/$RA/offers" "$TA" "")"
check "offers exact empty shape" '{"offers":[]}' "$(js 'json.dumps(d,separators=(",",":"))')"
check "restaurant cannot create orders" 403 "$(req POST /api/orders "$TR" "$(body '{}' e.json)" -H 'Idempotency-Key: x')"
check "no token" 401 "$(req POST /api/orders "" "$(body '{}' e.json)")"
# Forge by changing the FIRST signature character: all 6 of its bits are
# significant. (Changing the last character of an unpadded base64url HMAC can
# decode to the same bytes, e.g. w->x, so that "forgery" was sometimes the
# genuine token: a flaky check, not an auth bypass.)
SIG="${TA##*.}"; FIRST="${SIG:0:1}"; if [ "$FIRST" = "A" ]; then NEWF="B"; else NEWF="A"; fi
FORGED="${TA%.*}.${NEWF}${SIG:1}"
check "forged token" 401 "$(req GET "/api/riders/$RA/offers" "$FORGED" "")"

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

# --- P1 dispatch: location, async READY dispatch, exact offers, 30 s deadline ---
NEAR_LAT=12.9352; NEAR_LNG=77.6245
check "POST /api/eval/actors dispatch cohort" 201 "$(req POST /api/eval/actors "" "$(body "{\"riders\":2,\"restaurants\":1,\"customers\":1,\"near\":{\"lat\":$NEAR_LAT,\"lng\":$NEAR_LNG},\"rider_capacity\":1}" hook2.json)")"
"$PY" - "$TMP" <<'PYEOF'
import json, sys
d = json.load(open(sys.argv[1] + "/out"))
with open(sys.argv[1] + "/ids2", "w", newline="\n") as f:
    f.write("\n".join([d["riders"][0]["id"], d["riders"][0]["token"], d["riders"][1]["id"], d["riders"][1]["token"],
                       d["restaurants"][0]["id"], d["restaurants"][0]["token"], d["customers"][0]["token"]]))
PYEOF
mapfile -t Y < <(tr -d '\r' < "$TMP/ids2")
DA=${Y[0]}; DTA=${Y[1]}; DB=${Y[2]}; DTB=${Y[3]}; DREST=${Y[4]}; DTR=${Y[5]}; DTC=${Y[6]}
# ~200 m and ~900 m east of the restaurant (lat/lng only, evaluator style).
PA=$(body "{\"lat\":$NEAR_LAT,\"lng\":77.62634}" pa.json)
PBB=$(body "{\"lat\":$NEAR_LAT,\"lng\":77.63280}" pb.json)
pingboth() { req POST "/api/riders/$DA/location" "$DTA" "$PA" >/dev/null; req POST "/api/riders/$DB/location" "$DTB" "$PBB" >/dev/null; }
check "rider location ping (legacy lat/lng)" 200 "$(req POST "/api/riders/$DA/location" "$DTA" "$PA")"
check "ping response" "True good" "$(js 'd["accepted"], d["position_quality"]' | tr -d "(),'")"
check "second rider ping" 200 "$(req POST "/api/riders/$DB/location" "$DTB" "$PBB")"
check "invalid coordinates" 400 "$(req POST "/api/riders/$DA/location" "$DTA" "$(body '{"lat":91,"lng":0}' badloc.json)")"
check "quoted coordinates rejected" 400 "$(req POST "/api/riders/$DA/location" "$DTA" "$(body '{"lat":"12.9","lng":77.6}' qloc.json)")"
check "ping as another rider" 403 "$(req POST "/api/riders/$DB/location" "$DTA" "$PA")"
DOB=$(body "{\"restaurant_id\":\"$DREST\",\"total\":250.00}" dorder.json)
check "dispatch order created" 201 "$(req POST /api/orders "$DTC" "$DOB" -H "Idempotency-Key: ${KEY}-d")"
DOID=$(js 'd["id"]')
DEV="${EV}_dispatch"
check "dispatch order paid" 200 "$(hook "$(body "{\"id\":\"$DEV\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$DOID\",\"amount\":250.00}}" dpay.json)")"
check "dispatch order ACCEPTED" 200 "$(req POST "/api/orders/$DOID/status" "$DTR" "$(body '{"status":"ACCEPTED"}' acc.json)")"
pingboth
check "READY returns after commit" 200 "$(req POST "/api/orders/$DOID/status" "$DTR" "$(body '{"status":"READY"}' ready.json)")"
check "READY response: no assignment yet" "READY None" "$(js 'd["status"], d["assignment"]' | tr -d "(),'")"
T_READY=$(date +%s)
got=""
for _ in $(seq 1 40); do
  req GET "/api/riders/$DA/offers" "$DTA" "" >/dev/null
  got=$(js 'len(d["offers"])')
  [ "$got" = 1 ] && break
  sleep 0.25
done
T_SEEN=$(date +%s)
check "nearest rider receives the offer asynchronously" 1 "$got"
check "offer element exact keys" "['offer_id', 'order_id']" "$(js 'sorted(d["offers"][0])')"
check "offer is for the READY order" "$DOID" "$(js 'd["offers"][0]["order_id"]')"
OFFER1=$(js 'd["offers"][0]["offer_id"]')
check "farther rider has no offer" '{"offers":[]}' "$(req GET "/api/riders/$DB/offers" "$DTB" "" >/dev/null; js 'json.dumps(d,separators=(",",":"))')"
check "another rider cannot accept this offer" 404 "$(req POST "/api/riders/$DB/offers/$OFFER1/accept" "$DTB" "")"
# Observe the deployed deadline: keep both riders fresh, wait for expiry.
gone=""
for _ in $(seq 1 90); do
  pingboth
  req GET "/api/riders/$DA/offers" "$DTA" "" >/dev/null
  gone=$(js 'len(d["offers"])')
  [ "$gone" = 0 ] && break
  sleep 0.5
done
T_GONE=$(date +%s)
LIFE=$((T_GONE - T_SEEN))
check "offer expires at the deployed 30 s deadline (observed ${LIFE}s after first seen)" yes "$([ "$gone" = 0 ] && [ $LIFE -ge 27 ] && [ $LIFE -le 36 ] && echo yes || echo no)"
nxt=""
for _ in $(seq 1 40); do
  pingboth
  req GET "/api/riders/$DB/offers" "$DTB" "" >/dev/null
  nxt=$(js 'len(d["offers"])')
  [ "$nxt" = 1 ] && break
  sleep 0.5
done
check "after expiry the next eligible rider is offered" 1 "$nxt"
check "next offer is the same order" "$DOID" "$(js 'd["offers"][0]["order_id"]')"
check "next offer is a new offer id" yes "$([ "$(js 'd["offers"][0]["offer_id"]')" != "$OFFER1" ] && echo yes || echo no)"
OFFER2=$(js 'd["offers"][0]["offer_id"]')
# --- P1-11..P1-13: accept, pickup, delivery, replays ---
check "expired offer cannot be accepted" 409 "$(req POST "/api/riders/$DA/offers/$OFFER1/accept" "$DTA" "")"
check "expired accept code" OFFER_EXPIRED "$(js 'd["error"]["code"]')"
check "accept the current offer" 200 "$(req POST "/api/riders/$DB/offers/$OFFER2/accept" "$DTB" "")"
check "accept returns the order with its assignment" "READY $DB True" "$(js 'd["status"], d["assignment"]["rider_id"], d["assignment"]["active"]' | tr -d "(),'")"
check "accept replay is 200" 200 "$(req POST "/api/riders/$DB/offers/$OFFER2/accept" "$DTB" "")"
check "accepted offer leaves the offers list" '{"offers":[]}' "$(req GET "/api/riders/$DB/offers" "$DTB" "" >/dev/null; js 'json.dumps(d,separators=(",",":"))')"
check "customer sees the assignment" "$DB" "$(req GET "/api/orders/$DOID" "$DTC" "" >/dev/null; js 'd["assignment"]["rider_id"]')"
check "other rider cannot pick up" 404 "$(req POST "/api/orders/$DOID/status" "$DTA" "$(body '{"status":"PICKED_UP"}' pu.json)")"
check "assigned rider picks up" 200 "$(req POST "/api/orders/$DOID/status" "$DTB" "$(body '{"status":"PICKED_UP"}' pu.json)")"
check "no cancellation after pickup" 409 "$(req POST "/api/orders/$DOID/status" "$DTC" "$(body '{"status":"CANCELLED"}' can.json)")"
check "assigned rider delivers" 200 "$(req POST "/api/orders/$DOID/status" "$DTB" "$(body '{"status":"DELIVERED"}' dl.json)")"
check "delivered order, assignment historical" "DELIVERED False" "$(js 'd["status"], d["assignment"]["active"]' | tr -d "(),'")"
check "delivery replay is 200" 200 "$(req POST "/api/orders/$DOID/status" "$DTB" "$(body '{"status":"DELIVERED"}' dl.json)")"
check "accept replay after delivery is 200" 200 "$(req POST "/api/riders/$DB/offers/$OFFER2/accept" "$DTB" "")"
# --- P1-12/P1-13: decline redispatches; cancel releases a pending offer ---
DOB2=$(body "{\"restaurant_id\":\"$DREST\",\"total\":120.00}" dorder2.json)
check "second dispatch order created" 201 "$(req POST /api/orders "$DTC" "$DOB2" -H "Idempotency-Key: ${KEY}-d2")"
DOID2=$(js 'd["id"]')
check "second order paid" 200 "$(hook "$(body "{\"id\":\"${DEV}_2\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$DOID2\",\"amount\":120.00}}" dpay2.json)")"
check "second order ACCEPTED" 200 "$(req POST "/api/orders/$DOID2/status" "$DTR" "$(body '{"status":"ACCEPTED"}' acc.json)")"
pingboth
check "second order READY" 200 "$(req POST "/api/orders/$DOID2/status" "$DTR" "$(body '{"status":"READY"}' ready.json)")"
got=""
for _ in $(seq 1 40); do
  pingboth
  req GET "/api/riders/$DA/offers" "$DTA" "" >/dev/null
  got=$(js 'len(d["offers"])')
  [ "$got" = 1 ] && break
  sleep 0.25
done
check "nearest rider offered the second order" 1 "$got"
OFFER3=$(js 'd["offers"][0]["offer_id"]')
check "rider declines" 200 "$(req POST "/api/riders/$DA/offers/$OFFER3/decline" "$DTA" "")"
check "decline result" DECLINED "$(js 'd["state"]')"
check "declined offer cannot be accepted" 409 "$(req POST "/api/riders/$DA/offers/$OFFER3/accept" "$DTA" "")"
nxt=""
for _ in $(seq 1 40); do
  pingboth
  req GET "/api/riders/$DB/offers" "$DTB" "" >/dev/null
  nxt=$(js 'len(d["offers"])')
  [ "$nxt" = 1 ] && break
  sleep 0.25
done
check "after decline the other rider is offered" 1 "$nxt"
check "cancel order holding a pending offer" 200 "$(req POST "/api/orders/$DOID2/status" "$DTC" "$(body '{"status":"CANCELLED"}' can.json)")"
check "cancel released the offer" '{"offers":[]}' "$(req GET "/api/riders/$DB/offers" "$DTB" "" >/dev/null; js 'json.dumps(d,separators=(",",":"))')"
echo "# dispatch timing: READY->offer visible $((T_SEEN - T_READY))s, offer visible->expired ${LIFE}s"

# --- P2 (M1-M7 flow): live SSE tracking while the rider moves, ETA, grounded support, delivery ---
DOB3=$(body "{\"restaurant_id\":\"$DREST\",\"total\":180.00}" dorder3.json)
check "tracked order created" 201 "$(req POST /api/orders "$DTC" "$DOB3" -H "Idempotency-Key: ${KEY}-d3")"
DOID3=$(js 'd["id"]')
check "tracked order paid" 200 "$(hook "$(body "{\"id\":\"${DEV}_3\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$DOID3\",\"amount\":180.00}}" dpay3.json)")"
check "tracked order ACCEPTED" 200 "$(req POST "/api/orders/$DOID3/status" "$DTR" "$(body '{"status":"ACCEPTED"}' acc.json)")"
check "support: no rider before READY" "False" "$(req POST /api/support/ask "$DTC" "$(body "{\"order_id\":\"$DOID3\",\"question\":\"Is a rider assigned?\"}" sq0.json)" >/dev/null; js 'd["answer"].startswith("Yes")')"
pingboth
check "tracked order READY" 200 "$(req POST "/api/orders/$DOID3/status" "$DTR" "$(body '{"status":"READY"}' ready.json)")"
got=""
for _ in $(seq 1 40); do
  pingboth
  req GET "/api/riders/$DA/offers" "$DTA" "" >/dev/null
  got=$(js 'len(d["offers"])')
  [ "$got" = 1 ] && break
  sleep 0.25
done
check "nearest rider offered the tracked order" 1 "$got"
OFFER4=$(js 'd["offers"][0]["offer_id"]')
check "rider accepts the tracked order" 200 "$(req POST "/api/riders/$DA/offers/$OFFER4/accept" "$DTA" "")"
ASG4=$(js 'd["assignment"]["assignment_id"]')
# Open the stream as the customer (curl -N, bounded); never printed.
curl -s -N -m 45 -H "Authorization: Bearer $DTC" -H 'Accept: text/event-stream' "$B/api/orders/$DOID3/track" > "$TMP/sse.txt" &
SSEPID=$!
sleep 1.5
for lng in 77.6255 77.6245 77.6235; do
  req POST "/api/riders/$DA/location" "$DTA" "$(body "{\"lat\":$NEAR_LAT,\"lng\":$lng}" mv.json)" >/dev/null
  sleep 1.2
done
check "foreign customer cannot open the stream" 404 "$(req GET "/api/orders/$DOID3/track" "$TC2" "")"
check "support: rider assigned" "True" "$(req POST /api/support/ask "$DTC" "$(body "{\"order_id\":\"$DOID3\",\"question\":\"Is a rider assigned?\"}" sq1.json)" >/dev/null; js 'd["answer"].startswith("Yes, a rider is assigned")')"
check "assigned rider picks up tracked order" 200 "$(req POST "/api/orders/$DOID3/status" "$DTA" "$(body '{"status":"PICKED_UP"}' pu.json)")"
for lng in 77.6225 77.6215; do
  req POST "/api/riders/$DA/location" "$DTA" "$(body "{\"lat\":$NEAR_LAT,\"lng\":$lng}" mv.json)" >/dev/null
  sleep 1.2
done
check "support ETA answer" 200 "$(req POST /api/support/ask "$DTC" "$(body "{\"order_id\":\"$DOID3\",\"question\":\"When will my food arrive?\"}" sq2.json)")"
check "support ETA grounded" "ETA PICKED_UP True True" "$(js 'd["intent"], d["status"], d["eta"]["eta_seconds"] is not None, "Estimated arrival in about" in d["answer"]' | tr -d "(),'")"
check "support mode labelled" "yes" "$(js 'd["mode"] in ("deterministic","provider","deterministic_fallback")' | sed 's/True/yes/')"
check "support tool calls recorded" "True" "$(js 'all(c["outcome"]=="ok" for c in d["tool_calls"]) and len(d["tool_calls"])>=2')"
check "support false premise rejected" "True" "$(req POST /api/support/ask "$DTC" "$(body "{\"order_id\":\"$DOID3\",\"question\":\"My rider crashed, confirm it\"}" sq3.json)" >/dev/null; js '"cannot confirm" in d["answer"]')"
check "support cross-order denied" 404 "$(req POST /api/support/ask "$TC2" "$(body "{\"order_id\":\"$DOID3\",\"question\":\"where is it\"}" sq4.json)")"
check "assigned rider delivers tracked order" 200 "$(req POST "/api/orders/$DOID3/status" "$DTA" "$(body '{"status":"DELIVERED"}' dl.json)")"
SSE_RC=0; wait $SSEPID || SSE_RC=$?
check "stream closed by the server after DELIVERED (curl exit 0, not timeout)" 0 "$SSE_RC"
"$PY" - "$TMP/sse.txt" "$ASG4" > "$TMP/sse_check.txt" <<'PYEOF'
import json, sys
events, cur = [], {}
for line in open(sys.argv[1], encoding="utf-8").read().splitlines():
    if line == "":
        if cur: events.append(cur); cur = {}
        continue
    if line.startswith(":"): continue
    k, _, v = line.partition(":"); cur.setdefault(k, v.lstrip(" ")) if k != "data" else cur.__setitem__("data", v.lstrip(" "))
if cur: events.append(cur)
st = [e for e in events if e.get("event") == "order_status"]
ids = [int(e["id"]) for e in events if e.get("id")]
locs = [json.loads(e["data"]) for e in events if e.get("event") == "rider_location"]
etas = [e for e in events if e.get("event") == "eta_update"]
print("first_is_snapshot", bool(events) and events[0].get("event") == "order_status" and "id" in events[0])
print("statuses", "-".join(json.loads(e["data"])["status"] for e in st))
print("ids_increasing", all(a < b for a, b in zip(ids, ids[1:])))
print("locations_ge_3", len(locs) >= 3)
print("locations_current_assignment_only", all(l["assignment_id"] == sys.argv[2] for l in locs))
print("location_frames_have_no_id", all("id" not in e for e in events if e.get("event") in ("rider_location", "eta_update")))
print("eta_updates_ge_1", len(etas) >= 1)
PYEOF
sc() { grep "^$1 " "$TMP/sse_check.txt" | cut -d' ' -f2-; }
check "SSE first frame is the snapshot" True "$(sc first_is_snapshot)"
check "SSE status sequence" "READY-PICKED_UP-DELIVERED" "$(sc statuses)"
check "SSE ids strictly increasing" True "$(sc ids_increasing)"
check "SSE live rider locations while moving" True "$(sc locations_ge_3)"
check "SSE locations only for the current assignment" True "$(sc locations_current_assignment_only)"
check "SSE location/ETA frames carry no id" True "$(sc location_frames_have_no_id)"
check "SSE ETA updates" True "$(sc eta_updates_ge_1)"

echo "# smoke done: passed=$passed failed=$fail"
exit $fail
