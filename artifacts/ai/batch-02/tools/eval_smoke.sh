#!/usr/bin/env bash
# AI-10 evaluator smoke with the support provider disabled (profile A,
# SUPPORT_PROVIDER=none): build tomato:ai-b2 from a git-archive export of
# HEAD, start compose project claude-ai-b2 on 127.0.0.1:18990/18953 with a
# scratch env (generated DB/JWT secrets, evaluator webhook secret), run
# scripts/smoke.sh, a support question, and the SQL + Go invariant checkers
# (artifacts/release/R2/gate/inv.sh). Tears down only its own project.
# Never prints generated secrets. Usage (worktree root): bash eval_smoke.sh <outdir>
set -u
W=$(pwd); OUT=$1; SHA=$(git rev-parse --short HEAD); P=claude-ai-b2
SC=$(mktemp -d); trap 'rm -rf "$SC"' EXIT
PW=$(openssl rand -hex 24); JK=$(openssl rand -hex 32)
cat > "$SC/eval.env" <<EOF
DOMAIN=localhost
TLS_DIRECTIVE=tls internal
HTTP_PORT=127.0.0.1:18990
HTTPS_PORT=127.0.0.1:18953
POSTGRES_PASSWORD=$PW
JWT_SIGNING_KEY=$JK
EVAL_MODE=true
PAYMENT_WEBHOOK_SECRET=whsec_aiopen_r2_test
CORS_ALLOWED_ORIGINS=
LOG_LEVEL=info
SUPPORT_PROVIDER=none
ANTHROPIC_API_KEY=
GROQ_API_KEY=
SUPPORT_MODEL=
SUPPORT_TIMEOUT_MS=8000
IMAGE_TAG=ai-b2
EOF
DC="docker compose -p $P -f deploy/compose.prod.yaml --env-file $(cygpath -m "$SC/eval.env")"
{ echo "# sha=$SHA: git archive $SHA | docker build -t tomato:ai-b2 -  $(date -Iseconds) (Claude-executed)"
  git archive "$SHA" | docker build -q -t tomato:ai-b2 - 2>&1; echo "exit=$?"; } > "$OUT/10-image.txt"
{ echo "# sha=$SHA: $P up (profile A: EVAL_MODE=true, SUPPORT_PROVIDER=none, every bonus flag off; 127.0.0.1:18990/18953; generated secrets not printed) $(date -Iseconds)"
  $DC up -d --wait 2>&1 | grep -v -i password; echo "exit=${PIPESTATUS[0]}"
  echo "## api/worker support env (names and non-secret values only)"
  for s in api worker; do echo "$s:"; docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$P-$s-1" | grep -E '^(SUPPORT_PROVIDER|SUPPORT_MODEL|GROQ_API_KEY|ANTHROPIC_API_KEY|EVAL_MODE|FEATURE_[A-Z_]+)=' | sed -E 's/(API_KEY=).+/\1<set, not printed>/'; done
} > "$OUT/11-profile-A-up.txt"
B=https://localhost:18953
# Trust this project's Caddy local CA (public root certificate only; no -k).
# Git-for-Windows curl uses Schannel, which cannot check revocation for a
# local CA: a scratch .curlrc adds ssl-no-revoke; the chain is still verified.
docker cp "$P-caddy-1:/data/caddy/pki/authorities/local/root.crt" "$SC/root.crt" >/dev/null 2>&1
printf 'ssl-no-revoke\ncacert = "%s"\n' "$(cygpath -m "$SC/root.crt")" > "$SC/.curlrc"
export CURL_HOME=$(cygpath -m "$SC")
{ echo "# scripts/smoke.sh against $B via Caddy (profile A, provider disabled; this project's local CA trusted, no -k), sha=$SHA $(date -Iseconds). Claude-executed."
  WEBHOOK_SECRET=whsec_aiopen_r2_test bash scripts/smoke.sh "$B" 2>&1; echo "exit=$?"; } > "$OUT/12-smoke-profile-A.txt"
{ echo "# invariants after smoke: artifacts/release/R2/gate/inv.sh (SQL checkers + cmd/invariantcheck), sha=$SHA $(date -Iseconds). Claude-executed."
  PGPASSWORD=$PW bash artifacts/release/R2/gate/inv.sh "$P-postgres-1" "${P}_backend" postgres tomato 2>&1 | sed "s/$PW/<redacted>/g"; echo "exit=${PIPESTATUS[0]}"; } > "$OUT/13-invariants-profile-A.txt"
{ echo "# teardown of $P only (volumes of this project removed) $(date -Iseconds)"; $DC down -v 2>&1; echo "exit=$?"; } > "$OUT/14-teardown.txt"
for f in 10-image 11-profile-A-up 12-smoke-profile-A 13-invariants-profile-A 14-teardown; do printf '%-26s %s\n' "$f" "$(grep -E '^exit=' "$OUT/$f.txt" | tr '\n' ' ')"; done
