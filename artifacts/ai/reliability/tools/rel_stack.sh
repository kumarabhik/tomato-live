#!/usr/bin/env bash
# Groq reliability batch: disposable synthetic EVAL stack (project
# claude-ai-rel, 127.0.0.1:18993/18957), SUPPORT_PROVIDER=groq. The key is
# copied inside Python from <key_env> into a scratch ai.env (mode 600), never
# echoed. Scratch state lives in $REL_SCRATCH between steps; "down" removes it.
# usage (worktree root):
#   bash rel_stack.sh up    <key_env> <outdir> [model]
#   bash rel_stack.sh ask   <outdir> <order_key> "<question>"
#   bash rel_stack.sh label <outdir>
#   bash rel_stack.sh down  <outdir>
set -u
W=$(pwd); CMD=$1; P=claude-ai-rel; B=https://localhost:18957
SC=${REL_SCRATCH:?set REL_SCRATCH to a scratch directory outside the repo}
T=$W/artifacts/ai/reliability/tools
DC() { docker compose -p $P -f deploy/compose.prod.yaml --env-file "$(cygpath -m "$SC/eval.env")" --env-file "$(cygpath -m "$SC/ai.env")" "$@"; }
case "$CMD" in
up)
  KEYENV=$2; OUT=$3; MODEL=${4:-openai/gpt-oss-20b}; SHA=$(git rev-parse --short HEAD)
  mkdir -p "$SC"; chmod 700 "$SC"; umask 077
  cat > "$SC/eval.env" <<EOF
DOMAIN=localhost
TLS_DIRECTIVE=tls internal
HTTP_PORT=127.0.0.1:18993
HTTPS_PORT=127.0.0.1:18957
POSTGRES_PASSWORD=$(openssl rand -hex 24)
JWT_SIGNING_KEY=$(openssl rand -hex 32)
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test
LOG_LEVEL=info
IMAGE_TAG=ai-rel
EOF
  python -I - "$KEYENV" "$SC/ai.env" "$MODEL" <<'PY'
import sys, os
k = [l.split("=", 1)[1].strip().strip('"').strip("'") for l in open(sys.argv[1], encoding="utf-8") if l.startswith("GROQ_API_KEY=")][0]
fd = os.open(sys.argv[2], os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
os.write(fd, f"SUPPORT_PROVIDER=groq\nSUPPORT_MODEL={sys.argv[3]}\nGROQ_API_KEY={k}\n".encode()); os.close(fd)
PY
  { echo "# sha=$SHA image tomato:ai-rel (git archive | docker build) $(date -Iseconds)"; git archive "$SHA" | docker build -q -t tomato:ai-rel - 2>&1; echo "exit=$?"; } > "$OUT/01-image.txt"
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
  python -I "$T/rel_live.py" setup "$B" "$(cygpath -m "$SC/root.crt")" "$(cygpath -m "$SC/eval.env")" "$(cygpath -m "$SC/session.json")" 2>&1 | tee "$OUT/03-setup.txt"
  tail -6 "$OUT/02-stack-up.txt" ;;
ask)
  OUT=$2
  python -I "$T/rel_live.py" ask "$B" "$(cygpath -m "$SC/root.crt")" "$(cygpath -m "$SC/session.json")" "$3" "$4" "$(cygpath -m "$OUT/04-questions.json")" 2>&1 | tee -a "$OUT/04-questions.txt" ;;
label)
  OUT=$2
  cp "$W/artifacts/copilot/batch-01/ai10-live/tools/label_check.mjs" "$W/frontend/.label_check.mjs"
  (cd "$W/frontend" && node .label_check.mjs "$(cygpath -m "$SC/session.json")" "$B" "$(cygpath -m "$OUT")" "") 2>&1 | tee "$OUT/05-frontend-label.txt"
  rm -f "$W/frontend/.label_check.mjs" ;;
down)
  OUT=$2
  { echo "# sanitized adapter usage lines (one per provider run) from the api log $(date -Iseconds)"
    docker logs "$P-api-1" 2>&1 | grep '"support provider usage"\|"support provider failed' ; } > "$OUT/06-usage-log.jsonl"
  { echo "# teardown $P only $(date -Iseconds)"; DC down -v 2>&1 | tail -2; echo "exit=$?"; } > "$OUT/07-teardown.txt"
  rm -rf "$SC"; cat "$OUT/06-usage-log.jsonl" ;;
esac
