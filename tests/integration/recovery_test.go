//go:build integration

package integration

import (
	"context"
	"testing"
	"time"
)

func (s *stack) reconcile(t testing.TB) (dispatchN, expiryN, expiredN, wakesN, refundsN int) {
	t.Helper()
	rep, err := s.recovery.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	return rep.DispatchJobsRequeued, rep.ExpiryJobsRequeued, rep.OverdueOffersExpired, rep.WakesRestored, rep.RefundJobsRequeued
}

// P1-18 / P1-03: a READY+PAID order whose dispatch job was lost (or went
// DEAD) is detected and re-enqueued for its CURRENT generation; a second pass
// is a no-op; concurrent reconcilers create exactly one job; a poison order
// gets at most MaxDispatchPerGen reconciler jobs.
func TestReconcilerRestoresMissingAndDeadDispatchJobs(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	id := s.readyOrder(t, w)
	if _, err := s.pool.Exec(ctx, `DELETE FROM dispatch_jobs WHERE order_id=$1`, id); err != nil {
		t.Fatal(err) // simulate lost durable work
	}
	rep, err := s.recovery.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Before.ReadyWithoutWork != 1 || rep.DispatchJobsRequeued != 1 || rep.After.ReadyWithoutWork != 0 {
		t.Fatalf("missing job: %+v", rep)
	}
	eq(t, "job is for the current generation", count(t, s, `SELECT count(*) FROM dispatch_jobs j JOIN orders o ON o.id=j.order_id
		WHERE j.order_id=$1 AND j.type='DISPATCH_ORDER' AND j.expected_generation=o.dispatch_generation AND j.state='QUEUED'`, id), 1)
	if d, _, _, _, _ := s.reconcile(t); d != 0 {
		t.Fatalf("second pass must be a no-op, requeued %d", d)
	}
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(250))
	s.drainJobs(t)
	if o := offersOf(t, s, id); len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("restored job must dispatch: %+v", o)
	}

	// DEAD job (e.g. repeated dependency failure) on another order.
	dead := s.readyOrder(t, w)
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET state='DEAD', last_error='injected' WHERE order_id=$1 AND state='QUEUED'`, dead); err != nil {
		t.Fatal(err)
	}
	// Two reconcilers at once (two worker processes): exactly one new job.
	ns := make([]int, 2)
	barrier(2, func(i int) {
		rep, err := s.recovery.RunOnce(ctx)
		if err != nil {
			t.Error(err)
		}
		ns[i] = rep.DispatchJobsRequeued
	})
	eq(t, "concurrent reconcilers enqueue exactly one job", ns[0]+ns[1], 1)
	// Poison: every reconciler job also dies. At most 3 per generation.
	for i := 0; i < 6; i++ {
		if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET state='DEAD', last_error='injected' WHERE order_id=$1 AND state='QUEUED'`, dead); err != nil {
			t.Fatal(err)
		}
		s.reconcile(t)
	}
	eq(t, "reconciler jobs capped per generation", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND dedup_key LIKE 'reconcile:%'`, dead), 3)
	rep, err = s.recovery.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.After.JobsDead < 4 || rep.After.ReadyWithoutWork != 1 {
		t.Fatalf("dead work must stay visible for operators: %+v", rep.After)
	}
	assertP1Invariants(t, s)
}

// P1-18: a PENDING offer whose expiry job was lost gets one back at its
// deadline; an offer whose expiry is overdue (worker lag/crash) is expired by
// the reconciler through the real use case: claim released, wake written,
// generation advanced, next dispatch enqueued.
func TestReconcilerRepairsMissingAndOverdueExpiry(t *testing.T) {
	s := newStack(t, stackOpts{offerTTL: 600 * time.Millisecond})
	w := newWorld(t, s)
	ctx := context.Background()
	s.recovery.OfferGrace = 100 * time.Millisecond
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(250))
	id := s.readyOrder(t, w)
	s.drainJobs(t)
	offs := offersOf(t, s, id)
	if len(offs) != 1 {
		t.Fatalf("offer: %+v", offs)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM dispatch_jobs WHERE offer_id=$1`, offs[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, e, x, _, _ := s.reconcile(t); e != 1 || x != 0 {
		t.Fatalf("missing expiry job: requeued=%d expired=%d", e, x)
	}
	eq(t, "expiry job due at the offer deadline", count(t, s, `SELECT count(*) FROM dispatch_jobs j JOIN offers f ON f.id=j.offer_id
		WHERE j.offer_id=$1 AND j.type='EXPIRE_OFFER' AND j.state='QUEUED' AND j.run_at=f.expires_at`, offs[0].ID), 1)

	// Now the worker "is down": nothing runs the job; the offer goes overdue.
	waitUntilDBPast(t, s, offs[0].ID)
	for i := 0; count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND clock_timestamp() >= expires_at + interval '100 milliseconds'`, offs[0].ID) == 0; i++ {
		if i > 100 {
			t.Fatal("offer never passed deadline + grace on the DB clock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, _, x, _, _ := s.reconcile(t); x != 1 {
		t.Fatalf("overdue offer must be expired by the reconciler, got %d", x)
	}
	eq(t, "offer EXPIRED", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND state='EXPIRED'`, offs[0].ID), 1)
	eq(t, "claim released with its wake", count(t, s, `SELECT count(*) FROM slot_claims c JOIN wake_events w ON w.claim_id=c.id
		WHERE c.offer_id=$1 AND c.release_reason='EXPIRED'`, offs[0].ID), 1)
	eq(t, "generation advanced with a new dispatch job", count(t, s, `SELECT count(*) FROM dispatch_jobs j JOIN orders o ON o.id=j.order_id
		WHERE o.id=$1 AND o.dispatch_generation=2 AND j.expected_generation=2 AND j.type='DISPATCH_ORDER'`, id), 1)
	// The late expiry job is now a harmless no-op.
	s.drainJobs(t)
	eq(t, "still exactly one EXPIRED offer for generation 1", count(t, s, `SELECT count(*) FROM offers WHERE order_id=$1 AND generation=1`, id), 1)
	assertP1Invariants(t, s, "D04") // short test TTL, as in the other expiry tests
}

// P1-18: a released claim without its wake event (I10 broken by a bug or a
// manual edit) gets the wake back with the release's own source key; a
// non-completed refund without any job gets its canonical job back; both are
// idempotent.
func TestReconcilerRestoresMissingWakeAndRefundWork(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(250))
	id := s.readyOrder(t, w)
	s.drainJobs(t)
	expect(t, s.call(t, "POST", "/api/orders/"+id.String()+"/status", w.Customer.Token, map[string]string{"status": "CANCELLED"}), 200, "")
	if _, err := s.pool.Exec(ctx, `DELETE FROM wake_events WHERE claim_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM dispatch_jobs WHERE type='REFUND'`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, wk, rf := s.reconcile(t); wk != 1 || rf != 1 {
		t.Fatalf("restore: wakes=%d refunds=%d", wk, rf)
	}
	eq(t, "wake restored with the release source key", count(t, s, `SELECT count(*) FROM wake_events w JOIN slot_claims c ON c.id=w.claim_id
		WHERE c.order_id=$1 AND w.source_key='release:' || c.id AND w.release_reason='CANCELLED'`, id), 1)
	if _, _, _, wk, rf := s.reconcile(t); wk != 0 || rf != 0 {
		t.Fatalf("second pass must be a no-op: wakes=%d refunds=%d", wk, rf)
	}
	s.drainJobs(t)
	eq(t, "refund completed by the restored job", count(t, s, `SELECT count(*) FROM refunds f JOIN payment_receipts p ON p.id=f.receipt_id
		WHERE p.order_id=$1 AND f.state='COMPLETED'`, id), 1)
	s.drainWakes(t)
	assertP1Invariants(t, s)
}
