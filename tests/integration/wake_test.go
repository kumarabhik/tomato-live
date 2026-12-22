//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/wake"
	"tomatolive/internal/domain/presence"
)

// readyOrderAt is readyOrder for an arbitrary restaurant of the world.
func (s *stack) readyOrderAt(t testing.TB, w world, rest actor) uuid.UUID {
	t.Helper()
	st, b, err := s.raw("POST", "/api/orders", w.Customer.Token, []byte(orderJSON(rest.ID, "499.00")),
		map[string]string{"Idempotency-Key": uuid.NewString()})
	if err != nil || st != 201 {
		t.Fatalf("create: %d %s %v", st, b, err)
	}
	var o struct{ ID uuid.UUID }
	_ = json.Unmarshal(b, &o)
	body := paymentBody("evt_"+uuid.NewString(), o.ID, "499.00")
	if st, b, err := s.raw("POST", "/api/payments/webhook", "", body, s.signedHeader(body)); err != nil || st != 200 {
		t.Fatalf("pay: %d %s %v", st, b, err)
	}
	for _, target := range []string{"ACCEPTED", "READY"} {
		if st, b, err := s.raw("POST", "/api/orders/"+o.ID.String()+"/status", rest.Token, []byte(`{"status":"`+target+`"}`), nil); err != nil || st != 200 {
			t.Fatalf("%s: %d %s %v", target, st, b, err)
		}
	}
	return o.ID
}

// assignedAndPickedUp gives a fresh capacity-1 rider one picked-up order,
// so the rider is full until that order is delivered.
func (s *stack) assignedAndPickedUp(t *testing.T, w world, r actor, dist float64) uuid.UUID {
	t.Helper()
	id, off := s.offerFor(t, w, r, east(dist))
	expect(t, s.accept(t, r, off), 200, "")
	expect(t, s.call(t, "POST", "/api/orders/"+id.String()+"/status", r.Token, map[string]string{"status": "PICKED_UP"}), 200, "")
	return id
}

func (s *stack) dispatchJob(t testing.TB, order uuid.UUID) (uuid.UUID, time.Time, string) {
	t.Helper()
	var id uuid.UUID
	var runAt time.Time
	var state string
	if err := s.pool.QueryRow(context.Background(), `SELECT j.id, j.run_at, j.state FROM dispatch_jobs j JOIN orders o ON o.id=j.order_id
		WHERE j.order_id=$1 AND j.type='DISPATCH_ORDER' AND j.expected_generation=o.dispatch_generation`, order).Scan(&id, &runAt, &state); err != nil {
		t.Fatalf("dispatch job of %s: %v", order, err)
	}
	return id, runAt, state
}

// deferAll pushes every queued dispatch job into the future (a backlog that
// the no-candidate retry has deferred), so only a wake makes one due now.
func (s *stack) deferAll(t testing.TB) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), `UPDATE dispatch_jobs SET run_at = clock_timestamp() + interval '1 hour'
		WHERE state='QUEUED' AND type='DISPATCH_ORDER'`); err != nil {
		t.Fatal(err)
	}
}

func (s *stack) releaseWake(t testing.TB, claimOrder uuid.UUID) (state, reason string, job *uuid.UUID) {
	t.Helper()
	if err := s.pool.QueryRow(context.Background(), `SELECT w.state, coalesce(w.outcome_reason,''), w.scheduled_job_id FROM wake_events w
		JOIN slot_claims c ON c.id = w.claim_id WHERE c.order_id=$1`, claimOrder).Scan(&state, &reason, &job); err != nil {
		t.Fatalf("wake for %s: %v", claimOrder, err)
	}
	return
}

// P1-16: a delivery's wake schedules the OLDEST eligible waiting order WITHIN
// the freed rider's radius and cohort; an older order outside the radius is
// not woken; the dispatch job then offers the freed slot.
func TestWakeSchedulesOldestEligibleWithinRadius(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	if _, err := s.pool.Exec(context.Background(), `UPDATE restaurants SET pickup_lng = pickup_lng + 0.3 WHERE actor_id=$1`, w.Restaurant2.ID); err != nil {
		t.Fatal(err) // ~32 km east: outside the 10 km ladder
	}
	r := s.addRider(t, 1)
	held := s.assignedAndPickedUp(t, w, r, 300)

	far := s.readyOrderAt(t, w, w.Restaurant2) // oldest, out of radius
	mid := s.readyOrder(t, w)
	young := s.readyOrder(t, w)
	s.drainDueOnce(t) // rider full: every job defers (no candidate)
	s.deferAll(t)
	farJob, farRun, _ := s.dispatchJob(t, far)
	midJob, _, _ := s.dispatchJob(t, mid)
	_, youngRun, _ := s.dispatchJob(t, young)
	s.drainWakes(t) // flush the rider's earlier RECONNECT hint (rider full -> OBSOLETE)

	s.mustPing(t, r, east(300))
	expect(t, s.call(t, "POST", "/api/orders/"+held.String()+"/status", r.Token, map[string]string{"status": "DELIVERED"}), 200, "")
	if st, _, _ := s.releaseWake(t, held); st != "QUEUED" {
		t.Fatalf("delivery must commit a QUEUED wake, got %s", st)
	}
	s.drainWakes(t)
	st, reason, job := s.releaseWake(t, held)
	if st != "CONSUMED" || reason != "SCHEDULED" || job == nil || *job != midJob {
		t.Fatalf("wake: %s %s %v (want CONSUMED -> mid job %s, far job %s)", st, reason, job, midJob, farJob)
	}
	_, farAfter, _ := s.dispatchJob(t, far)
	_, youngAfter, _ := s.dispatchJob(t, young)
	if !farAfter.Equal(farRun) || !youngAfter.Equal(youngRun) {
		t.Fatal("only the chosen job may be rescheduled (no broad UPDATE)")
	}
	s.drainJobs(t)
	if o := offersOf(t, s, mid); len(o) != 1 || o[0].RiderID != r.ID || o[0].State != "PENDING" {
		t.Fatalf("the woken order must be offered the freed slot: %+v", o)
	}
	eq(t, "far order still waiting", len(offersOf(t, s, far)), 0)
	assertP1Invariants(t, s)
}

// P1-16/P1-17: a candidate job that is RUNNING (a dispatch worker mid-search
// whose snapshot predates the release) or row-locked by another transaction
// keeps the wake pending with capped backoff — never NO_ELIGIBLE_WORK — and
// once the job is back to QUEUED (deferred) the retry schedules it. When no
// waiting order exists the wake records NO_ELIGIBLE_WORK.
func TestWakeRetriesWhileCandidateRunningOrLocked(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 1)
	held := s.assignedAndPickedUp(t, w, r, 300)
	waiting := s.readyOrder(t, w)
	s.drainJobs(t)
	s.deferAll(t)
	s.drainWakes(t)
	job, _, _ := s.dispatchJob(t, waiting)

	// Capacity is released while the waiting order's job is mid-search.
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET state='RUNNING', lease_token=gen_random_uuid(),
		lease_until=clock_timestamp()+interval '30 seconds' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	s.mustPing(t, r, east(300))
	expect(t, s.call(t, "POST", "/api/orders/"+held.String()+"/status", r.Token, map[string]string{"status": "DELIVERED"}), 200, "")
	if _, err := s.wake.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if st, reason, _ := s.releaseWake(t, held); st != "QUEUED" || reason != "UNFINISHED_WORK" {
		t.Fatalf("RUNNING candidate must keep the wake pending: %s %s", st, reason)
	}
	eq(t, "retry is capped short (<= 2 s)", count(t, s, `SELECT count(*) FROM wake_events w JOIN slot_claims c ON c.id=w.claim_id
		WHERE c.order_id=$1 AND w.run_at <= clock_timestamp() + interval '2 seconds'`, held), 1)

	// The search finishes without a candidate: RUNNING -> QUEUED (deferred).
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET state='QUEUED', lease_token=NULL, lease_until=NULL,
		run_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	// ...but another transaction holds the job row: SKIP LOCKED skips it and
	// the unfinished-work check still keeps the wake.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM dispatch_jobs WHERE id=$1 FOR UPDATE`, job); err != nil {
		t.Fatal(err)
	}
	makeWakesDue := func() {
		if _, err := s.pool.Exec(ctx, `UPDATE wake_events SET run_at=clock_timestamp() WHERE state='QUEUED'`); err != nil {
			t.Fatal(err)
		}
	}
	makeWakesDue()
	if _, err := s.wake.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if st, reason, _ := s.releaseWake(t, held); st != "QUEUED" || reason != "UNFINISHED_WORK" {
		t.Fatalf("locked candidate must keep the wake pending: %s %s", st, reason)
	}
	_ = tx.Rollback(ctx)

	makeWakesDue()
	s.drainWakes(t)
	st, _, scheduled := s.releaseWake(t, held)
	if st != "CONSUMED" || scheduled == nil || *scheduled != job {
		t.Fatalf("after the job is QUEUED again the wake schedules it: %s %v", st, scheduled)
	}
	s.drainJobs(t)
	if o := offersOf(t, s, waiting); len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("freed slot must reach the waiting order: %+v", o)
	}

	// No waiting work at all: the next release records NO_ELIGIBLE_WORK.
	offs := offersOf(t, s, waiting)
	expect(t, s.accept(t, r, offs[0].ID), 200, "")
	expect(t, s.call(t, "POST", "/api/orders/"+waiting.String()+"/status", r.Token, map[string]string{"status": "PICKED_UP"}), 200, "")
	expect(t, s.call(t, "POST", "/api/orders/"+waiting.String()+"/status", r.Token, map[string]string{"status": "DELIVERED"}), 200, "")
	s.mustPing(t, r, east(300))
	s.drainWakes(t)
	if st, reason, _ := s.releaseWake(t, waiting); st != "NO_ELIGIBLE_WORK" {
		t.Fatalf("no waiting order: %s %s", st, reason)
	}
	assertP1Invariants(t, s)
}

// P1-17: 20 simultaneous deliveries with 100 eligible waiting orders. Wakes
// and dispatch run concurrently; no deadlock or lost wake; all 20 freed slots
// are refilled; each wake schedules a different job (SKIP LOCKED, no shared
// counter); capacity is never exceeded.
func TestConcurrentDeliveriesRefillFromWaitingBacklog(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	riders := make([]actor, 20)
	held := make([]uuid.UUID, 20)
	for i := range riders {
		riders[i] = s.addRider(t, 1)
		held[i] = s.assignedAndPickedUp(t, w, riders[i], float64(200+10*i))
	}
	s.readyOrders(t, w, 100)
	s.drainDueOnce(t)
	s.deferAll(t)
	s.drainWakes(t)
	eq(t, "every rider full", count(t, s, `SELECT count(*) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED')`), 20)

	for i, r := range riders {
		s.mustPing(t, r, east(float64(200+10*i)))
	}
	codes := make([]int, 20)
	barrier(20, func(i int) {
		codes[i] = s.call(t, "POST", "/api/orders/"+held[i].String()+"/status", riders[i].Token, map[string]string{"status": "DELIVERED"}).status
	})
	for i, c := range codes {
		if c != 200 {
			t.Fatalf("delivery %d: %d", i, c)
		}
	}
	// Wake consumers and the dispatch worker run at the same time.
	done := make(chan error, 2)
	go func() {
		for i := 0; i < 40; i++ {
			if _, err := s.wake.RunOnce(ctx); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	go func() {
		for i := 0; i < 40; i++ {
			if _, err := s.worker.RunOnce(ctx); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	// Let every wake reach a final state (bounded; no wake may be lost).
	for round := 0; round < 20 && count(t, s, `SELECT count(*) FROM wake_events WHERE release_reason='DELIVERED' AND state IN ('QUEUED','RUNNING')`) > 0; round++ {
		if _, err := s.pool.Exec(ctx, `UPDATE wake_events SET run_at=clock_timestamp() WHERE state='QUEUED'`); err != nil {
			t.Fatal(err)
		}
		s.drainWakes(t)
		s.drainDueOnce(t)
	}
	eq(t, "no delivery wake left unfinished or DEAD", count(t, s, `SELECT count(*) FROM wake_events WHERE release_reason='DELIVERED'
		AND state NOT IN ('CONSUMED','OBSOLETE','NO_ELIGIBLE_WORK')`), 0)
	consumed := count(t, s, `SELECT count(*) FROM wake_events WHERE release_reason='DELIVERED' AND state='CONSUMED'`)
	// A job may legitimately be scheduled twice (it ran, found no free rider
	// and deferred itself again); concurrent wakes taking the same job is
	// covered deterministically by TestConcurrentWakesScheduleDistinctJobs.
	t.Logf("distinct jobs scheduled by %d consumed wakes: %d", consumed,
		count(t, s, `SELECT count(DISTINCT scheduled_job_id) FROM wake_events WHERE release_reason='DELIVERED' AND state='CONSUMED'`))
	eq(t, "a non-consumed wake only when its rider was already refilled", count(t, s, `SELECT count(*) FROM wake_events WHERE release_reason='DELIVERED'
		AND state <> 'CONSUMED' AND outcome_reason <> 'RIDER_FULL'`), 0)
	fast := count(t, s, `SELECT count(*) FROM offers WHERE state='PENDING'`)
	t.Logf("fast path (wakes only): %d/20 slots refilled; %d wakes consumed", fast, consumed)
	if fast < 15 {
		t.Fatalf("wake fast path refilled only %d/20 slots", fast)
	}
	rows, err := s.pool.Query(ctx, `SELECT state || ':' || coalesce(outcome_reason,''), count(*) FROM wake_events WHERE release_reason='DELIVERED' GROUP BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		var n int
		_ = rows.Scan(&k, &n)
		t.Logf("delivery wakes %s = %d", k, n)
	}
	rows.Close()
	// Polling backstop: the deferred no-candidate retries come due (<= 2 s in
	// production; simulated here by making them due once).
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE state='QUEUED' AND type='DISPATCH_ORDER'`); err != nil {
		t.Fatal(err)
	}
	s.drainDueOnce(t)
	eq(t, "all 20 freed slots refilled (wakes + polling backstop)", count(t, s, `SELECT count(*) FROM offers WHERE state='PENDING'`), 20)
	eq(t, "never more live claims than slots", count(t, s, `SELECT count(*) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED')`), 20)
	eq(t, "no DEAD jobs or wakes", count(t, s, `SELECT (SELECT count(*) FROM dispatch_jobs WHERE state='DEAD') + (SELECT count(*) FROM wake_events WHERE state='DEAD')`), 0)
	assertP1Invariants(t, s)
}

// P1-17: reconnect and location recovery. A rider with a free slot coming
// back from UNKNOWN or known-offline commits one coalesced RECONNECT wake;
// steady pings write nothing; a full rider writes no hint; the hint wakes a
// waiting order for that rider.
func TestReconnectEmitsCoalescedWakeHint(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	waiting := s.readyOrder(t, w) // no rider yet: job defers
	s.drainJobs(t)
	s.deferAll(t)

	r := s.addRider(t, 1)
	reconnects := func(id uuid.UUID) int {
		return count(t, s, `SELECT count(*) FROM wake_events WHERE rider_id=$1 AND release_reason='RECONNECT'`, id)
	}
	s.mustPing(t, r, east(300)) // UNKNOWN -> fresh
	eq(t, "first ping is a reconnect", reconnects(r.ID), 1)
	s.mustPing(t, r, east(300))
	s.mustPing(t, r, east(300))
	eq(t, "steady pings add nothing", reconnects(r.ID), 1)
	s.setSample(t, r.ID, "default", 90*time.Second, 90*time.Second) // known offline
	s.mustPing(t, r, east(300))
	eq(t, "coalesced while one is unfinished", count(t, s, `SELECT count(*) FROM wake_events WHERE rider_id=$1 AND release_reason='RECONNECT' AND state IN ('QUEUED','RUNNING')`, r.ID), 1)

	s.drainWakes(t)
	var st string
	var job *uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT state, scheduled_job_id FROM wake_events WHERE rider_id=$1 AND release_reason='RECONNECT'`, r.ID).Scan(&st, &job); err != nil {
		t.Fatal(err)
	}
	want, _, _ := s.dispatchJob(t, waiting)
	if st != "CONSUMED" || job == nil || *job != want {
		t.Fatalf("reconnect wake: %s %v want job %s", st, job, want)
	}
	s.drainJobs(t)
	if o := offersOf(t, s, waiting); len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("reconnected rider must be offered the waiting order: %+v", o)
	}

	// A full rider (pending offer occupies its only slot) reconnecting writes no hint.
	s.setSample(t, r.ID, "default", 90*time.Second, 90*time.Second)
	s.mustPing(t, r, east(300))
	eq(t, "full rider: no new hint", reconnects(r.ID), 1)

	// Redis loses everything: the next ping is a reconnect from UNKNOWN.
	free := s.addRider(t, 1)
	s.mustPing(t, free, east(400))
	s.drainWakes(t)
	if err := s.rdb.Del(ctx, "loc:"+free.ID.String()).Err(); err != nil {
		t.Fatal(err)
	}
	s.mustPing(t, free, east(400))
	eq(t, "reconnect after cache loss", reconnects(free.ID), 2)
	assertP1Invariants(t, s)
}

// failingLocator simulates Redis being down for the wake consumer.
type failingLocator struct{}

func (failingLocator) Samples(context.Context, []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	return nil, 0, errors.New("redis: connection refused")
}

// P1-18: failed wake processing is retried, never dropped, and becomes DEAD
// only after the attempt cap (for the reconciler to report). A crashed
// consumer's lease expires and another consumer takes the event; the old
// lease can no longer settle it.
func TestWakeFailureRetryDeadAndLeaseExpiry(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 1)
	held := s.assignedAndPickedUp(t, w, r, 300)
	waiting := s.readyOrder(t, w)
	s.drainJobs(t)
	s.deferAll(t)
	s.drainWakes(t)
	expect(t, s.call(t, "POST", "/api/orders/"+held.String()+"/status", r.Token, map[string]string{"status": "DELIVERED"}), 200, "")

	broken := &wake.Service{Store: s.wstore, Locator: failingLocator{}, MaxAttempts: 3}
	for i := 1; i <= 3; i++ {
		if _, err := s.pool.Exec(ctx, `UPDATE wake_events SET run_at=clock_timestamp() WHERE state='QUEUED'`); err != nil {
			t.Fatal(err)
		}
		if _, err := broken.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		st, reason, _ := s.releaseWake(t, held)
		if i < 3 && (st != "QUEUED" || reason != "ERROR") {
			t.Fatalf("attempt %d: Redis failure must be retried, got %s %s", i, st, reason)
		}
		if i == 3 && st != "DEAD" {
			t.Fatalf("after the cap the wake is DEAD for the reconciler, got %s", st)
		}
	}
	eq(t, "last error recorded", count(t, s, `SELECT count(*) FROM wake_events WHERE state='DEAD' AND last_error LIKE '%connection refused%'`), 1)
	rep, err := s.recovery.RunOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.After.WakesDead != 1 {
		t.Fatalf("reconciler must report the dead wake: %+v", rep.After)
	}

	// Lease expiry: a consumer leases a wake and crashes. Reuse the sole
	// rider: it takes the waiting order, a new order waits behind it, and the
	// delivery's wake is leased by a consumer that then dies.
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE state='QUEUED' AND type='DISPATCH_ORDER'`); err != nil {
		t.Fatal(err)
	}
	s.mustPing(t, r, east(300))
	s.drainJobs(t)
	offs := offersOf(t, s, waiting)
	if len(offs) != 1 || offs[0].RiderID != r.ID {
		t.Fatalf("waiting order offer: %+v", offs)
	}
	expect(t, s.accept(t, r, offs[0].ID), 200, "")
	expect(t, s.call(t, "POST", "/api/orders/"+waiting.String()+"/status", r.Token, map[string]string{"status": "PICKED_UP"}), 200, "")
	s.readyOrder(t, w)
	s.drainJobs(t)
	s.deferAll(t)
	s.drainWakes(t)
	held2 := waiting
	expect(t, s.call(t, "POST", "/api/orders/"+held2.String()+"/status", r.Token, map[string]string{"status": "DELIVERED"}), 200, "")
	evs, err := s.wstore.Lease(ctx, 10, 30*time.Second)
	if err != nil || len(evs) != 1 {
		t.Fatalf("lease: %v %v", evs, err)
	}
	crashed := evs[0]
	if _, err := s.pool.Exec(ctx, `UPDATE wake_events SET lease_until = clock_timestamp() - interval '1 second' WHERE id=$1`, crashed.ID); err != nil {
		t.Fatal(err)
	}
	s.mustPing(t, r, east(300))
	s.drainWakes(t)
	if st, _, _ := s.releaseWake(t, held2); st != "CONSUMED" {
		t.Fatalf("expired lease must be taken over: %s", st)
	}
	if err := s.wstore.Finish(ctx, crashed, wake.StateObsolete, "LATE", nil); !errors.Is(err, wake.ErrLeaseLost) {
		t.Fatalf("the crashed consumer's lease must be fenced: %v", err)
	}
	if st, _, _ := s.releaseWake(t, held2); st != "CONSUMED" {
		t.Fatalf("a stale lease must not overwrite the outcome: %s", st)
	}
	assertP1Invariants(t, s)
}

// P1-16: two wakes processed at the same instant each lock a different
// QUEUED job (FOR UPDATE SKIP LOCKED); neither waits on or duplicates the
// other, and the two oldest waiting orders are scheduled.
func TestConcurrentWakesScheduleDistinctJobs(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	a, b := s.addRider(t, 1), s.addRider(t, 1)
	heldA := s.assignedAndPickedUp(t, w, a, 300)
	heldB := s.assignedAndPickedUp(t, w, b, 320)
	o1, o2 := s.readyOrder(t, w), s.readyOrder(t, w)
	s.readyOrder(t, w)
	s.drainJobs(t)
	s.deferAll(t)
	s.drainWakes(t)
	s.mustPing(t, a, east(300))
	s.mustPing(t, b, east(320))
	expect(t, s.call(t, "POST", "/api/orders/"+heldA.String()+"/status", a.Token, map[string]string{"status": "DELIVERED"}), 200, "")
	expect(t, s.call(t, "POST", "/api/orders/"+heldB.String()+"/status", b.Token, map[string]string{"status": "DELIVERED"}), 200, "")
	evs, err := s.wstore.Lease(ctx, 10, 30*time.Second)
	if err != nil || len(evs) != 2 {
		t.Fatalf("lease both delivery wakes: %v %v", evs, err)
	}
	errs := make([]error, 2)
	barrier(2, func(i int) { errs[i] = s.wake.Process(ctx, evs[i]) })
	for _, e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	j1, _, _ := s.dispatchJob(t, o1)
	j2, _, _ := s.dispatchJob(t, o2)
	eq(t, "two different jobs scheduled", count(t, s, `SELECT count(DISTINCT scheduled_job_id) FROM wake_events WHERE release_reason='DELIVERED' AND state='CONSUMED'`), 2)
	eq(t, "they are the two oldest waiting orders", count(t, s, `SELECT count(*) FROM wake_events WHERE release_reason='DELIVERED' AND scheduled_job_id = ANY($1)`, []uuid.UUID{j1, j2}), 2)
	s.drainJobs(t)
	eq(t, "both freed slots refilled", count(t, s, `SELECT count(*) FROM offers WHERE state='PENDING'`), 2)
	assertP1Invariants(t, s)
}
