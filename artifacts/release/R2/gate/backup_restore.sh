#!/usr/bin/env bash
# R2-05: PostgreSQL backup of a disposable rehearsal stack, restore into a
# SEPARATE new PostgreSQL container/volume/network, row-count comparison,
# invariant checks on the restored copy, and a migrate run against it.
# Never touches the shared development database. Never prints passwords.
# usage: SRC_PGPASSWORD=... backup_restore.sh <src-postgres-container> <backup-dir> <image-tag>
set -u
SRC=$1; BK=$2; TAG=$3; G=$(cd "$(dirname "$0")" && pwd)
PGIMG=postgres:17.2-alpine@sha256:7e5df973a74872482e320dcbdeb055e178d6f42de0558b083892c50cda833c96
R=claude-r2-restore; RNET=claude-r2-restore_net; RVOL=claude-r2-restore_pgdata
RPW=$(python -c "import secrets;print(secrets.token_hex(16))")
mkdir -p "$BK"; DUMP="$BK/tomato-$(date +%Y%m%dT%H%M%S).dump"
counts() { docker exec "$1" psql -U tomato -d tomato -At -c "select string_agg(format('%s=%s', t, n), ' ' order by t) from (select tablename t, (xpath('/row/c/text()', query_to_xml(format('select count(*) c from public.%I', tablename), false, true, '')))[1]::text::bigint n from pg_tables where schemaname='public') s"; }
run() { echo "\$ $*"; "$@"; }

echo "## 1. Source row counts before the backup ($SRC)"
SRC_COUNTS=$(counts "$SRC"); echo "$SRC_COUNTS" | tr ' ' '\n'
echo "## 2. Backup: pg_dump custom format (one consistent snapshot; app keeps running)"
echo "\$ docker exec $SRC pg_dump -U tomato -d tomato -Fc -Z 6 > $(basename "$DUMP")"
docker exec "$SRC" pg_dump -U tomato -d tomato -Fc -Z 6 > "$DUMP"; echo "pg_dump exit=$?"
echo "size_bytes=$(wc -c < "$DUMP") sha256=$(sha256sum "$DUMP" | cut -d' ' -f1)"
echo "toc entries: $(docker exec -i "$SRC" pg_restore -l < "$DUMP" | grep -vc '^;')"
POST_COUNTS=$(counts "$SRC")

echo "## 3. Separate restore target: new network, new volume, new container ($PGIMG)"
run docker network create --internal "$RNET" >/dev/null
run docker volume create "$RVOL" >/dev/null
echo "\$ docker run -d --name $R --network $RNET -v $RVOL:/var/lib/postgresql/data -e POSTGRES_USER=tomato -e POSTGRES_PASSWORD=<generated> -e POSTGRES_DB=tomato $PGIMG"
docker run -d --name "$R" --network "$RNET" -v "$RVOL":/var/lib/postgresql/data -e POSTGRES_USER=tomato -e POSTGRES_PASSWORD="$RPW" -e POSTGRES_DB=tomato "$PGIMG" >/dev/null
for i in $(seq 1 60); do docker exec "$R" pg_isready -U tomato -d tomato >/dev/null 2>&1 && break; sleep 1; done
sleep 2; docker exec "$R" pg_isready -U tomato -d tomato
echo "## 4. Restore"
echo "\$ docker exec -i $R pg_restore -U tomato -d tomato --exit-on-error --no-owner < $(basename "$DUMP")"
docker exec -i "$R" pg_restore -U tomato -d tomato --exit-on-error --no-owner < "$DUMP"; rc=$?; echo "pg_restore exit=$rc"

echo "## 5. Row counts: restored vs source"
RST_COUNTS=$(counts "$R"); echo "$RST_COUNTS" | tr ' ' '\n'
if [ "$RST_COUNTS" = "$SRC_COUNTS" ] || [ "$RST_COUNTS" = "$POST_COUNTS" ]; then echo "PASS every table's row count matches the source"; else echo "DIFF source-before vs restored:"; diff <(echo "$SRC_COUNTS" | tr ' ' '\n') <(echo "$RST_COUNTS" | tr ' ' '\n'); echo "(the app kept running during the dump; a difference must be explained by writes between the count and the snapshot)"; fi
echo "schema_migrations restored: $(docker exec "$R" psql -U tomato -d tomato -At -c "select string_agg(version::text, ',' order by version) from schema_migrations")"
echo "partial unique indexes restored: $(docker exec "$R" psql -U tomato -d tomato -At -c "select string_agg(indexname, ',' order by indexname) from pg_indexes where indexname in ('uq_live_order_claim','uq_live_slot_claim','uq_pending_order_offer','uq_claim_offer','uq_applied_receipt')")"

echo "## 6. Invariants on the restored copy"
PGPASSWORD="$RPW" bash "$G/inv.sh" "$R" "$RNET" "$R" tomato; echo "restored invariants exit=$?"

echo "## 7. Application migrate against the restored copy (expect nothing pending)"
echo "\$ docker run --rm --network $RNET -e DATABASE_URL=postgres://tomato:<generated>@$R:5432/tomato?sslmode=disable tomato:$TAG migrate"
docker run --rm --network "$RNET" -e DATABASE_URL="postgres://tomato:${RPW}@${R}:5432/tomato?sslmode=disable" "tomato:$TAG" migrate 2>&1 | tail -3; echo "migrate exit=${PIPESTATUS[0]}"

echo "## 8. Sample restored business rows"
docker exec "$R" psql -U tomato -d tomato -At -c "select 'orders by status: '||string_agg(format('%s=%s',status,n),' ' order by status) from (select status, count(*) n from orders group by status) s"
docker exec "$R" psql -U tomato -d tomato -At -c "select 'applied receipts='||count(*) filter (where applied_to_order)||' refunds='||(select count(*) from refunds)||' riders='||(select count(*) from riders)||' live claims='||(select count(*) from slot_claims where state in ('RESERVED','ASSIGNED')) from payment_receipts"
echo "# backup/restore done. Restore target left for inspection: container $R, volume $RVOL, network $RNET"
