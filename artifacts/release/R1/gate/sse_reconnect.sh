#!/usr/bin/env bash
# Authenticated SSE reconnect (Last-Event-ID) through Caddy. Never prints tokens.
# usage: WEBHOOK_SECRET=... sse_reconnect.sh <base>
set -u
B=$1; TMP=$(mktemp -d); PY=python
pass=0; fail=0
check() { if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; pass=$((pass+1)); else echo "FAIL $1 -> got $3, want $2"; fail=$((fail+1)); fi; }
req() { local m=$1 p=$2 tok=$3 bf=$4; shift 4
  local a=(-s -o "$TMP/out" -w '%{http_code}' -X "$m" "$B$p" -H 'Content-Type: application/json')
  [ -n "$tok" ] && a+=(-H "Authorization: Bearer $tok"); [ -n "$bf" ] && a+=(--data-binary "@$bf"); curl "${a[@]}" "$@"; }
js() { "$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); print($1)" "$TMP/out"; }
body() { printf '%s' "$1" > "$TMP/$2"; echo "$TMP/$2"; }
sig() { local mac; mac=$( { printf '%s.' "$1"; cat "$2"; } | openssl dgst -sha256 -hmac "$WEBHOOK_SECRET" -hex | sed 's/^.*= *//'); printf 't=%s,v1=%s' "$1" "$mac"; }
ids() { grep '^id:' "$1" | sed 's/^id: *//' | tr -d '\r' | tr '\n' ' ' | sed 's/ $//'; }
LAT=12.9900; LNG=77.7000
check "hook cohort" 201 "$(req POST /api/eval/actors "" "$(body "{\"riders\":1,\"restaurants\":1,\"customers\":2,\"near\":{\"lat\":$LAT,\"lng\":$LNG},\"rider_capacity\":1}" h.json)")"
"$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); open(sys.argv[2],'w',newline='\n').write('\n'.join([d['riders'][0]['id'],d['riders'][0]['token'],d['restaurants'][0]['id'],d['restaurants'][0]['token'],d['customers'][0]['token'],d['customers'][1]['token']]))" "$TMP/out" "$TMP/ids"
mapfile -t Y < <(tr -d '\r' < "$TMP/ids"); RA=${Y[0]}; TA=${Y[1]}; REST=${Y[2]}; TR=${Y[3]}; TC=${Y[4]}; TC2=${Y[5]}
PING=$(body "{\"lat\":$LAT,\"lng\":77.7015}" p.json)
req POST "/api/riders/$RA/location" "$TA" "$PING" >/dev/null
check "order created" 201 "$(req POST /api/orders "$TC" "$(body "{\"restaurant_id\":\"$REST\",\"total\":120.00}" o.json)" -H "Idempotency-Key: r1-sse-$(date +%s%N)")"
OID=$(js 'd["id"]')
PB=$(body "{\"id\":\"evt_r1_sse_$(date +%s%N)\",\"type\":\"payment.succeeded\",\"data\":{\"order_id\":\"$OID\",\"amount\":120.00}}" pay.json)
check "paid" 200 "$(req POST /api/payments/webhook "" "$PB" -H "X-Signature: $(sig "$(date +%s)" "$PB")")"
check "ACCEPTED" 200 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"ACCEPTED"}' a.json)")"
# first connection: snapshot only, then disconnect
curl -s -N -m 4 -H "Authorization: Bearer $TC" -H 'Accept: text/event-stream' "$B/api/orders/$OID/track" > "$TMP/s1.txt"
L1=$(ids "$TMP/s1.txt" | awk '{print $NF}')
echo "first stream ids: $(ids "$TMP/s1.txt")"
check "first stream starts with order_status snapshot" "event: order_status" "$(grep -m1 '^event:' "$TMP/s1.txt" | tr -d '\r')"
# changes while disconnected
req POST "/api/riders/$RA/location" "$TA" "$PING" >/dev/null
check "READY while disconnected" 200 "$(req POST "/api/orders/$OID/status" "$TR" "$(body '{"status":"READY"}' r.json)")"
OFF=""; for _ in $(seq 1 60); do req POST "/api/riders/$RA/location" "$TA" "$PING" >/dev/null; req GET "/api/riders/$RA/offers" "$TA" "" >/dev/null; OFF=$(js 'd["offers"][0]["offer_id"] if d["offers"] else ""'); [ -n "$OFF" ] && break; sleep 0.5; done
check "rider accepts while disconnected" 200 "$(req POST "/api/riders/$RA/offers/$OFF/accept" "$TA" "")"
check "PICKED_UP while disconnected" 200 "$(req POST "/api/orders/$OID/status" "$TA" "$(body '{"status":"PICKED_UP"}' pu.json)")"
req GET "/api/orders/$OID" "$TC" "" >/dev/null; V=$(js 'd.get("version")')
echo "order version now: $V (last seen id $L1)"
# reconnect with Last-Event-ID
curl -s -N -m 4 -H "Authorization: Bearer $TC" -H 'Accept: text/event-stream' -H "Last-Event-ID: $L1" "$B/api/orders/$OID/track" > "$TMP/s2.txt"
echo "reconnect ids: $(ids "$TMP/s2.txt")"
echo "reconnect events: $(grep '^event:' "$TMP/s2.txt" | tr -d '\r' | sed 's/event: //' | sort | uniq -c | tr '\n' ';')"
REP=$(awk '/^id:/{id=$2} /^event: *order_event/{print id}' "$TMP/s2.txt" | tr -d '\r' | tr '\n' ' ')
SNAP=$(awk '/^id:/{id=$2} /^event: *order_status/{print id}' "$TMP/s2.txt" | tr -d '\r' | head -1)
echo "replayed order_event ids: $REP; snapshot order_status id: $SNAP"
check "replayed ids are exactly (Last-Event-ID, version], strictly increasing" "True" "$("$PY" -c "import sys; xs=[int(x) for x in sys.argv[2].split()]; l=int(sys.argv[1]); v=int(sys.argv[3]); print(xs==list(range(l+1,v+1)))" "$L1" "$REP" "$V")"
check "snapshot after replay carries the current version" "$V" "$SNAP"
check "replay contains order_event frames before the snapshot" "True" "$(grep '^event:' "$TMP/s2.txt" | tr -d '\r' | awk 'BEGIN{s=0;e=0} /order_event/{if(!s)e++} /order_status/{s=1} END{print (e>0 && s==1) ? "True":"False"}')"
check "replayed statuses include READY and PICKED_UP" "True" "$(grep -c '"READY"' "$TMP/s2.txt" | awk '{print ($1>0)?"T":"F"}')$(grep -c '"PICKED_UP"' "$TMP/s2.txt" | awk '{print ($1>0)?"rue":"F"}')"
check "reconnect without token" 401 "$(curl -s -o /dev/null -w '%{http_code}' -m 4 -H 'Last-Event-ID: 1' "$B/api/orders/$OID/track")"
check "reconnect as foreign customer" 404 "$(curl -s -o /dev/null -w '%{http_code}' -m 4 -H "Authorization: Bearer $TC2" -H 'Last-Event-ID: 1' "$B/api/orders/$OID/track")"
check "token in query string not accepted" 401 "$(curl -s -o /dev/null -w '%{http_code}' -m 4 "$B/api/orders/$OID/track?access_token=$TC")"
echo "# sse reconnect done: passed=$pass failed=$fail"
rm -rf "$TMP"; [ $fail = 0 ]
