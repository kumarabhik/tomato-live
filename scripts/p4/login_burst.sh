#!/bin/sh
# Sends N failed logins, P at a time, to URL and prints one line per request:
# "retry-after: <s> status=<code>" (retry-after only on 429). Run by
# smoke_flags_on.sh inside a container on the isolated project's network.
# usage: login_burst.sh <url> [n=60] [p=20]
url="$1"; n="${2:-60}"; p="${3:-20}"
seq 1 "$n" | xargs -P "$p" -I{} sh -c '
  curl -s -o /dev/null -D - -w "status=%{http_code}\n" -X POST "$0" -H "Content-Type: application/json" \
    -d "{\"username\":\"nobody\",\"password\":\"wrong-password-x\"}" | grep -Ei "^(retry-after|status=)" | tr -d "\r" | paste -sd" " -
' "$url"
