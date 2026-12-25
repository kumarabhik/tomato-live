#!/usr/bin/env bash
# Run both SQL invariant checkers (psql inside the PostgreSQL container) and
# the independent Go checker cmd/invariantcheck (read-only) against one DB.
# Never prints the password.
# usage: PGPASSWORD=... inv.sh <postgres-container> <docker-network> <db-host> <db-name>
set -u
C=$1; NET=$2; HOST=$3; DB=$4; REPO=$(cd "$(dirname "$0")/../../../.." && pwd -W 2>/dev/null || pwd)
bad=0
for f in tests/sql/p0_invariants.sql tests/sql/p1_invariants.sql; do
  echo "## $f (db=$DB)"
  out=$(docker exec -i "$C" psql -U tomato -d "$DB" -At -v ON_ERROR_STOP=1 < "$REPO/$f" 2>&1); rc=$?
  echo "$out"; echo "psql exit=$rc"
  [ $rc -ne 0 ] && bad=1
  # Count only violation rows: stop at the "population (context, not violations)" section.
  n=$(echo "$out" | awk -F'|' 'tolower($0) ~ /^== .*population/ {stop=1} !stop && NF>=2 && $NF ~ /^[0-9]+$/ && $NF != 0' | wc -l); echo "nonzero violation rows (above the population section): $n"; [ "$n" -ne 0 ] && bad=1
done
echo "## cmd/invariantcheck (golang:1.26.3-bookworm on network $NET, host $HOST, db $DB, password redacted)"
MSYS_NO_PATHCONV=1 docker run --rm --network "$NET" -v "$REPO":/src:ro -w /src -v tomato-gomod:/go/pkg/mod \
  -e GOFLAGS=-buildvcs=false -e DATABASE_URL="postgres://tomato:${PGPASSWORD}@${HOST}:5432/${DB}?sslmode=disable" \
  golang:1.26.3-bookworm go run ./cmd/invariantcheck 2>&1; rc=$?
echo "invariantcheck exit=$rc"; [ $rc -ne 0 ] && bad=1
echo "# inv overall: $([ $bad -eq 0 ] && echo PASS || echo FAIL)"
[ $bad -eq 0 ]
