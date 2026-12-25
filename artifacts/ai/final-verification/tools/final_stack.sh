#!/usr/bin/env bash
# Groq final verification (AI-10): disposable synthetic EVAL stack (project
# claude-ai-final, 127.0.0.1:18995/18958), SUPPORT_PROVIDER=groq,
# SUPPORT_MODEL=openai/gpt-oss-120b. "ops-up" adds a one-off NON-eval API
# container (127.0.0.1:18994, FEATURE_OPS_COPILOT=true) over the same
# database, so the operations copilot reads this run's real backend metrics. The key is
# copied inside Python from <key_env> into a scratch ai.env (mode 600), never
# echoed. Scratch state lives in $REL_SCRATCH between steps; "down" removes it.
# usage (worktree root):
#   bash final_stack.sh up      <key_env> <outdir> [model]
#   bash final_stack.sh late    <outdir>      (moves two synthetic promises into the past)
#   bash final_stack.sh ask     <outdir> <order_key> "<question>"
#   bash final_stack.sh label   <outdir>
#   bash final_stack.sh ops-up  <outdir>
#   bash final_stack.sh ops-ask <outdir> "<question>"
#   bash final_stack.sh down    <outdir>
set -u
W=$(pwd); CMD=$1; P=claude-ai-final; B=https://localhost:18958; OPS=http://127.0.0.1:18994
SC=${REL_SCRATCH:?set REL_SCRATCH to a scratch directory outside the repo}
T=$W/artifacts/ai/final-verification/tools
DC() { docker compose -p $P -f deploy/compose.prod.yaml --env-file "$(cygpath -m "$SC/eval.env")" --env-file "$(cygpath -m "$SC/ai.env")" "$@"; }
case "$CMD" in
up)
  KEYENV=$2; OUT=$3; MODEL=${4:-openai/gpt-oss-120b}; SHA=$(git rev-parse --short HEAD)
  mkdir -p "$SC"; chmod 700 "$SC"; umask 077
  cat > "$SC/eval.env" <<EOF
DOMAIN=localhost
TLS_DIRECTIVE=tls internal
HTTP_PORT=127.0.0.1:18995
HTTPS_PORT=127.0.0.1:18958
POSTGRES_PASSWORD=$(openssl rand -hex 24)
JWT_SIGNING_KEY=$(openssl rand -hex 32)
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test
LOG_LEVEL=info
IMAGE_TAG=ai-final
EOF
  python -I - "$KEYENV" "$SC/ai.env" "$MODEL" <<'PY'
import sys, os
k = [l.split("=", 1)[1].strip().strip('"').strip("'") for l in open(sys.argv[1], encoding="utf-8") if l.startswith("GROQ_API_KEY=")][0]
fd = os.open(sys.argv[2], os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
os.write(fd, f"SUPPORT_PROVIDER=groq\nSUPPORT_MODEL={sys.argv[3]}\nGROQ_API_KEY={k}\n".encode()); os.close(fd)
PY
  { echo "# sha=$SHA image tomato:ai-final (git archive | docker build) $(date -Iseconds)"; git archive "$SHA" | docker build -q -t tomato:ai-final - 2>&1; echo "exit=$?"; } > "$OUT/01-image.txt"
  { echo "# $P up: EVAL_MODE=true SUPPORT_PROVIDER=groq SUPPORT_MODEL=$MODEL sha=$SHA $(date -Iseconds)"
    DC up -d --wait 2>&1 | grep -v -i -E 'password|key'; echo "exit=${PIPESTATUS[0]}"
    echo "## which containers receive the key (presence and length only)"
    for s in api worker caddy; do
      printf '%s: ' "$s"; docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$P-$s-1" | python -I -c "
import sys
e=dict(l.rstrip('\n').split('=',1) for l in sys.stdin if '=' in l)
k=e.get('GROQ_API_KEY')
print('SUPPORT_PROVIDER=%s SUPPORT_MODEL=%s GROQ_API_KEY=%s' % (e.get('SUPPORT_PROVIDER','(unset)'), e.get('SUPPORT_MODEL','(unset)'), 'absent' if k is None else ('empty' if k=='' else 'set (%d chars)'%len(k))))"
    done
    docker logs "$P-api-1" 2>&1 | grep '"starting api"' | python -I -c "
import sys,json
for l in sys.stdin:
    d=json.loads(l); print({k:v for k,v in d.items() if k in ('msg','config')})"
  } > "$OUT/02-stack-up.txt"
  docker cp "$P-caddy-1:/data/caddy/pki/authorities/local/root.crt" "$SC/root.crt" >/dev/null
  python -I "$T/final_live.py" setup "$B" "$(cygpath -m "$SC/root.crt")" "$(cygpath -m "$SC/eval.env")" "$(cygpath -m "$SC/session.json")" 2>&1 | tee "$OUT/03-setup.txt"
  tail -6 "$OUT/02-stack-up.txt" ;;
ask)
  OUT=$2
  python -I "$T/final_live.py" ask "$B" "$(cygpath -m "$SC/root.crt")" "$(cygpath -m "$SC/session.json")" "$3" "$4" "$(cygpath -m "$OUT/04-questions.json")" 2>&1 | tee -a "$OUT/04-questions.txt" ;;
late)
  OUT=$2
  python -I - "$SC/session.json" > "$SC/late.sql" <<'PY'
import json, sys
o = json.load(open(sys.argv[1], encoding="utf-8"))["orders"]
# Synthetic rows of this disposable stack only (as the integration tests do).
print(f"UPDATE orders SET created_at = clock_timestamp() - interval '50 minutes', promised_at = clock_timestamp() - interval '6 minutes' WHERE id = '{o['late']}';")
print(f"UPDATE orders SET created_at = clock_timestamp() - interval '50 minutes', promised_at = clock_timestamp() - interval '6 minutes', prep_due_at = clock_timestamp() + interval '20 minutes' WHERE id = '{o['unknown']}';")
PY
  { echo "# $(date -Iseconds) synthetic promise moved 6 min into the past: late (READY) and unknown (ACCEPTED, prep due in 20 min)"; docker exec -i "$P-postgres-1" psql -U tomato -d tomato -v ON_ERROR_STOP=1 < "$SC/late.sql" 2>&1; echo "exit=$?"; } | tee "$OUT/03b-late-setup.txt" ;;
ops-up)
  OUT=$2; AP=$(openssl rand -hex 16)
  { echo "# $(date -Iseconds) one-off NON-eval api over the same database: EVAL_MODE=false FEATURE_OPS_COPILOT=true, port 127.0.0.1:18994"
    DC run -d --name "$P-opsapi" -p 127.0.0.1:18994:8080 -e EVAL_MODE=false -e FEATURE_OPS_COPILOT=true -e PAYMENT_WEBHOOK_SECRET="whsec_$(openssl rand -hex 16)" api 2>&1 | grep -v -i -E 'password|key' | tail -1
    for i in $(seq 1 40); do curl -s -o /dev/null -w '%{http_code}' "$OPS/health/ready" 2>/dev/null | grep -q 200 && break; sleep 1; done
    echo "ready: $(curl -s "$OPS/health/ready")"
    docker logs "$P-opsapi" 2>&1 | grep '"starting api"' | python -I -c "
import sys,json
for l in sys.stdin:
    d=json.loads(l); print({k:v for k,v in d.items() if k in ('msg','config')})"
    DC run --rm -e ADMIN_PASSWORD="$AP" migrate provision-admin --username ops-final 2>&1 | grep -v -i password | sed -E 's/id=[0-9a-f-]+/id=<redacted>/' | tail -1
  } > "$OUT/08-ops-up.txt"
  curl -s -X POST "$OPS/api/auth/login" -H 'content-type: application/json' -d "{\"username\":\"ops-final\",\"password\":\"$AP\"}" | python -I -c 'import sys,json; print(json.load(sys.stdin)["token"])' > "$SC/admin.tok"
  cat "$OUT/08-ops-up.txt" ;;
ops-ask)
  OUT=$2
  python -I - "$OPS" "$SC/admin.tok" "$3" "$OUT/09-ops-questions.json" <<'PY' 2>&1 | tee -a "$OUT/09-ops-questions.txt"
import json, os, sys, time, urllib.request, urllib.error
base, tok, q, out = sys.argv[1], open(sys.argv[2]).read().strip(), sys.argv[3], sys.argv[4]
req = urllib.request.Request(base + "/api/admin/copilot/ask", data=json.dumps({"question": q, "window": "1h"}).encode(), method="POST",
                             headers={"Content-Type": "application/json", "Authorization": "Bearer " + tok})
t0 = time.time()
try:
    with urllib.request.urlopen(req, timeout=30) as r:
        st, raw = r.status, r.read().decode()
except urllib.error.HTTPError as e:
    st, raw = e.code, e.read().decode()
a = json.loads(raw) if st == 200 else {}
rec = {"question": q, "http": st, "client_ms": int((time.time() - t0) * 1000), **{k: a.get(k) for k in ("mode", "provider", "model", "fallback_reason", "intent", "answer", "facts", "unknowns", "recommendations", "unverifiable_claims", "tool_calls")}}
res = json.load(open(out, encoding="utf-8")) if os.path.exists(out) else {"questions": []}
res["questions"].append(rec); json.dump(res, open(out, "w", encoding="utf-8"), indent=1)
print(json.dumps({k: rec[k] for k in ("http", "client_ms", "mode", "model", "fallback_reason", "intent")}))
PY
  ;;
label)
  OUT=$2
  cp "$W/artifacts/copilot/batch-01/ai10-live/tools/label_check.mjs" "$W/frontend/.label_check.mjs"
  (cd "$W/frontend" && node .label_check.mjs "$(cygpath -m "$SC/session.json")" "$B" "$(cygpath -m "$W/$OUT")" "") 2>&1 | tee "$OUT/05-frontend-label.txt"
  rm -f "$W/frontend/.label_check.mjs" ;;
down)
  OUT=$2
  { echo "# sanitized adapter usage lines (one per provider run) from the api logs $(date -Iseconds)"
    echo "## evaluator api (customer support)"
    [ -f "$SC/usage-prefix.jsonl" ] && { echo "### pre-fix api container (saved before the api was recreated at the prompt fix)"; cat "$SC/usage-prefix.jsonl"; echo "### post-fix api container"; }
    docker logs "$P-api-1" 2>&1 | grep '"support provider usage"\|"support provider failed'
    echo "## one-off non-eval api (operations copilot)"
    docker logs "$P-opsapi" 2>&1 | grep '"support provider usage"\|"ops copilot provider failed\|"audit: ops copilot"' | sed -E 's/"actor_id":"[0-9a-f-]+"/"actor_id":"<redacted>"/' ; } > "$OUT/06-usage-log.jsonl"
  docker rm -f "$P-opsapi" >/dev/null 2>&1
  { echo "# teardown $P only $(date -Iseconds)"; DC down -v 2>&1 | tail -2; echo "exit=$?"; } > "$OUT/07-teardown.txt"
  rm -rf "$SC"; cat "$OUT/06-usage-log.jsonl" ;;
esac
