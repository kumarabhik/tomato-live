//go:build integration

package postgres_test

import (
	"context"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"

	"tomatolive/internal/infrastructure/postgres"
	"tomatolive/internal/testutil"
	"tomatolive/migrations"
)

func TestMigrateFreshIdempotentAndComplete(t *testing.T) {
	pool, _ := testutil.EmptyDB(t, mustAdmin(t))
	ctx := context.Background()
	applied, err := postgres.Migrate(ctx, pool, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	ms, _ := postgres.LoadMigrations(migrations.FS)
	if len(applied) != len(ms) || applied[0] != 1 {
		t.Fatalf("fresh apply: got %v want %d migrations", applied, len(ms))
	}
	again, err := postgres.Migrate(ctx, pool, migrations.FS)
	if err != nil || len(again) != 0 {
		t.Fatalf("second run must be a no-op: %v %v", again, err)
	}
	pending, err := postgres.PendingMigrations(ctx, pool, migrations.FS)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after migrate: %v %v", pending, err)
	}
	for _, table := range []string{"actors", "eval_cohorts", "restaurants", "customers", "riders", "rider_slots",
		"orders", "order_idempotency", "order_events", "outbox_events", "payment_events", "payment_receipts", "refunds", "payment_rejections",
		"dispatch_jobs", "mock_payment_provider_refunds"} {
		if testutil.Count(t, pool, `SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename=$1`, table) != 1 {
			t.Fatalf("table %s missing", table)
		}
	}
	for _, idx := range []string{"uq_applied_receipt", "uq_public_order_event"} {
		var def string
		if err := pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname=$1`, idx).Scan(&def); err != nil {
			t.Fatalf("index %s missing: %v", idx, err)
		}
		if !strings.Contains(def, "UNIQUE") || !strings.Contains(def, "WHERE") {
			t.Fatalf("index %s must be a partial unique index: %s", idx, def)
		}
	}
}

func TestPendingBeforeMigrate(t *testing.T) {
	pool, _ := testutil.EmptyDB(t, mustAdmin(t))
	pending, err := postgres.PendingMigrations(context.Background(), pool, migrations.FS)
	if err != nil || len(pending) == 0 || pending[0] != 1 {
		t.Fatalf("empty db should report all pending: %v %v", pending, err)
	}
}

// Concurrent migrators (e.g. several containers starting) serialise on the
// advisory lock: every version is applied exactly once and nobody errors.
func TestMigrateConcurrentAdvisoryLock(t *testing.T) {
	pool, _ := testutil.EmptyDB(t, mustAdmin(t))
	const n = 6
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([][]int, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = postgres.Migrate(context.Background(), pool, migrations.FS)
		}(i)
	}
	close(start)
	wg.Wait()
	total := 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("migrator %d: %v", i, errs[i])
		}
		total += len(results[i])
	}
	ms, _ := postgres.LoadMigrations(migrations.FS)
	if total != len(ms) {
		t.Fatalf("versions applied across migrators = %d, want %d", total, len(ms))
	}
	if c := testutil.Count(t, pool, `SELECT count(*) FROM schema_migrations`); c != len(ms) {
		t.Fatalf("schema_migrations rows %d", c)
	}
}

func TestMigrateDetectsEditedMigration(t *testing.T) {
	pool, _ := testutil.EmptyDB(t, mustAdmin(t))
	ctx := context.Background()
	v1 := fstest.MapFS{"0001_a.sql": {Data: []byte("CREATE TABLE a(x int);")}}
	if _, err := postgres.Migrate(ctx, pool, v1); err != nil {
		t.Fatal(err)
	}
	edited := fstest.MapFS{"0001_a.sql": {Data: []byte("CREATE TABLE a(x bigint);")}}
	if _, err := postgres.Migrate(ctx, pool, edited); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum error, got %v", err)
	}
	// A failing migration rolls back entirely and is not recorded.
	bad := fstest.MapFS{"0001_a.sql": v1["0001_a.sql"], "0002_b.sql": {Data: []byte("CREATE TABLE b(y int); SELECT 1/0;")}}
	if _, err := postgres.Migrate(ctx, pool, bad); err == nil {
		t.Fatal("expected failure")
	}
	if testutil.Count(t, pool, `SELECT count(*) FROM pg_tables WHERE tablename='b'`) != 0 ||
		testutil.Count(t, pool, `SELECT count(*) FROM schema_migrations WHERE version=2`) != 0 {
		t.Fatal("failed migration must leave no partial state")
	}
	// Older binary against newer schema refuses to run.
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations(version,name,checksum) VALUES (9,'future','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := postgres.Migrate(ctx, pool, v1); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("expected unknown-version error, got %v", err)
	}
}

func TestLoadMigrationsRejectsGaps(t *testing.T) {
	if _, err := postgres.LoadMigrations(fstest.MapFS{"0001_a.sql": {}, "0003_c.sql": {}}); err == nil {
		t.Fatal("gap must be rejected")
	}
	if _, err := postgres.LoadMigrations(fstest.MapFS{"0001_a.sql": {}, "0001_b.sql": {}}); err == nil {
		t.Fatal("duplicate must be rejected")
	}
	if _, err := postgres.LoadMigrations(fstest.MapFS{"x_a.sql": {}}); err == nil {
		t.Fatal("bad name must be rejected")
	}
}

// Later batches add 0003 and 0004 to databases that already hold Batch 1
// data: applying them must be forward-only and leave existing rows untouched.
func TestMigrateUpgradeFromBatch1Schema(t *testing.T) {
	pool, _ := testutil.EmptyDB(t, mustAdmin(t))
	ctx := context.Background()
	old := fstest.MapFS{}
	for _, name := range []string{"0001_identity.sql", "0002_orders_payments.sql"} {
		b, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		old[name] = &fstest.MapFile{Data: b}
	}
	if applied, err := postgres.Migrate(ctx, pool, old); err != nil || len(applied) != 2 {
		t.Fatalf("batch-1 schema: %v %v", applied, err)
	}
	cust, rest, order := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []string{
		`INSERT INTO actors(id, role) VALUES ('` + cust.String() + `','customer'),('` + rest.String() + `','restaurant')`,
		`INSERT INTO customers(actor_id) VALUES ('` + cust.String() + `')`,
		`INSERT INTO restaurants(actor_id, name, pickup_lat, pickup_lng) VALUES ('` + rest.String() + `','R',1,1)`,
		`INSERT INTO orders(id, customer_id, restaurant_id, total, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, dropoff_source, prep_estimate_seconds, promised_at)
		 VALUES ('` + order.String() + `','` + cust.String() + `','` + rest.String() + `',499.00,1,1,1,1,'request',900,now())`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	applied, err := postgres.Migrate(ctx, pool, migrations.FS)
	if err != nil || len(applied) != 2 || applied[0] != 3 || applied[1] != 4 {
		t.Fatalf("upgrade must apply exactly [3 4]: %v %v", applied, err)
	}
	if testutil.Count(t, pool, `SELECT count(*) FROM orders WHERE id=$1 AND total=499.00`, order) != 1 {
		t.Fatal("existing order lost or changed by the upgrade")
	}
	if testutil.Count(t, pool, `SELECT count(*) FROM dispatch_jobs`) != 0 {
		t.Fatal("upgrade must not invent jobs")
	}
}

// Batch 3 adds 0004 (dispatch schema) to a Batch 2 database that already holds
// orders and queued P0 jobs: exactly [4] applies, existing rows and jobs are
// preserved, and the new constraints accept them.
func TestMigrateUpgradeFromBatch2Schema(t *testing.T) {
	pool, _ := testutil.EmptyDB(t, mustAdmin(t))
	ctx := context.Background()
	old := fstest.MapFS{}
	for _, name := range []string{"0001_identity.sql", "0002_orders_payments.sql", "0003_jobs.sql"} {
		b, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		old[name] = &fstest.MapFile{Data: b}
	}
	if applied, err := postgres.Migrate(ctx, pool, old); err != nil || len(applied) != 3 {
		t.Fatalf("batch-2 schema: %v %v", applied, err)
	}
	cust, rest, rider, order := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, q := range []string{
		`INSERT INTO actors(id, role) VALUES ('` + cust.String() + `','customer'),('` + rest.String() + `','restaurant'),('` + rider.String() + `','rider')`,
		`INSERT INTO customers(actor_id) VALUES ('` + cust.String() + `')`,
		`INSERT INTO restaurants(actor_id, name, pickup_lat, pickup_lng) VALUES ('` + rest.String() + `','R',1,1)`,
		`BEGIN; INSERT INTO riders(actor_id, capacity) VALUES ('` + rider.String() + `',2); INSERT INTO rider_slots VALUES ('` + rider.String() + `',1),('` + rider.String() + `',2); COMMIT`,
		`INSERT INTO orders(id, customer_id, restaurant_id, total, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, dropoff_source, prep_estimate_seconds, promised_at)
		 VALUES ('` + order.String() + `','` + cust.String() + `','` + rest.String() + `',499.00,1,1,1,1,'request',900,now())`,
		`INSERT INTO dispatch_jobs(id, dedup_key, type, order_id, run_at) VALUES (gen_random_uuid(),'auto_cancel_unpaid:` + order.String() + `','AUTO_CANCEL_UNPAID','` + order.String() + `', now() + interval '15 minutes')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	applied, err := postgres.Migrate(ctx, pool, migrations.FS)
	if err != nil || len(applied) != 1 || applied[0] != 4 {
		t.Fatalf("upgrade must apply exactly [4]: %v %v", applied, err)
	}
	if testutil.Count(t, pool, `SELECT count(*) FROM orders WHERE id=$1 AND total=499.00 AND dispatch_generation=0`, order) != 1 {
		t.Fatal("existing order lost or changed by the upgrade")
	}
	if testutil.Count(t, pool, `SELECT count(*) FROM dispatch_jobs WHERE state='QUEUED' AND type='AUTO_CANCEL_UNPAID'`) != 1 {
		t.Fatal("queued P0 job lost by the upgrade")
	}
	if testutil.Count(t, pool, `SELECT count(*) FROM rider_slots WHERE rider_id=$1`, rider) != 2 {
		t.Fatal("rider slots changed by the upgrade")
	}
	for _, tbl := range []string{"offers", "slot_claims", "wake_events", "route_stops"} {
		if testutil.Count(t, pool, `SELECT count(*) FROM `+tbl) != 0 {
			t.Fatalf("upgrade must not invent %s", tbl)
		}
	}
	if again, err := postgres.Migrate(ctx, pool, migrations.FS); err != nil || len(again) != 0 {
		t.Fatalf("re-run must be a no-op: %v %v", again, err)
	}
}
