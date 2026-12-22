//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// P0-12: dispatch_jobs constraints, proven with direct conflicting inserts.
func TestDispatchJobConstraints(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	oid := f.order(t)
	ins := func(dedup, typ string, order, receipt any) error {
		_, err := f.pool.Exec(ctx, `INSERT INTO dispatch_jobs (id, dedup_key, type, order_id, receipt_id) VALUES ($1,$2,$3,$4,$5)`,
			uuid.New(), dedup, typ, order, receipt)
		return err
	}
	if err := ins("auto_cancel_unpaid:"+oid.String(), "AUTO_CANCEL_UNPAID", oid, nil); err != nil {
		t.Fatal(err)
	}
	wantState(t, ins("auto_cancel_unpaid:"+oid.String(), "AUTO_CANCEL_UNPAID", oid, nil), "23505", "dedup_key unique")
	wantState(t, ins("x1", "NOT_A_TYPE", oid, nil), "23514", "type check")
	wantState(t, ins("x2", "REFUND", oid, nil), "23514", "refund needs receipt")
	wantState(t, ins("x3", "AUTO_CANCEL_UNPAID", nil, nil), "23514", "non-refund needs order")
	wantState(t, ins("x4", "REFUND", oid, uuid.New()), "23503", "receipt FK")
	wantState(t, ins("x5", "AUTO_CANCEL_UNPAID", uuid.New(), nil), "23503", "order FK")

	_, err := f.pool.Exec(ctx, `UPDATE dispatch_jobs SET state='RUNNING' WHERE dedup_key=$1`, "auto_cancel_unpaid:"+oid.String())
	wantState(t, err, "23514", "RUNNING requires a lease")
	_, err = f.pool.Exec(ctx, `UPDATE dispatch_jobs SET state='DONE' WHERE dedup_key=$1`, "auto_cancel_unpaid:"+oid.String())
	wantState(t, err, "23514", "DONE requires completed_at")
	_, err = f.pool.Exec(ctx, `UPDATE dispatch_jobs SET lease_token=gen_random_uuid(), lease_until=now() WHERE dedup_key=$1`, "auto_cancel_unpaid:"+oid.String())
	wantState(t, err, "23514", "QUEUED must not hold a lease")

	_, err = f.pool.Exec(ctx, `INSERT INTO mock_payment_provider_refunds (idempotency_key, amount) VALUES ('refund:a', 1.00)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.pool.Exec(ctx, `INSERT INTO mock_payment_provider_refunds (idempotency_key, amount) VALUES ('refund:a', 1.00)`)
	wantState(t, err, "23505", "one mock money movement per refund key")
}
