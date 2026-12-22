#!/usr/bin/env bash
# Local smoke for the P0 batch-1 surface. Usage: scripts/smoke_local.sh [base_url]
# Requires curl and python3 (for JSON shape checks). Never prints tokens.
# Runs every check and exits non-zero if any status was unexpected.
set -euo pipefail
B="${1:-http://127.0.0.1:8080}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
PY=""
for cand in python3 python; do
  if command -v "$cand" >/dev/null 2>&1 && "$cand" -c 'import sys' >/dev/null 2>&1; then PY="$cand"; break; fi
done
[ -n "$PY" ] || { echo "python3 is required"; exit 2; }
fail=0
check() { # name expected actual
  if [ "$2" = "$3" ]; then echo "PASS $1 -> $3"; else echo "FAIL $1 -> got $3, want $2"; fail=1; fi
}
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }

echo "# smoke base=$B at $(date -u +%FT%TZ)"
check "GET /health/live" 200 "$(code "$B/health/live")"
check "GET /health/ready" 200 "$(code "$B/health/ready")"
check "GET /docs" 200 "$(code "$B/docs")"
check "GET /openapi.json" 200 "$(code "$B/openapi.json")"
check "GET unknown path (envelope)" 404 "$(code "$B/definitely/not/here")"

c=$(curl -s -o "$TMP/actors.json" -w '%{http_code}' -X POST "$B/api/eval/actors" -H 'Content-Type: application/json' \
  -d '{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}')
check "POST /api/eval/actors 100/10/200 (no auth header)" 201 "$c"
"$PY" - "$TMP" <<'EOF'
import json, sys
d = json.load(open(sys.argv[1] + "/actors.json"))
assert sorted(d) == ["customers", "restaurants", "riders"], sorted(d)
assert [len(d[k]) for k in ("riders", "restaurants", "customers")] == [100, 10, 200]
assert all(sorted(r) == ["capacity", "id", "token"] and r["capacity"] == 2 for r in d["riders"])
assert all(sorted(x) == ["id", "token"] for k in ("restaurants", "customers") for x in d[k])
print("PASS actor hook exact shape: riders[id,token,capacity] restaurants/customers[id,token], counts 100/10/200")
r = d["riders"]
with open(sys.argv[1] + "/ids", "w", newline="\n") as f:
    f.write("\n".join([r[0]["id"], r[0]["token"], r[1]["id"], d["customers"][0]["token"], d["restaurants"][0]["token"]]))
EOF
mapfile -t X < <(tr -d '\r' < "$TMP/ids")
RA=${X[0]}; TA=${X[1]}; RB=${X[2]}; TC=${X[3]}; TR=${X[4]}
check "rider A own offers (auth+ownership ok, not implemented)" 501 "$(code -H "Authorization: Bearer $TA" "$B/api/riders/$RA/offers")"
check "rider A -> rider B offers" 403 "$(code -H "Authorization: Bearer $TA" "$B/api/riders/$RB/offers")"
check "customer POST /api/orders (not implemented)" 501 "$(code -X POST -H "Authorization: Bearer $TC" "$B/api/orders" -d '{}')"
check "restaurant POST /api/orders" 403 "$(code -X POST -H "Authorization: Bearer $TR" "$B/api/orders" -d '{}')"
check "no token POST /api/orders" 401 "$(code -X POST "$B/api/orders" -d '{}')"
check "forged token" 401 "$(code -H "Authorization: Bearer ${TA%?}x" "$B/api/riders/$RA/offers")"
check "webhook (not implemented)" 501 "$(code -X POST "$B/api/payments/webhook" -d '{}')"
env=$(curl -s -X POST "$B/api/orders" -d '{}')
echo "$env" | "$PY" -c 'import json,sys; e=json.load(sys.stdin)["error"]; assert sorted(e)==["code","details","message","request_id"]; print("PASS error envelope keys", sorted(e))'
exit $fail
