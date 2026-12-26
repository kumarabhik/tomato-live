#!/usr/bin/env bash
# Profile B host-side live checks: rate limit 429 and the demo payment route.
# Never prints tokens. Run ON the demo host (it uses docker for the internal
# network burst and the database assertions).
# usage: NET=<project>_backend PGC=<project>-postgres-1 bonus_live.sh <base>
#
# FINAL-09 copy of artifacts/release/R1/gate/bonus_live.sh (kept unchanged as
# historical evidence). One fix: test isolation of the burst check. The TLS
# context phase spends the same rider's offer_poll bucket, so the burst phase
# now first waits for the bucket to refill (burst 10 at 5/s: full after 2 s).
# The assertions are unchanged.
set -u
B=$1; : "${NET:?set NET to the demo backend network}"; : "${PGC:?set PGC to the demo PostgreSQL container}"; TMP=$(mktemp -d); PY=python; pass=0; fail=0
check() { if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; pass=$((pass+1)); else echo "FAIL $1 -> got $3, want $2"; fail=$((fail+1)); fi; }
req() { local m=$1 p=$2 tok=$3 bf=$4; shift 4
  local a=(-s -o "$TMP/out" -w '%{http_code}' -X "$m" "$B$p" -H 'Content-Type: application/json')
  [ -n "$tok" ] && a+=(-H "Authorization: Bearer $tok"); [ -n "$bf" ] && a+=(--data-binary "@$bf"); curl "${a[@]}" "$@"; }
js() { "$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); print($1)" "$TMP/out"; }
body() { printf '%s' "$1" > "$TMP/$2"; echo "$TMP/$2"; }
LAT=13.0100; LNG=77.5500
check "hook cohort" 201 "$(req POST /api/eval/actors "" "$(body "{\"riders\":1,\"restaurants\":1,\"customers\":2,\"near\":{\"lat\":$LAT,\"lng\":$LNG},\"rider_capacity\":2}" h.json)")"
"$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); open(sys.argv[2],'w',newline='\n').write('\n'.join([d['riders'][0]['id'],d['riders'][0]['token'],d['restaurants'][0]['id'],d['restaurants'][0]['token'],d['customers'][0]['token'],d['customers'][1]['token']]))" "$TMP/out" "$TMP/ids"
mapfile -t Y < <(tr -d '\r' < "$TMP/ids"); RA=${Y[0]}; TA=${Y[1]}; REST=${Y[2]}; TR=${Y[3]}; TC=${Y[4]}; TC2=${Y[5]}

echo "== rate limit: offer_poll budget 5/s burst 10, one rider"
export RT=$TA U="$B/api/riders/$RA/offers"
t0=$(date +%s.%N)
seq 1 40 | xargs -P 20 -I{} sh -c 'curl -s -o /dev/null -w "status=%{http_code}\n" "$U" -H "Authorization: Bearer $RT"' > "$TMP/burst_tls"
t1=$(date +%s.%N)
echo "context: 40 polls via Caddy TLS took $(python -c "print(round($t1-$t0,1))") s on this host: $(sort "$TMP/burst_tls" | uniq -c | tr '\n' ' ')"
sleep 3 # isolation: let the rider's offer_poll bucket refill after the context phase (burst 10 at 5/s)
echo "burst from a container on the internal backend network straight to api:8080 (as batch 9 poll_burst.sh), 60 polls, 30 parallel:"
MSYS_NO_PATHCONV=1 docker run --rm --network "$NET" -e RT="$TA" -e U="http://api:8080/api/riders/$RA/offers" curlimages/curl:8.11.1 sh -c 't0=$(date +%s); seq 1 60 | xargs -P 30 -I{} sh -c '"'"'curl -s -o /dev/null -D - -w "status=%{http_code}\n" "$U" -H "Authorization: Bearer $RT" | grep -Ei "^(retry-after|status=)" | tr -d "\r" | paste -sd" " -'"'"'; echo "elapsed_s=$(( $(date +%s) - t0 ))"' > "$TMP/burst"
grep elapsed "$TMP/burst"; grep -v elapsed "$TMP/burst" | sed 's/retry-after: [0-9]*/retry-after: N/I' | sort | uniq -c
N429=$(grep -c 'status=429' "$TMP/burst"); N200=$(grep -c 'status=200' "$TMP/burst")
check "some polls limited (429)" "True" "$([ "$N429" -gt 0 ] && echo True || echo False)"
check "within-burst polls allowed (>=10 x 200)" "True" "$([ "$N200" -ge 10 ] && echo True || echo False)"
check "every 429 carries Retry-After" "True" "$([ "$(grep 'status=429' "$TMP/burst" | grep -ci 'retry-after')" = "$N429" ] && echo True || echo False)"
MSYS_NO_PATHCONV=1 docker run --rm --network "$NET" -e RT="$TA" -e U="http://api:8080/api/riders/$RA/offers" curlimages/curl:8.11.1 sh -c 'for i in $(seq 1 40); do curl -s "$U" -H "Authorization: Bearer $RT" > /tmp/o & done; wait; for i in $(seq 1 20); do b=$(curl -s "$U" -H "Authorization: Bearer $RT"); case "$b" in *RATE_LIMITED*) echo "$b"; break;; esac; done' > "$TMP/out"
check "429 envelope code" "RATE_LIMITED" "$(js 'd["error"]["code"]' 2>/dev/null)"
sleep 3
check "after the window refills, a poll is allowed" 200 "$(req GET "/api/riders/$RA/offers" "$TA" "")"
check "the evaluator hook is not limited by a rider's burst (separate category)" 201 "$(req POST /api/eval/actors "" "$(body "{\"riders\":1,\"restaurants\":1,\"customers\":1,\"near\":{\"lat\":13.02,\"lng\":77.56},\"rider_capacity\":1}" h2.json)")"

echo "== demo payment route (DEMO_PAYMENTS=true): server-authoritative amount, fixed event id"
check "order created" 201 "$(req POST /api/orders "$TC" "$(body "{\"restaurant_id\":\"$REST\",\"total\":150.00}" o.json)" -H "Idempotency-Key: r1-demo-$(date +%s%N)")"
OID=$(js 'd["id"]')
check "no token -> 401" 401 "$(req POST "/api/demo/orders/$OID/pay" "" "")"
check "foreign customer -> 404" 404 "$(req POST "/api/demo/orders/$OID/pay" "$TC2" "")"
check "restaurant (wrong role) -> 403" 403 "$(req POST "/api/demo/orders/$OID/pay" "$TR" "")"
check "pay with a client body {amount:1} -> 200 (body ignored)" 200 "$(req POST "/api/demo/orders/$OID/pay" "$TC" "$(body '{"amount":1}' amt.json)")"
echo "$(js 'd.get("duplicate")')" > "$TMP/c1"
check "first pay applied (not duplicate)" "False" "$(cat "$TMP/c1")"
req GET "/api/orders/$OID" "$TC" "" >/dev/null
check "order payment_status PAID, lifecycle still PLACED" "PAID PLACED" "$(js 'd.get("payment_status"), d["status"]' | tr -d "(),'")"
check "raw wire total is exactly 150.00 (no float rounding)" "1" "$(grep -o '"total":"\{0,1\}150\.00"\{0,1\}' "$TMP/out" | wc -l | tr -d ' ')"
check "DB: one receipt at the server total (amount 1 never used)" "1|150.00" "$(docker exec -i "$PGC" psql -U tomato -d tomato -At -c "SELECT count(*)||'|'||max(amount) FROM payment_receipts WHERE order_id='$OID'")"
check "repeat pay -> 200 duplicate, no effect" "200 True" "$(c=$(req POST "/api/demo/orders/$OID/pay" "$TC" ""); echo "$c $(js 'd.get("duplicate")')")"
echo "# bonus live done: passed=$pass failed=$fail"
echo "ORDER_ID=$OID"
rm -rf "$TMP"; [ $fail = 0 ]
