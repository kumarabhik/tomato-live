#!/bin/sh
# Sends N authenticated offer polls, P at a time, and prints one line per
# request: "retry-after: <s> status=<code>". The rider token comes from the
# environment (RIDER_TOKEN) and is never printed. Run by smoke_flags_on.sh
# inside a container on the isolated project's network.
# usage: poll_burst.sh <url> [n=60] [p=20]
url="$1"; n="${2:-60}"; p="${3:-20}"
seq 1 "$n" | xargs -P "$p" -I{} sh -c '
  curl -s -o /dev/null -D - -w "status=%{http_code}\n" "$0" -H "Authorization: Bearer $RIDER_TOKEN" \
    | grep -Ei "^(retry-after|status=)" | tr -d "\r" | paste -sd" " -
' "$url"
