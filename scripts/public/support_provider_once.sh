#!/usr/bin/env bash
# FINAL-09 optional live-provider check for a DEMO host with SUPPORT_PROVIDER
# configured (GroqCloud). Asks ONE synthetic question about ONE synthetic
# order, so at most two provider requests (the two-stage protocol, D49).
# Run it only after the owner has authorized live provider use on that host.
# Never prints tokens, secrets or the provider key (the key is not needed here).
#
#   WEBHOOK_SECRET=... bash scripts/public/support_provider_once.sh https://<demo-host>
#
# Pass: mode is "provider" with grounded tool calls, OR mode is
# "deterministic_fallback" with a labelled fallback_reason (provider unreachable
# or refused). Both are recorded; only "provider" demonstrates the live path.
set -euo pipefail
B=$1; : "${WEBHOOK_SECRET:?set WEBHOOK_SECRET}"
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
PY=python3; command -v python3 >/dev/null 2>&1 && python3 -c 'import sys' 2>/dev/null || PY=python
j() { "$PY" -c "import json,sys; d=json.load(open(sys.argv[1])); print($1)" "$2"; }
code=$(curl -s -o "$TMP/a" -w '%{http_code}' -X POST "$B/api/eval/actors" -H 'Content-Type: application/json' \
  --data-binary '{"riders":1,"restaurants":1,"customers":1,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}')
[ "$code" = 201 ] || { echo "FAIL actor hook -> $code"; exit 1; }
C=$(j 'd["customers"][0]["token"]' "$TMP/a"); R=$(j 'd["restaurants"][0]["id"]' "$TMP/a")
printf '{"restaurant_id":"%s","total":499.00,"dropoff":{"lat":12.9761,"lng":77.6012},"items":[{"name":"Synthetic test meal","quantity":1,"price":449.00}]}' "$R" > "$TMP/o.json"
code=$(curl -s -o "$TMP/o" -w '%{http_code}' -X POST "$B/api/orders" -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $C" -H "Idempotency-Key: final09-$(date +%s)" --data-binary "@$TMP/o.json")
[ "$code" = 201 ] || { echo "FAIL create synthetic order -> $code"; exit 1; }
O=$(j 'd["id"]' "$TMP/o")
printf '{"order_id":"%s","question":"Where is my order?"}' "$O" > "$TMP/q.json"
code=$(curl -s -o "$TMP/s" -w '%{http_code}' -X POST "$B/api/support/ask" -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $C" --data-binary "@$TMP/q.json")
echo "support/ask -> $code"
[ "$code" = 200 ] || { echo "FAIL support/ask"; exit 1; }
mode=$(j 'd.get("mode")' "$TMP/s")
echo "mode=$mode provider=$(j 'd.get("provider")' "$TMP/s") model=$(j 'd.get("model")' "$TMP/s") tool_calls=$(j 'len(d.get("tool_calls") or [])' "$TMP/s") evidence=$(j 'len(d.get("evidence") or [])' "$TMP/s")"
case "$mode" in
  provider) [ "$(j 'len(d.get("tool_calls") or [])>0' "$TMP/s")" = True ] && echo "PASS live provider answer, grounded in tool calls" || { echo "FAIL provider answer without tool calls"; exit 1; } ;;
  deterministic_fallback) echo "PASS (fallback) fallback_reason=$(j 'd.get("fallback_reason")' "$TMP/s"): the live path was NOT demonstrated" ;;
  *) echo "FAIL unexpected mode $mode (is SUPPORT_PROVIDER set on this host?)"; exit 1 ;;
esac
