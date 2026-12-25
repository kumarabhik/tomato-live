#!/usr/bin/env bash
# R2-03: live checks of the demo payment route POST /api/demo/orders/{id}/pay
# (ADR D43), the remaining Codex handoff item. Never prints tokens or secrets.
# usage: ADMIN_USER=... ADMIN_PASSWORD=... PGC=<demo postgres container> \
#        demopay_live.sh <demo base (DEMO_PAYMENTS on)> <evaluator base (DEMO_PAYMENTS off)> <evaluator curl home>
set -u
B=$1; BA=$2; HA=$3; TMP=$(mktemp -d); PY=python; pass=0; fail=0
check() { if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; pass=$((pass+1)); else echo "FAIL $1 -> got $3, want $2"; fail=$((fail+1)); fi; }
req() { local m=$1 p=$2 tok=$3 bf=$4; shift 4
  local a=(-s -o "$TMP/out" -D "$TMP/hdr" -w '%{http_code}' -X "$m" "$B$p" -H 'Content-Type: application/json')
  [ -n "$tok" ] && a+=(-H "Authorization: Bearer $tok"); [ -n "$bf" ] && a+=(--data-binary "@$bf"); curl "${a[@]}" "$@"; }
js() { "$PY" -c "import json,sys; d=json.load(open(sys.argv[1]),parse_float=str); print($1)" "$TMP/out"; }
body() { printf '%s' "$1" > "$TMP/$2"; echo "$TMP/$2"; }
sql() { docker exec -i "$PGC" psql -U tomato -d tomato -At -c "$1"; }
U=$(date +%s%N); LAT=13.0827; LNG=80.2707

check "hook cohort (demo)" 201 "$(req POST /api/eval/actors "" "$(body "{\"riders\":1,\"restaurants\":1,\"customers\":2,\"near\":{\"lat\":$LAT,\"lng\":$LNG},\"rider_capacity\":2}" h.json)")"
"$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); open(sys.argv[2],'w',newline='\n').write('\n'.join([d['riders'][0]['token'],d['restaurants'][0]['id'],d['restaurants'][0]['token'],d['customers'][0]['token'],d['customers'][1]['token']]))" "$TMP/out" "$TMP/ids"
mapfile -t Y < <(tr -d '\r' < "$TMP/ids"); TRD=${Y[0]}; REST=${Y[1]}; TR=${Y[2]}; TC=${Y[3]}; TC2=${Y[4]}
"$PY" -c "import json,os,sys; open(sys.argv[1],'w').write(json.dumps({'username':os.environ['ADMIN_USER'],'password':os.environ['ADMIN_PASSWORD']}))" "$TMP/login.json"
check "admin login" 200 "$(req POST /api/auth/login "" "$TMP/login.json")"; TADM=$(js 'd.get("token") or d.get("access_token")'); rm -f "$TMP/login.json"
check "order (total 321.50)" 201 "$(req POST /api/orders "$TC" "$(body "{\"restaurant_id\":\"$REST\",\"total\":321.50}" o.json)" -H "Idempotency-Key: r2-demopay-$U")"
OID=$(js 'd["id"]')

echo "## Absent on the evaluator profile (DEMO_PAYMENTS off)"
check "evaluator profile: route is 404" 404 "$(CURL_HOME=$HA curl -s -o /dev/null -w '%{http_code}' -X POST "$BA/api/demo/orders/$OID/pay" -H "Authorization: Bearer $TC")"

echo "## Authorization"
check "no token" 401 "$(req POST "/api/demo/orders/$OID/pay" "" "")"
check "rider" 403 "$(req POST "/api/demo/orders/$OID/pay" "$TRD" "")"
check "restaurant" 403 "$(req POST "/api/demo/orders/$OID/pay" "$TR" "")"
check "admin" 403 "$(req POST "/api/demo/orders/$OID/pay" "$TADM" "")"
check "another customer: same as missing" 404 "$(req POST "/api/demo/orders/$OID/pay" "$TC2" "")"
check "unknown order" 404 "$(req POST "/api/demo/orders/00000000-0000-4000-8000-000000000000/pay" "$TC" "")"
check "bad uuid" 400 "$(req POST "/api/demo/orders/not-a-uuid/pay" "$TC" "")"
check "no receipt after refused attempts" 0 "$(sql "SELECT count(*) FROM payment_receipts WHERE order_id='$OID'")"

echo "## Payment: server-authoritative amount; body ignored"
check "pay with a hostile body (amount 1, other order id)" 200 "$(req POST "/api/demo/orders/$OID/pay" "$TC" "$(body '{"amount":1,"order_id":"00000000-0000-4000-8000-000000000000","id":"evt_attacker"}' hb.json)")"
check "  APPLIED, mock, not duplicate" "APPLIED True False" "$(js 'd["outcome"]+" "+str(d["mock"])+" "+str(d["duplicate"])')"
check "  fixed event id" "evt_demo_$OID" "$(js 'd["event_id"]')"
check "  Cache-Control no-store" yes "$(grep -qi '^cache-control: *no-store' "$TMP/hdr" && echo yes || echo no)"
check "  no signature or secret material in the response" False "$(js '"v1=" in json.dumps(d) or "whsec" in json.dumps(d) or "signature" in json.dumps(d).lower()')"
check "  DB: one receipt at the stored total" "1|321.50" "$(sql "SELECT count(*)||'|'||max(amount) FROM payment_receipts WHERE order_id='$OID'")"
check "  attacker event id never recorded" 0 "$(sql "SELECT count(*) FROM payment_events WHERE provider_event_id='evt_attacker'" 2>/dev/null || sql "SELECT count(*) FROM payment_receipts WHERE provider_event_id='evt_attacker'")"
check "  order payment_status PAID, lifecycle still PLACED" "PLACED PAID" "$(req GET "/api/orders/$OID" "$TC" "" >/dev/null; js 'd["status"]+" "+d["payment_status"]')"
check "replay" 200 "$(req POST "/api/demo/orders/$OID/pay" "$TC" "")"
check "  duplicate" True "$(js 'd["duplicate"]')"
check "  still one receipt" 1 "$(sql "SELECT count(*) FROM payment_receipts WHERE order_id='$OID'")"

echo "## Late payment after cancellation: refunded exactly once"
check "order 2" 201 "$(req POST /api/orders "$TC" "$(body "{\"restaurant_id\":\"$REST\",\"total\":77}" o2.json)" -H "Idempotency-Key: r2-demopay2-$U")"
OID2=$(js 'd["id"]')
check "customer cancels unpaid order" 200 "$(req POST "/api/orders/$OID2/status" "$TC" "$(body '{"status":"CANCELLED"}' c.json)")"
check "demo pay after cancellation" 200 "$(req POST "/api/demo/orders/$OID2/pay" "$TC" "")"
check "  LATE_PAYMENT_CANCELLED" LATE_PAYMENT_CANCELLED "$(js 'd["outcome"]')"
check "  replay is a duplicate" True "$(req POST "/api/demo/orders/$OID2/pay" "$TC" "" >/dev/null; js 'd["duplicate"]')"
R=""; for i in $(seq 1 20); do R=$(sql "SELECT count(*)||'|'||coalesce(sum(r.amount),0) FROM refunds r JOIN payment_receipts p ON p.id=r.receipt_id WHERE p.order_id='$OID2'"); [ "$R" = "1|77.00" ] && break; sleep 1; done
check "  DB: exactly one refund for the receipt amount" "1|77.00" "$R"
check "  DB: order stays CANCELLED, receipt not applied" "CANCELLED|false" "$(sql "SELECT o.status||'|'||p.applied_to_order FROM orders o JOIN payment_receipts p ON p.order_id=o.id WHERE o.id='$OID2'")"

echo "## Rate-limit category (FEATURE_RATE_LIMIT on in this profile)"
N429=0; for i in $(seq 1 80); do c=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$B/api/demo/orders/$OID/pay" -H "Authorization: Bearer $TC"); [ "$c" = 429 ] && N429=$((N429+1)); done
echo "   80 sequential demo-pay replays via Caddy: $N429 x 429 (order_status budget 20/s burst 60; sequential TLS may stay under it)"
check "  still exactly one receipt after the replays" 1 "$(sql "SELECT count(*) FROM payment_receipts WHERE order_id='$OID'")"
rm -rf "$TMP"
echo "# demo pay live: passed=$pass failed=$fail"
[ "$fail" -eq 0 ]
