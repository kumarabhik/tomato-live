//go:build integration

package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/infrastructure/postgres"
	"tomatolive/internal/testutil"
)

func mustAdmin(t *testing.T) string {
	t.Helper()
	u := os.Getenv("TEST_DATABASE_URL")
	if u == "" {
		t.Fatal("TEST_DATABASE_URL is required")
	}
	return u
}

type fixture struct {
	pool                 *pgxpool.Pool
	customer, restaurant uuid.UUID
	rider                uuid.UUID
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// wantState asserts err carries SQLSTATE code (23505 unique, 23503 FK, 23514 check).
func wantState(t *testing.T, err error, code, what string) {
	t.Helper()
	if got := postgres.SQLState(err); got != code {
		t.Fatalf("%s: want SQLSTATE %s, got %q (%v)", what, code, got, err)
	}
}

func newFixture(t *testing.T) *fixture {
	pool, _ := testutil.FreshDB(t)
	f := &fixture{pool: pool, customer: uuid.New(), restaurant: uuid.New(), rider: uuid.New()}
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO actors(id, role) VALUES ($1,'customer'),($2,'restaurant'),($3,'rider')`, []any{f.customer, f.restaurant, f.rider}},
			{`INSERT INTO customers(actor_id) VALUES ($1)`, []any{f.customer}},
			{`INSERT INTO restaurants(actor_id, name, pickup_lat, pickup_lng) VALUES ($1,'R',12.9716,77.5946)`, []any{f.restaurant}},
			{`INSERT INTO riders(actor_id, capacity) VALUES ($1, 2)`, []any{f.rider}},
			{`INSERT INTO rider_slots(rider_id, slot_no) VALUES ($1,1),($1,2)`, []any{f.rider}},
		} {
			if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return f
}

func (f *fixture) order(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	exec(t, f.pool, `INSERT INTO orders(id, customer_id, restaurant_id, total, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng,
		dropoff_source, prep_estimate_seconds, promised_at, event_seq)
		VALUES ($1,$2,$3,499.00,12.9716,77.5946,12.9761,77.6012,'request',900, now() + interval '30 minutes', 1)`, id, f.customer, f.restaurant)
	exec(t, f.pool, `INSERT INTO order_events(order_id, event_seq, public_version, type) VALUES ($1,1,1,'order_created')`, id)
	return id
}

const hash64 = "0000000000000000000000000000000000000000000000000000000000000000"

func TestIdempotencyKeyUniqueAndDeferredFK(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o := f.order(t)
	exec(t, f.pool, `INSERT INTO order_idempotency(customer_id, idem_key, payload_hash, order_id, response_status, response_body)
		VALUES ($1,'k1',$2,$3,201,'{}')`, f.customer, hash64, o)
	_, err := f.pool.Exec(ctx, `INSERT INTO order_idempotency(customer_id, idem_key, payload_hash, order_id, response_status, response_body)
		VALUES ($1,'k1',$2,$3,201,'{}')`, f.customer, hash64, f.order(t))
	wantState(t, err, "23505", "duplicate (customer,key)")

	// Key reserved before its order inside one transaction commits fine...
	err = pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO order_idempotency(customer_id, idem_key, payload_hash, order_id, response_status, response_body)
			VALUES ($1,'k2',$2,$3,201,'{}')`, f.customer, hash64, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO orders(id, customer_id, restaurant_id, total, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng,
			dropoff_source, prep_estimate_seconds, promised_at) VALUES ($1,$2,$3,1,0,0,0,0,'request',900,now())`, id, f.customer, f.restaurant)
		return err
	})
	if err != nil {
		t.Fatalf("deferred FK path: %v", err)
	}
	// ...but a key whose order never appears fails at commit.
	err = pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO order_idempotency(customer_id, idem_key, payload_hash, order_id, response_status, response_body)
			VALUES ($1,'k3',$2,$3,201,'{}')`, f.customer, hash64, uuid.New())
		return err
	})
	wantState(t, err, "23503", "orphan idempotency row at commit")
	if testutil.Count(t, f.pool, `SELECT count(*) FROM order_idempotency WHERE customer_id=$1`, f.customer) != 2 {
		t.Fatal("expected exactly the two committed keys")
	}
}

func TestOrderEventSeqAndPublicVersion(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o := f.order(t)
	// Audit-only events share NULL public_version freely (D06 three-offer case).
	exec(t, f.pool, `INSERT INTO order_events(order_id, event_seq, public_version, type) VALUES ($1,2,NULL,'offer_created'),($1,3,NULL,'offer_expired'),($1,4,NULL,'offer_created')`, o)
	exec(t, f.pool, `INSERT INTO order_events(order_id, event_seq, public_version, type) VALUES ($1,5,2,'assignment_confirmed')`, o)
	_, err := f.pool.Exec(ctx, `INSERT INTO order_events(order_id, event_seq, public_version, type) VALUES ($1,6,2,'dup_public')`, o)
	wantState(t, err, "23505", "duplicate public_version")
	_, err = f.pool.Exec(ctx, `INSERT INTO order_events(order_id, event_seq, type) VALUES ($1,5,'dup_seq')`, o)
	wantState(t, err, "23505", "duplicate event_seq")
	// Outbox rows must reference a real timeline event.
	_, err = f.pool.Exec(ctx, `INSERT INTO outbox_events(event_id, aggregate_type, aggregate_id, order_id, event_seq, type) VALUES ($1,'order',$2,$2,99,'x')`, uuid.New(), o)
	wantState(t, err, "23503", "outbox without timeline event")
	exec(t, f.pool, `INSERT INTO outbox_events(event_id, aggregate_type, aggregate_id, order_id, event_seq, public_version, type) VALUES ($1,'order',$2,$2,5,2,'assignment_confirmed')`, uuid.New(), o)
}

func TestPaymentLedgerConstraints(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o, other := f.order(t), f.order(t)
	addEvent := func(id string, order uuid.UUID, outcome string) {
		exec(t, f.pool, `INSERT INTO payment_events(provider_event_id, order_id, event_type, amount, payload_hash, outcome)
			VALUES ($1,$2,'payment.succeeded',499.00,$3,$4)`, id, order, hash64, outcome)
	}
	addEvent("evt_1", o, "APPLIED")
	addEvent("evt_2", o, "EXTRA_PAYMENT")
	addEvent("evt_3", o, "EXTRA_PAYMENT")
	_, err := f.pool.Exec(ctx, `INSERT INTO payment_events(provider_event_id, order_id, event_type, amount, payload_hash, outcome)
		VALUES ('evt_1',$1,'payment.succeeded',499.00,$2,'APPLIED')`, o, hash64)
	wantState(t, err, "23505", "processed event id reused")

	r1, r2, r3 := uuid.New(), uuid.New(), uuid.New()
	exec(t, f.pool, `INSERT INTO payment_receipts(id, provider_event_id, order_id, amount, applied_to_order) VALUES ($1,'evt_1',$2,499.00,true)`, r1, o)
	_, err = f.pool.Exec(ctx, `INSERT INTO payment_receipts(id, provider_event_id, order_id, amount, applied_to_order) VALUES ($1,'evt_2',$2,499.00,true)`, r2, o)
	wantState(t, err, "23505", "second applied receipt (uq_applied_receipt)")
	exec(t, f.pool, `INSERT INTO payment_receipts(id, provider_event_id, order_id, amount, applied_to_order) VALUES ($1,'evt_2',$2,499.00,false)`, r2, o)
	_, err = f.pool.Exec(ctx, `INSERT INTO payment_receipts(id, provider_event_id, order_id, amount, applied_to_order) VALUES ($1,'evt_2',$2,499.00,false)`, uuid.New(), o)
	wantState(t, err, "23505", "two receipts for one event")
	_, err = f.pool.Exec(ctx, `INSERT INTO payment_receipts(id, provider_event_id, order_id, amount, applied_to_order) VALUES ($1,'evt_3',$2,499.00,false)`, r3, other)
	wantState(t, err, "23503", "receipt for a different order than its event")

	exec(t, f.pool, `INSERT INTO refunds(id, receipt_id, amount, idempotency_key, reason) VALUES ($1,$2,499.00,$3,'EXTRA_PAYMENT')`, uuid.New(), r2, "refund:"+r2.String())
	_, err = f.pool.Exec(ctx, `INSERT INTO refunds(id, receipt_id, amount, idempotency_key, reason) VALUES ($1,$2,499.00,'refund:other','EXTRA_PAYMENT')`, uuid.New(), r2)
	wantState(t, err, "23505", "second refund for a receipt")
	_, err = f.pool.Exec(ctx, `INSERT INTO refunds(id, receipt_id, amount, idempotency_key, reason) VALUES ($1,$2,100.00,'refund:r1','ORDER_CANCELLED')`, uuid.New(), r1)
	wantState(t, err, "23503", "refund amount differs from receipt")
	_, err = f.pool.Exec(ctx, `INSERT INTO refunds(id, receipt_id, amount, idempotency_key, reason, state) VALUES ($1,$2,499.00,'refund:r1','ORDER_CANCELLED','COMPLETED')`, uuid.New(), r1)
	wantState(t, err, "23514", "COMPLETED refund without completed_at")

	// Rejections are audit-only: the same event id may be rejected repeatedly
	// and still be processed later (I18).
	for i := 0; i < 2; i++ {
		exec(t, f.pool, `INSERT INTO payment_rejections(id, request_id, provider_event_id, order_id, reason) VALUES ($1,$2,'evt_9',$3,'AMOUNT_MISMATCH')`, uuid.New(), uuid.New(), o)
	}
	addEvent("evt_9", other, "APPLIED")
	if testutil.Count(t, f.pool, `SELECT count(*) FROM payment_receipts WHERE order_id=$1 AND applied_to_order`, o) != 1 {
		t.Fatal("exactly one applied receipt expected")
	}
}

func TestOrderStateChecks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o := f.order(t)
	_, err := f.pool.Exec(ctx, `UPDATE orders SET status='ACCEPTED', accepted_at=now(), prep_due_at=now() WHERE id=$1`, o)
	wantState(t, err, "23514", "ACCEPTED without payment (paid gate)")
	_, err = f.pool.Exec(ctx, `UPDATE orders SET payment_status='PAID' WHERE id=$1`, o)
	wantState(t, err, "23514", "PAID without paid_at")
	exec(t, f.pool, `UPDATE orders SET payment_status='PAID', paid_at=now() WHERE id=$1`, o)
	_, err = f.pool.Exec(ctx, `UPDATE orders SET status='ACCEPTED' WHERE id=$1`, o)
	wantState(t, err, "23514", "ACCEPTED without accepted_at/prep_due_at")
	exec(t, f.pool, `UPDATE orders SET status='ACCEPTED', accepted_at=now(), prep_due_at=now() WHERE id=$1`, o)
	_, err = f.pool.Exec(ctx, `UPDATE orders SET payment_status='REFUNDED' WHERE id=$1`, o)
	wantState(t, err, "23514", "refund state on non-cancelled order")
	_, err = f.pool.Exec(ctx, `UPDATE orders SET status='CANCELLED', cancelled_at=now(), picked_up_at=now() WHERE id=$1`, o)
	wantState(t, err, "23514", "cancel after pickup")
	_, err = f.pool.Exec(ctx, `UPDATE orders SET status='DELIVERED' WHERE id=$1`, o)
	wantState(t, err, "23514", "DELIVERED without timestamps")
	_, err = f.pool.Exec(ctx, `UPDATE orders SET status='ASSIGNED' WHERE id=$1`, o)
	wantState(t, err, "23514", "non-public status")
	_, err = f.pool.Exec(ctx, `UPDATE orders SET total=0 WHERE id=$1`, o)
	wantState(t, err, "23514", "zero total")
	_, err = f.pool.Exec(ctx, `UPDATE orders SET dropoff_lat=86 WHERE id=$1`, o)
	wantState(t, err, "23514", "latitude outside GEO range")
	_, err = f.pool.Exec(ctx, `INSERT INTO orders(id, customer_id, restaurant_id, total, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng,
		dropoff_source, prep_estimate_seconds, promised_at) VALUES ($1,$2,$2,1,0,0,0,0,'request',900,now())`, uuid.New(), f.rider)
	wantState(t, err, "23503", "order customer/restaurant must reference role rows")
	// Cancellation of a paid order with refund pending is a legal state.
	exec(t, f.pool, `UPDATE orders SET status='CANCELLED', cancelled_at=now(), payment_status='REFUND_PENDING' WHERE id=$1`, o)
}

func TestIdentityConstraints(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	newRider := func(capacity int, slots ...int) error {
		id := uuid.New()
		return pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO actors(id, role) VALUES ($1,'rider')`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO riders(actor_id, capacity) VALUES ($1,$2)`, id, capacity); err != nil {
				return err
			}
			for _, s := range slots {
				if _, err := tx.Exec(ctx, `INSERT INTO rider_slots(rider_id, slot_no) VALUES ($1,$2)`, id, s); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := newRider(2, 1, 2); err != nil {
		t.Fatalf("valid rider: %v", err)
	}
	wantState(t, newRider(2, 1), "23514", "fewer slots than capacity")
	wantState(t, newRider(2, 1, 3), "23514", "slot numbers not 1..capacity")
	wantState(t, newRider(1, 1, 2), "23514", "more slots than capacity")
	wantState(t, newRider(0), "23514", "zero capacity")

	_, err := f.pool.Exec(ctx, `UPDATE riders SET capacity=3 WHERE actor_id=$1`, f.rider)
	wantState(t, err, "23514", "capacity is immutable")
	_, err = f.pool.Exec(ctx, `DELETE FROM rider_slots WHERE rider_id=$1 AND slot_no=2`, f.rider)
	wantState(t, err, "23514", "removing a slot breaks exact capacity")
	_, err = f.pool.Exec(ctx, `INSERT INTO restaurants(actor_id, name, pickup_lat, pickup_lng) VALUES ($1,'x',0,0)`, f.rider)
	wantState(t, err, "23503", "restaurant row for a rider actor")

	cohort := uuid.New()
	exec(t, f.pool, `INSERT INTO eval_cohorts(id, near_lat, near_lng, rider_count, restaurant_count, customer_count) VALUES ($1,0,0,0,0,0)`, cohort)
	_, err = f.pool.Exec(ctx, `INSERT INTO actors(id, role, cohort_id) VALUES ($1,'admin',$2)`, uuid.New(), cohort)
	wantState(t, err, "23514", "admin inside an eval cohort")
	_, err = f.pool.Exec(ctx, `INSERT INTO actors(id, role, username) VALUES ($1,'admin','nohash')`, uuid.New())
	wantState(t, err, "23514", "username without password hash")
	_, err = f.pool.Exec(ctx, `INSERT INTO eval_cohorts(id, near_lat, near_lng, rider_count, restaurant_count, customer_count) VALUES ($1,85.1,0,0,0,0)`, uuid.New())
	wantState(t, err, "23514", "cohort near outside GEO range")
	if c := testutil.Count(t, f.pool, `SELECT count(*) FROM rider_slots WHERE rider_id=$1`, f.rider); c != 2 {
		t.Fatalf("fixture rider slots changed: %d", c)
	}
}
