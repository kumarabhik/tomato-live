#!/usr/bin/env bash
# R2-01: literal checks of the original challenge brief against a running
# deployment (routes, methods, headers, hook shapes, payment signature, order
# fields, roles). Never prints tokens, passwords or secrets.
# usage: WEBHOOK_SECRET=... [ADMIN_USER=... ADMIN_PASSWORD=...] brief_conformance.sh <base>
set -u
B=$1; TMP=$(mktemp -d); PY=python
pass=0; fail=0
check() { if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; pass=$((pass+1)); else echo "FAIL $1 -> got $3, want $2"; fail=$((fail+1)); fi; }
req() { local m=$1 p=$2 tok=$3 bf=$4; shift 4
  local a=(-s -o "$TMP/out" -w '%{http_code}' -X "$m" "$B$p" -H 'Content-Type: application/json')
  [ -n "$tok" ] && a+=(-H "Authorization: Bearer $tok"); [ -n "$bf" ] && a+=(--data-binary "@$bf"); curl "${a[@]}" "$@"; }
js() { "$PY" -c "import json,sys; d=json.load(open(sys.argv[1]),parse_float=str); print($1)" "$TMP/out"; }
body() { printf '%s' "$1" > "$TMP/$2"; echo "$TMP/$2"; }
mac() { { printf '%s.' "$1"; cat "$2"; } | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | sed 's/^.*= *//'; }
sig() { printf 't=%s,v1=%s' "$1" "$(mac "$1" "$2")"; }
ofields='",".join(k for k in ("id","status","total") if k in d)'
LAT=12.9352; LNG=77.6245; U=$(date +%s%N)

echo "## Exact test hook: POST /api/eval/actors with the brief's request body"
HB=$(body "{\"riders\":3,\"restaurants\":1,\"customers\":2,\"near\":{\"lat\":$LAT,\"lng\":$LNG},\"rider_capacity\":2}" hook.json)
check "actors hook, no auth header" 201 "$(req POST /api/eval/actors "" "$HB")"
check "response top-level keys" "['customers', 'restaurants', 'riders']" "$(js 'sorted(d)')"
check "rider element keys exactly id/token/capacity" "['capacity', 'id', 'token']" "$(js 'sorted({k for r in d["riders"] for k in r})')"
check "every rider capacity = rider_capacity" "True" "$(js 'all(r["capacity"]==2 for r in d["riders"])')"
check "restaurant element keys exactly id/token" "['id', 'token']" "$(js 'sorted({k for r in d["restaurants"] for k in r})')"
check "customer element keys exactly id/token" "['id', 'token']" "$(js 'sorted({k for r in d["customers"] for k in r})')"
check "counts 3/1/2" "3 1 2" "$(js '" ".join(str(len(d[k])) for k in ("riders","restaurants","customers"))')"
"$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); open(sys.argv[2],'w',newline='\n').write('\n'.join([d['riders'][0]['id'],d['riders'][0]['token'],d['riders'][1]['id'],d['riders'][1]['token'],d['restaurants'][0]['id'],d['restaurants'][0]['token'],d['customers'][0]['token'],d['customers'][1]['token']]))" "$TMP/out" "$TMP/ids"
mapfile -t Y < <(tr -d '\r' < "$TMP/ids"); RA=${Y[0]}; TA=${Y[1]}; RB=${Y[2]}; TB=${Y[3]}; REST=${Y[4]}; TR=${Y[5]}; TC=${Y[6]}; TC2=${Y[7]}

echo "## POST /api/riders/:id/location (pings)"
check "rider A ping" 200 "$(req POST "/api/riders/$RA/location" "$TA" "$(body "{\"lat\":$LAT,\"lng\":77.6250}" pa.json)")"
check "rider B ping (farther)" 200 "$(req POST "/api/riders/$RB/location" "$TB" "$(body "{\"lat\":12.9420,\"lng\":77.6320}" pb.json)")"
check "rider cannot ping as another rider" 403 "$(req POST "/api/riders/$RB/location" "$TA" "$TMP/pa.json")"

echo "## POST /api/orders with Idempotency-Key; order JSON has id/status/total"
OB=$(body "{\"restaurant_id\":\"$REST\",\"total\":249.50,\"items\":[{\"name\":\"Thali\",\"quantity\":1,\"price\":249.50}]}" o.json)
check "create 201" 201 "$(req POST /api/orders "$TC" "$OB" -H "Idempotency-Key: r2-brief-$U")"
check "create response has id,status,total" "id,status,total" "$(js "$ofields")"
check "create status and exact total" "PLACED 249.50" "$(js 'd["status"]+" "+str(d["total"])')"
OID=$(js 'd["id"]')
check "same key replay" 201 "$(req POST /api/orders "$TC" "$OB" -H "Idempotency-Key: r2-brief-$U")"
check "replay returns the same order" "$OID" "$(js 'd["id"]')"
check "missing Idempotency-Key rejected" 400 "$(req POST /api/orders "$TC" "$OB")"
check "rider cannot create orders (role)" 403 "$(req POST /api/orders "$TA" "$OB" -H "Idempotency-Key: r2-brief-r-$U")"
check "no token" 401 "$(req POST /api/orders "" "$OB" -H "Idempotency-Key: r2-brief-n-$U")"
check "one error format" "['code', 'message', 'request_id']" "$(js 'sorted(k for k in d["error"] if k!="details")')"

echo "## M6: only accept after payment; signed webhook exactly as the brief"
check "ACCEPTED before payment refused" 409 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"ACCEPTED"}' acc.json)")"
PB=$(body "{\"id\":\"evt_r2_brief_$U\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID\",\"amount\":249.50}}" pay.json)
check "forged signature 401" 401 "$(req POST /api/payments/webhook "" "$PB" -H "X-Signature: t=$(date +%s),v1=$(printf '0%.0s' $(seq 64))")"
check "stale signature 401" 401 "$(req POST /api/payments/webhook "" "$PB" -H "X-Signature: $(sig $(( $(date +%s) - 900 )) "$PB")")"
check "valid lowercase-hex signature 200" 200 "$(req POST /api/payments/webhook "" "$PB" -H "X-Signature: $(sig "$(date +%s)" "$PB")")"
check "applied" APPLIED "$(js 'd["outcome"]')"
check "fresh duplicate 200" 200 "$(req POST /api/payments/webhook "" "$PB" -H "X-Signature: $(sig "$(date +%s)" "$PB")")"
check "duplicate has no effect" True "$(js 'd["duplicate"]')"

echo "## D44: uppercase-hex signature of the correct HMAC (second order)"
check "second order" 201 "$(req POST /api/orders "$TC2" "$(body "{\"restaurant_id\":\"$REST\",\"total\":99}" o2.json)" -H "Idempotency-Key: r2-brief2-$U")"
OID2=$(js 'd["id"]')
PB2=$(body "{\"id\":\"evt_r2_brief_up_$U\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID2\",\"amount\":99}}" pay2.json)
T2=$(date +%s); UP=$(mac "$T2" "$PB2" | tr 'a-f' 'A-F')
check "uppercase-hex signature 200" 200 "$(req POST /api/payments/webhook "" "$PB2" -H "X-Signature: t=$T2,v1=$UP")"
check "applied (integer 99 equals total 99.00)" APPLIED "$(js 'd["outcome"]')"
check "customer cancels second order" 200 "$(req POST "/api/orders/$OID2/status" "$TC2" "$(body '{"status":"CANCELLED"}' c2.json)")"

echo "## POST /api/orders/:id/status: legal transitions with roles"
check "customer cannot mark ACCEPTED" 403 "$(req POST "/api/orders/$OID/status" "$TC" "$TMP/acc.json")"
check "restaurant ACCEPTED" 200 "$(req POST "/api/orders/$OID/status" "$TR" "$TMP/acc.json")"
check "status response has id,status,total" "id,status,total" "$(js "$ofields")"
check "restaurant cannot mark DELIVERED (role before transition)" 403 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"DELIVERED"}' dl0.json)")"
check "restaurant READY" 200 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"READY"}' rdy.json)")"
check "READY response is immediate (dispatch async)" READY "$(js 'd["status"]')"
check "illegal backward READY->ACCEPTED refused" 409 "$(req POST "/api/orders/$OID/status" "$TR" "$TMP/acc.json")"

echo "## GET /api/riders/:id/offers exact shape; nearest rider gets the offer"
OFFER=""; for i in $(seq 1 20); do req GET "/api/riders/$RA/offers" "$TA" "" >/dev/null; OFFER=$(js 'd["offers"][0]["offer_id"] if d["offers"] else ""'); [ -n "$OFFER" ] && break; sleep 1; done
check "offer reached nearest rider within 20 s" yes "$([ -n "$OFFER" ] && echo yes || echo no)"
check "offers body keys" "['offers']" "$(js 'sorted(d)')"
check "offer element keys exactly offer_id/order_id" "['offer_id', 'order_id']" "$(js 'sorted(d["offers"][0])')"
check "offer is for this order" "$OID" "$(js 'd["offers"][0]["order_id"]')"
check "farther rider has none" '{"offers":[]}' "$(req GET "/api/riders/$RB/offers" "$TB" "" >/dev/null; js 'json.dumps(d,separators=(",",":"))')"

echo "## POST /api/riders/:id/offers/:offerId/accept"
check "accept 200 (no body)" 200 "$(req POST "/api/riders/$RA/offers/$OFFER/accept" "$TA" "")"
check "accept response has id,status,total" "id,status,total" "$(js "$ofields")"
check "other rider cannot accept it" 404 "$(req POST "/api/riders/$RB/offers/$OFFER/accept" "$TB" "")"

echo "## GET /api/orders/:id"
check "GET order 200" 200 "$(req GET "/api/orders/$OID" "$TC" "")"
check "GET has id,status,total" "id,status,total" "$(js "$ofields")"
check "GET values" "$OID READY 249.50" "$(js 'd["id"]+" "+d["status"]+" "+str(d["total"])')"
check "other customer cannot read it" 404 "$(req GET "/api/orders/$OID" "$TC2" "")"

echo "## GET /api/orders/:id/track (SSE) with live rider location and ETA"
curl -s -N --max-time 8 -H "Authorization: Bearer $TC" "$B/api/orders/$OID/track" > "$TMP/sse.txt" &
SP=$!; sleep 2
req POST "/api/riders/$RA/location" "$TA" "$(body "{\"lat\":12.9356,\"lng\":77.6248}" pm.json)" >/dev/null
wait $SP
check "text/event-stream first event is order_status" order_status "$(grep -m1 '^event:' "$TMP/sse.txt" | sed 's/^event: *//' | tr -d '\r')"
check "snapshot carries status READY" yes "$(grep -m1 '^data:' "$TMP/sse.txt" | grep -q '"status":"READY"' && echo yes || echo no)"
check "live rider_location event after a ping" yes "$(grep -q '^event: rider_location' "$TMP/sse.txt" && echo yes || echo no)"
check "ETA present in stream" yes "$(grep -q 'eta' "$TMP/sse.txt" && echo yes || echo no)"
check "track without token 401" 401 "$(req GET "/api/orders/$OID/track" "" "" --max-time 3)"

echo "## M7: the brief's two support questions, from real order data via tools"
for q in "Where is my order?" "Why is it late?"; do
  check "support: $q" 200 "$(req POST /api/support/ask "$TC" "$(body "{\"order_id\":\"$OID\",\"question\":\"$q\"}" s.json)")"
  check "  status equals the order's real status" READY "$(js 'd["status"]')"
  check "  answered through tool calls" True "$(js 'len(d["tool_calls"])>0 and all("name" in t or "tool" in t for t in d["tool_calls"])')"
  check "  delay_reasons is a typed list" True "$(js 'isinstance(d["delay_reasons"],list)')"
done

echo "## Rider completes; terminal state"
check "rider PICKED_UP" 200 "$(req POST "/api/orders/$OID/status" "$TA" "$(body '{"status":"PICKED_UP"}' pu.json)")"
check "rider DELIVERED" 200 "$(req POST "/api/orders/$OID/status" "$TA" "$(body '{"status":"DELIVERED"}' dl.json)")"
check "delivered response has id,status,total" "id,status,total DELIVERED" "$(js "$ofields"'+" "+d["status"]')"

if [ -n "${ADMIN_USER:-}" ]; then
  echo "## M1 admin role and M7 delay classification for operations"
  "$PY" -c "import json,os,sys; open(sys.argv[1],'w').write(json.dumps({'username':os.environ['ADMIN_USER'],'password':os.environ['ADMIN_PASSWORD']}))" "$TMP/login.json"
  check "admin login" 200 "$(req POST /api/auth/login "" "$TMP/login.json")"
  TADM=$(js 'd.get("token") or d.get("access_token")'); rm -f "$TMP/login.json"
  check "admin reads any order" 200 "$(req GET "/api/orders/$OID" "$TADM" "")"
  check "admin overview" 200 "$(req GET /api/admin/overview "$TADM" "")"
  check "delay classification counts present" True "$(js 'd["delay"] is not None and isinstance(d["delay"]["counts"],list)')"
  echo "   delay counts: $(js 'json.dumps(d["delay"]["counts"])')"
  check "customer cannot read admin overview" 403 "$(req GET /api/admin/overview "$TC" "")"
fi

echo "## /docs and OpenAPI list every required route"
check "GET /docs" 200 "$(req GET /docs "" "")"
check "GET /openapi.json" 200 "$(req GET /openapi.json "" "")"
check "required paths documented" True "$(js 'all(p in d["paths"] for p in ["/api/orders","/api/orders/{id}/status","/api/riders/{id}/location","/api/riders/{id}/offers/{offerId}/accept","/api/orders/{id}","/api/orders/{id}/track","/api/eval/actors","/api/riders/{id}/offers","/api/payments/webhook","/api/support/ask"])')"
rm -rf "$TMP"
echo "# brief conformance: passed=$pass failed=$fail"
[ "$fail" -eq 0 ]
