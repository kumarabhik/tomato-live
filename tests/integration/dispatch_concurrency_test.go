//go:build integration

package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"tomatolive/internal/application/dispatch"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/infrastructure/jobs"
)

// barrier runs fn(i) on n goroutines released together.
func barrier(n int, fn func(i int)) {
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	ready.Add(n)
	done.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer done.Done()
			ready.Done()
			<-start
			fn(i)
		}(i)
	}
	ready.Wait()
	close(start)
	done.Wait()
}

// 50 dispatch executions racing for the same order and generation (duplicate
// deliveries / multiple workers): exactly one offer and one live claim.
func TestConcurrentDispatchJobsSameOrder(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	riders := []actor{s.addRider(t, 2), s.addRider(t, 2), s.addRider(t, 2)}
	for i, r := range riders {
		s.mustPing(t, r, east(float64(200+300*i)))
	}
	id := s.readyOrder(t, w)
	errs := make([]error, 50)
	barrier(50, func(i int) { errs[i] = s.dispatch.Dispatch(context.Background(), id, 1) })
	for i, err := range errs {
		var def *jobs.DeferError
		if err != nil && !errors.As(err, &def) {
			t.Fatalf("dispatch %d: %v", i, err)
		}
	}
	s.drainJobs(t) // the real queued job too
	eq(t, "offers for the order", len(offersOf(t, s, id)), 1)
	eq(t, "live claims for the order", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND state IN ('RESERVED','ASSIGNED')`, id), 1)
	eq(t, "expiry jobs", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='EXPIRE_OFFER'`, id), 1)
	eq(t, "offer_created events", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='offer_created'`, id), 1)
	assertP1Invariants(t, s)
}

// 100 READY orders compete for one capacity-2 rider: exactly 2 reservations,
// the other 98 stay READY with a deferred job for the same generation.
func TestOrdersCompeteForRiderCapacity(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(300))
	ids := s.readyOrders(t, w, 100)
	errs := make([]error, len(ids))
	barrier(len(ids), func(i int) { errs[i] = s.dispatch.Dispatch(context.Background(), ids[i], 1) })
	reserved, deferred := 0, 0
	for _, err := range errs {
		var def *jobs.DeferError
		switch {
		case err == nil:
			reserved++
		case errors.As(err, &def):
			deferred++
		default:
			t.Fatalf("dispatch: %v", err)
		}
	}
	// A nil return also covers "obsolete"; count actual rows.
	eq(t, "live claims on the rider", count(t, s, `SELECT count(*) FROM slot_claims WHERE rider_id=$1 AND state IN ('RESERVED','ASSIGNED')`, r.ID), 2)
	eq(t, "distinct slots used", count(t, s, `SELECT count(DISTINCT slot_no) FROM slot_claims WHERE rider_id=$1 AND state='RESERVED'`, r.ID), 2)
	eq(t, "pending offers", count(t, s, `SELECT count(*) FROM offers WHERE state='PENDING'`), 2)
	if reserved != 2 || deferred != 98 {
		t.Fatalf("reserved=%d deferred=%d", reserved, deferred)
	}
	// Worker path over the same backlog changes nothing (rider full). Every
	// one of the 98 jobs is run by the worker at least once.
	if _, err := s.pool.Exec(context.Background(), `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE state='QUEUED' AND type='DISPATCH_ORDER'`); err != nil {
		t.Fatal(err)
	}
	s.drainDueOnce(t)
	eq(t, "still exactly 2 live claims", count(t, s, `SELECT count(*) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED')`), 2)
	eq(t, "no DEAD dispatch jobs", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE state='DEAD'`), 0)
	eq(t, "98 orders still waiting with a queued job", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE type='DISPATCH_ORDER' AND state='QUEUED'`), 98)
	assertP1Invariants(t, s)
}

// 20 reservation transactions race directly for a rider's last free slot.
func TestConcurrentReservationsLastFreeSlot(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(300))
	first := s.readyOrder(t, w)
	s.drainJobs(t) // takes slot 1
	if o := offersOf(t, s, first); len(o) != 1 || o[0].Slot != 1 {
		t.Fatalf("setup: %+v", o)
	}
	ids := s.readyOrders(t, w, 20)
	res := make([]dispatch.ReserveResult, len(ids))
	errs := make([]error, len(ids))
	barrier(len(ids), func(i int) {
		res[i], errs[i] = s.dstore.Reserve(context.Background(), dispatch.ReserveInput{
			OrderID: ids[i], Generation: 1, RiderID: r.ID, TTL: dispatch.OfferTTL, Evidence: map[string]any{"test": "last-slot"}})
	})
	won := 0
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("reserve %d: %v", i, errs[i])
		}
		switch res[i].Outcome {
		case dispatch.Reserved:
			won++
			if res[i].SlotNo != 2 {
				t.Fatalf("winner took slot %d", res[i].SlotNo)
			}
		case dispatch.Unavailable:
			if res[i].Reason != dom.ReasonFull && res[i].Reason != dom.ReasonContended {
				t.Fatalf("loser reason %s", res[i].Reason)
			}
		default:
			t.Fatalf("unexpected outcome %v", res[i].Outcome)
		}
	}
	eq(t, "exactly one winner for the last slot", won, 1)
	eq(t, "rider live claims", count(t, s, `SELECT count(*) FROM slot_claims WHERE rider_id=$1 AND state='RESERVED'`, r.ID), 2)
	assertP1Invariants(t, s)
}

// A rider row held by another transaction makes the reservation give up
// within its bounded lock wait (CONTENDED) and dispatch moves to the next
// candidate instead of blocking the worker.
func TestReservationLockWaitFallsThroughToNextRider(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	near, far := s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, near, east(150))
	s.mustPing(t, far, east(900))
	id := s.readyOrder(t, w)
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM riders WHERE actor_id=$1 FOR UPDATE`, near.ID); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = s.dispatch.Dispatch(ctx, id, 1)
	elapsed := time.Since(start)
	_ = tx.Rollback(ctx)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	o := offersOf(t, s, id)
	if len(o) != 1 || o[0].RiderID != far.ID {
		t.Fatalf("want fall-through to the next rider: %+v", o)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("lock wait not bounded: %v", elapsed)
	}
	var contended int
	if err := s.pool.QueryRow(ctx, `SELECT (payload->'skipped'->>'CONTENDED')::int FROM order_events WHERE order_id=$1 AND type='offer_created'`, id).Scan(&contended); err != nil {
		t.Fatal(err)
	}
	if contended != 1 {
		t.Fatalf("evidence CONTENDED=%d", contended)
	}
	assertP1Invariants(t, s)
}

// Worker crash BEFORE the reservation commits (a real failure injected inside
// the reservation transaction): nothing persists; the job retries and the
// next run reserves exactly once.
func TestWorkerCrashBeforeReservationCommit(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(300))
	id := s.readyOrder(t, w)
	for _, q := range []string{
		`CREATE FUNCTION fail_expire_job() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		   IF NEW.type = 'EXPIRE_OFFER' THEN RAISE EXCEPTION 'injected crash inside reservation'; END IF; RETURN NEW; END $$`,
		`CREATE TRIGGER trg_fail_expire_job BEFORE INSERT ON dispatch_jobs FOR EACH ROW EXECUTE FUNCTION fail_expire_job()`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.worker.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("worker run: %d %v", n, err)
	}
	eq(t, "no offer persisted", count(t, s, `SELECT count(*) FROM offers WHERE order_id=$1`, id), 0)
	eq(t, "no claim persisted", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1`, id), 0)
	eq(t, "no audit event persisted", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='offer_created'`, id), 0)
	eq(t, "job requeued for retry", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER' AND state='QUEUED' AND attempts=1`, id), 1)
	if _, err := s.pool.Exec(ctx, `DROP TRIGGER trg_fail_expire_job ON dispatch_jobs; DROP FUNCTION fail_expire_job()`); err != nil {
		t.Fatal(err)
	}
	s.drainJobs(t)
	if o := offersOf(t, s, id); len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("after recovery: %+v", o)
	}
	assertP1Invariants(t, s)
}

// Worker crash AFTER the reservation commits but BEFORE the ack: the lease
// expires, another worker re-runs the job, sees the live claim and acks with
// no second offer (I13).
func TestWorkerCrashAfterReservationCommitBeforeAck(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r1, r2 := s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, r1, east(300))
	s.mustPing(t, r2, east(700))
	id := s.readyOrder(t, w)
	leased, err := s.queue.Lease(ctx, []string{jobs.TypeDispatchOrder}, 1, 30*time.Second)
	if err != nil || len(leased) != 1 {
		t.Fatalf("lease: %v %d", err, len(leased))
	}
	if err := s.dispatch.Dispatch(ctx, *leased[0].OrderID, *leased[0].Generation); err != nil {
		t.Fatalf("handler: %v", err)
	}
	// Crash: no ack. The lease runs out.
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET lease_until = clock_timestamp() - interval '1 second' WHERE id=$1`, leased[0].ID); err != nil {
		t.Fatal(err)
	}
	eq(t, "offer committed before the crash", len(offersOf(t, s, id)), 1)
	s.drainJobs(t)
	eq(t, "exactly one offer", len(offersOf(t, s, id)), 1)
	eq(t, "job DONE after re-run", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE id=$1 AND state='DONE' AND attempts=2`, leased[0].ID), 1)
	// The original worker waking up later cannot settle the re-leased job.
	if err := s.queue.Ack(ctx, leased[0]); !errors.Is(err, jobs.ErrLeaseLost) {
		t.Fatalf("old lease ack: %v", err)
	}
	assertP1Invariants(t, s)
}
