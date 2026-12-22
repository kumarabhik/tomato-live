//go:build integration

package integration

import (
	"context"
	"testing"
)

// Batch 5 checkpoint: pickup NEVER releases capacity. A capacity-2 rider
// with two accepted and picked-up orders holds both slots; a third READY
// order is not offered to them (not even after retries) until one of the
// assignments is legally released by delivery. The freed slot is the exact
// slot the delivered order held.
func TestPickupKeepsCapacityUntilDelivery(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	ctx := context.Background()
	live := func() int {
		return count(t, s, `SELECT count(*) FROM slot_claims WHERE rider_id=$1 AND state IN ('RESERVED','ASSIGNED')`, r.ID)
	}

	idA, offA := s.offerFor(t, w, r, east(250))
	expect(t, s.accept(t, r, offA), 200, "")
	idB, offB := s.offerFor(t, w, r, east(250))
	expect(t, s.accept(t, r, offB), 200, "")
	for _, id := range []string{idA.String(), idB.String()} {
		expect(t, s.call(t, "POST", "/api/orders/"+id+"/status", r.Token, map[string]string{"status": "PICKED_UP"}), 200, "")
		// A pickup replay is a no-op and must not release either.
		expect(t, s.call(t, "POST", "/api/orders/"+id+"/status", r.Token, map[string]string{"status": "PICKED_UP"}), 200, "")
	}
	eq(t, "both picked-up assignments still hold a slot", live(), 2)
	eq(t, "no claim released by pickup", count(t, s, `SELECT count(*) FROM slot_claims WHERE rider_id=$1 AND state='RELEASED'`, r.ID), 0)
	eq(t, "no wake event from pickup", count(t, s, `SELECT count(*) FROM wake_events WHERE rider_id=$1 AND release_reason <> 'RECONNECT'`, r.ID), 0)
	var slotA int
	if err := s.pool.QueryRow(ctx, `SELECT slot_no FROM slot_claims WHERE order_id=$1 AND state='ASSIGNED'`, idA).Scan(&slotA); err != nil {
		t.Fatal(err)
	}

	s.mustPing(t, r, east(250))
	idC := s.readyOrder(t, w)
	for i := 0; i < 3; i++ { // the no-candidate retry runs repeatedly and still finds no slot
		s.drainJobs(t)
		s.mustPing(t, r, east(250))
		if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE order_id=$1 AND state='QUEUED'`, idC); err != nil {
			t.Fatal(err)
		}
	}
	s.drainJobs(t)
	eq(t, "third order not offered while both slots are held", len(offersOf(t, s, idC)), 0)
	eq(t, "still exactly capacity live claims", live(), 2)
	assertP1Invariants(t, s)

	// Legal release: delivery of A frees A's exact slot; C can now be offered.
	expect(t, s.call(t, "POST", "/api/orders/"+idA.String()+"/status", r.Token, map[string]string{"status": "DELIVERED"}), 200, "")
	eq(t, "delivery released one slot", live(), 1)
	s.mustPing(t, r, east(250))
	if _, err := s.pool.Exec(ctx, `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE order_id=$1 AND state='QUEUED'`, idC); err != nil {
		t.Fatal(err)
	}
	s.drainJobs(t)
	offs := offersOf(t, s, idC)
	if len(offs) != 1 || offs[0].RiderID != r.ID || offs[0].State != "PENDING" || offs[0].Slot != slotA {
		t.Fatalf("after delivery the third order should take the freed slot %d: %+v", slotA, offs)
	}
	eq(t, "capacity full again", live(), 2)
	assertP1Invariants(t, s)
}
