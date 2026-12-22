#!/usr/bin/env bash
# Local smoke against the compose stack. Reads the webhook secret from
# deploy/.env without printing it, then runs scripts/smoke.sh.
set -euo pipefail
cd "$(dirname "$0")/.."
WEBHOOK_SECRET="$(grep '^PAYMENT_WEBHOOK_SECRET=' deploy/.env | cut -d= -f2- | tr -d '\r')"
export WEBHOOK_SECRET
exec bash scripts/smoke.sh "${1:-http://127.0.0.1:8080}"
