#!/usr/bin/env bash
# AI-10 live steps 4-8 on a disposable synthetic stack (project claude-ai-live,
# 127.0.0.1:18991/18954). The GroqCloud key is copied from <key_env> into a
# scratch ai.env (mode 600) inside Python, never echoed; the scratch dir is
# removed on exit. SUPPORT_PROVIDER=groq, SUPPORT_MODEL=openai/gpt-oss-20b.
# usage (worktree root): bash live_stack.sh <key_env> <outdir>
set -u
W=$(pwd); KEYENV=$1; OUT=$2; MODE=${3:-full}; PFX=""; [ "$MODE" = label-only ] && PFX="${4:-r2}-"; SHA=$(git rev-parse --short HEAD); P=claude-ai-live
SC=$(mktemp -d); trap 'rm -rf "$SC"' EXIT
umask 077
PW=$(openssl rand -hex 24); JK=$(openssl rand -hex 32)
cat > "$SC/eval.env" <<EOF
DOMAIN=localhost
TLS_DIRECTIVE=tls internal
HTTP_PORT=127.0.0.1:18991
HTTPS_PORT=127.0.0.1:18954
POSTGRES_PASSWORD=$PW
JWT_SIGNING_KEY=$JK
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test
LOG_LEVEL=info
IMAGE_TAG=ai-live
EOF
python -I - "$KEYENV" "$SC/ai.env" <<'PY'
import sys, os
k = [l.split("=", 1)[1].strip().strip('"').strip("'") for l in open(sys.argv[1], encoding="utf-8") if l.startswith("GROQ_API_KEY=")][0]
fd = os.open(sys.argv[2], os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
os.write(fd, f"SUPPORT_PROVIDER=groq\nSUPPORT_MODEL=openai/gpt-oss-20b\nGROQ_API_KEY={k}\n".encode()); os.close(fd)
PY
DC="docker compose -p $P -f deploy/compose.prod.yaml --env-file $(cygpath -m "$SC/eval.env") --env-file $(cygpath -m "$SC/ai.env")"
{ echo "# sha=$SHA image tomato:ai-live (git archive | docker build) $(date -Iseconds)"; git archive "$SHA" | docker build -q -t tomato:ai-live - 2>&1; echo "exit=$?"; } > "$OUT/${PFX}02-image.txt"
{ echo "# $P up: EVAL_MODE=true, SUPPORT_PROVIDER=groq, SUPPORT_MODEL=openai/gpt-oss-20b, key from scratch ai.env (mode 600), sha=$SHA $(date -Iseconds)"
  $DC up -d --wait 2>&1 | grep -v -i -E 'password|key'; echo "exit=${PIPESTATUS[0]}"
  echo "## which containers receive the key (presence and length only)"
  for s in api worker caddy; do
    printf '%s: ' "$s"; docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$P-$s-1" | python -I -c "
import sys
e=dict(l.rstrip('\n').split('=',1) for l in sys.stdin if '=' in l)
k=e.get('GROQ_API_KEY')
print('SUPPORT_PROVIDER=%s SUPPORT_MODEL=%s GROQ_API_KEY=%s' % (e.get('SUPPORT_PROVIDER','(unset)'), e.get('SUPPORT_MODEL','(unset)'), 'absent' if k is None else ('empty' if k=='' else 'set (%d chars)'%len(k))))"
  done
  echo "## starting line (support provider; secrets redacted by the app)"
  docker logs "$P-api-1" 2>&1 | grep '"starting api"' | python -I -c "
import sys,json
for l in sys.stdin:
    d=json.loads(l); print({k:v for k,v in d.items() if k in ('msg','support','support_model','eval_mode','secrets')})"
} > "$OUT/${PFX}03-stack-up.txt"
docker cp "$P-caddy-1:/data/caddy/pki/authorities/local/root.crt" "$SC/root.crt" >/dev/null
[ "$MODE" = label-only ] && export LIVE_SETUP_ONLY=1
python -I "$W/artifacts/copilot/batch-01/ai10-live/tools/groq_live.py" endpoint https://localhost:18954 "$(cygpath -m "$SC/root.crt")" "$(cygpath -m "$SC/eval.env")" "$(cygpath -m "$OUT/${PFX}04-endpoint-steps4-6.json")" 2>&1 | tee "$OUT/${PFX}04-endpoint-steps4-6.txt"
EP=$?
if [ -f "$OUT/${PFX}04-endpoint-steps4-6.json.session" ]; then
  mv "$OUT/${PFX}04-endpoint-steps4-6.json.session" "$SC/session.json"
fi
if [ $EP -eq 0 ] && [ -f "$SC/session.json" ]; then
  # ESM resolves packages next to the script: run a temporary copy from frontend/.
  cp "$W/artifacts/copilot/batch-01/ai10-live/tools/label_check.mjs" frontend/.label_check.mjs
  (cd frontend && node .label_check.mjs "$(cygpath -m "$SC/session.json")" https://localhost:18954 "$(cygpath -m "$W/$OUT")" "${PFX}") 2>&1 | tee "$OUT/${PFX}05-frontend-label.txt"
  rm -f frontend/.label_check.mjs
fi
{ echo "# sanitized adapter usage lines (one per provider run) from the api log $(date -Iseconds)"
  docker logs "$P-api-1" 2>&1 | grep '"support provider usage"\|"support provider failed' ; } > "$OUT/${PFX}06-usage-log.jsonl"
{ echo "# teardown $P only $(date -Iseconds)"; $DC down -v 2>&1 | tail -2; echo "exit=$?"; } > "$OUT/${PFX}07-teardown.txt"
cat "$OUT/${PFX}03-stack-up.txt" | tail -6; cat "$OUT/${PFX}06-usage-log.jsonl"
