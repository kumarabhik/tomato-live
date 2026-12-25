#!/usr/bin/env bash
# R2-03: SSE stream ends at token expiry, and the expired token is refused on
# reconnect. Needs a REHEARSAL-ONLY deployment with EVAL_TOKEN_TTL_SECONDS=70
# (the deployed default is 86400). Never prints tokens.
# usage: sse_token_expiry.sh <base>
set -u
B=$1; TMP=$(mktemp -d); PY=python; pass=0; fail=0
check() { if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; pass=$((pass+1)); else echo "FAIL $1 -> got $3, want $2"; fail=$((fail+1)); fi; }
curl -s -o "$TMP/h.json" -X POST "$B/api/eval/actors" -H 'Content-Type: application/json' -d '{"riders":0,"restaurants":1,"customers":1,"near":{"lat":19.0760,"lng":72.8777}}'
T0=$(date +%s)
REST=$("$PY" -c "import json,sys;print(json.load(open(sys.argv[1]))['restaurants'][0]['id'])" "$TMP/h.json")
TC=$("$PY" -c "import json,sys;print(json.load(open(sys.argv[1]))['customers'][0]['token'])" "$TMP/h.json")
EXP=$("$PY" -c "import base64,json,sys;p=sys.argv[1].split('.')[1];p+='='*(-len(p)%4);print(json.loads(base64.urlsafe_b64decode(p))['exp'])" "$TC")
echo "token lifetime from issue: $((EXP - T0)) s (exp claim only; token not printed)"
OID=$(curl -s -X POST "$B/api/orders" -H "Authorization: Bearer $TC" -H 'Content-Type: application/json' -H "Idempotency-Key: r2-ttl-$(date +%s%N)" -d "{\"restaurant_id\":\"$REST\",\"total\":42}" | "$PY" -c "import json,sys;print(json.load(sys.stdin)['id'])")
S0=$(date +%s)
curl -s -N --max-time 150 -H "Authorization: Bearer $TC" "$B/api/orders/$OID/track" > "$TMP/sse.txt"
S1=$(date +%s)
echo "stream open $S0 -> closed $S1 ($((S1 - S0)) s); token exp - stream close = $((EXP - S1)) s"
check "stream opened with the snapshot" order_status "$(grep -m1 '^event:' "$TMP/sse.txt" | sed 's/^event: *//' | tr -d '\r')"
check "server ended the stream (not the 150 s client timeout)" yes "$([ $((S1 - S0)) -lt 140 ] && echo yes || echo no)"
check "last event is stream_end" stream_end "$(grep '^event:' "$TMP/sse.txt" | tail -1 | sed 's/^event: *//' | tr -d '\r')"
check "stream_end reason" LIFETIME_OR_TOKEN_EXPIRY "$(grep -A1 '^event: stream_end' "$TMP/sse.txt" | grep '^data:' | sed 's/^data: *//' | "$PY" -c "import json,sys;print(json.load(sys.stdin)['reason'])")"
# The verifier accepts exp + auth.ClockLeeway (30 s); the stream deliberately
# lives exactly that long so a reconnect after stream_end is refused (DECISIONS).
check "closed at token exp + 30 s leeway (within 3 s)" yes "$([ "$S1" -ge $((EXP + 27)) ] && [ "$S1" -le $((EXP + 33)) ] && echo yes || echo no)"
echo "heartbeats seen: $(grep -c '^:' "$TMP/sse.txt")"
sleep 2
check "reconnect with the expired token refused" 401 "$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 -H "Authorization: Bearer $TC" "$B/api/orders/$OID/track")"
check "expired token refused on REST too" 401 "$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $TC" "$B/api/orders/$OID")"
rm -rf "$TMP"
echo "# sse token expiry: passed=$pass failed=$fail"
[ "$fail" -eq 0 ]
