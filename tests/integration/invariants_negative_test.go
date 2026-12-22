//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Negative control for tests/sql/p1_invariants.sql: corrupt a scratch test DB
// directly (bypassing the application) and confirm each check that can be
// violated without dropping a constraint reports it. Checks guarded by
// constraints (e.g. I04 slot count, I07) are cross-checks and cannot be
// violated here; that is the point of the constraints.
func TestP1InvariantSQLDetectsInjectedViolations(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(200))
	id := s.readyOrder(t, w)
	s.drainJobs(t)
	assertP1Invariants(t, s) // clean before corruption

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	off := offersOf(t, s, id)[0]
	// I05 + I10: claim released behind the application's back (offer stays
	// PENDING, no wake event written).
	exec(`UPDATE slot_claims SET state='RELEASED', released_at=clock_timestamp(), release_reason='EXPIRED' WHERE offer_id=$1`, off.ID)
	// I10: READY order with no dispatch job for its generation.
	id2 := s.readyOrder(t, w)
	exec(`DELETE FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER'`, id2)
	// I13: generation ahead of the order.
	exec(`UPDATE offers SET generation = 9 WHERE id=$1`, off.ID)
	// D04 + D06: wrong lifetime, public audit event.
	exec(`UPDATE offers SET expires_at = created_at + interval '10 seconds' WHERE id=$1`, off.ID)
	exec(`UPDATE order_events SET public_version = 999 WHERE order_id=$1 AND type='offer_created'`, id)
	// I08: terminal order with a live claim (cancel directly in SQL).
	id3 := s.readyOrder(t, w)
	s.drainJobs(t)
	exec(`UPDATE orders SET status='CANCELLED', cancelled_at=clock_timestamp(), cancel_reason='sql' , payment_status='REFUND_PENDING' WHERE id=$1`, id3)
	// D08: an eval-cohort rider holding a normal-mode order's offer.
	cohort := uuid.New()
	exec(`INSERT INTO eval_cohorts (id, near_lat, near_lng, rider_count, restaurant_count, customer_count, status) VALUES ($1,1,1,1,0,0,'READY')`, cohort)
	exec(`UPDATE actors SET cohort_id=$1 WHERE id=$2`, cohort, r.ID)

	rows, err := s.pool.Query(ctx, p1Checks(t))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := map[string]int{}
	for rows.Next() {
		var name string
		var v int
		if err := rows.Scan(&name, &v); err != nil {
			t.Fatal(err)
		}
		if v > 0 {
			found[name] = v
		}
	}
	want := []string{
		"I05 PENDING offers without exactly one matching RESERVED claim",
		"I08 terminal orders holding a live claim",
		"I08 PENDING offers on orders that are not READY+PAID",
		"I10 READY orders without a dispatch job",
		"I10 released claims without a durable wake event",
		"I13 offers or jobs ahead of their order generation",
		"D08 offers to a rider outside the restaurant cohort",
		"D04 offer lifetime is not the 30 s contract",
		"D06 offer audit events that bumped the public version",
	}
	for _, k := range want {
		hit := false
		for name := range found {
			if strings.HasPrefix(name, k) {
				hit = true
			}
		}
		if !hit {
			t.Errorf("invariant SQL missed injected violation: %s (found %v)", k, found)
		}
	}
	t.Logf("detected %d/%d injected violation classes: %v", len(want), len(want), found)
}

// Negative control for the batch 4 checks (P1-11..P1-15): each assignment,
// stop-plan, delivery and revocation check reports a violation planted
// directly in SQL behind the application's back.
func TestP1AssignmentInvariantSQLDetectsInjectedViolations(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 10)
	assertP1Invariants(t, s) // clean before corruption
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	assigned := func() (uuid.UUID, uuid.UUID, uuid.UUID) { return s.assignedFor(t, w, r) }

	// I06: PICKED_UP without a live ASSIGNED claim; I08: DELIVERED without a
	// DELIVERED release (both on plain READY orders with no assignment).
	s.mustPing(t, r, east(200))
	plain1, plain2 := s.readyOrder(t, w), s.readyOrder(t, w)
	exec(`UPDATE orders SET status='PICKED_UP', picked_up_at=clock_timestamp() WHERE id=$1`, plain1)
	exec(`UPDATE orders SET status='DELIVERED', picked_up_at=clock_timestamp(), delivered_at=clock_timestamp() WHERE id=$1`, plain2)
	// I08 terminal with active stops (+ live claim): cancel in SQL only.
	o1, _, _ := assigned()
	exec(`UPDATE orders SET status='CANCELLED', cancelled_at=clock_timestamp(), cancel_reason='sql', payment_status='REFUND_PENDING' WHERE id=$1`, o1)
	// I17 stops whose claim is no longer live (claim released in SQL).
	_, _, c2 := assigned()
	exec(`UPDATE slot_claims SET state='RELEASED', released_at=clock_timestamp(), release_reason='CANCELLED' WHERE id=$1`, c2)
	// I17 READY assignment without its stops.
	o3, _, _ := assigned()
	exec(`DELETE FROM route_stops WHERE order_id=$1`, o3)
	// I17 pickup after dropoff, and non-contiguous positions. Planted last
	// (below): a later pickup renumbers the rider's plan and would heal it.
	o4, _, _ := assigned()
	// I06 accepted offer whose claim was assigned at another time; D06
	// assignment event without a public version.
	o5, _, c5 := assigned()
	exec(`UPDATE slot_claims SET assigned_at = assigned_at + interval '1 second' WHERE id=$1`, c5)
	exec(`UPDATE order_events SET public_version = NULL WHERE order_id=$1 AND type='assignment_confirmed'`, o5)
	// I15 revoked at/after pickup.
	o6, _, c6 := assigned()
	if res := s.statusBody(t, r, o6, `{"status":"PICKED_UP"}`); res.status != 200 {
		t.Fatalf("pickup: %d %s", res.status, res.body)
	}
	exec(`UPDATE slot_claims SET state='RELEASED', released_at=clock_timestamp(), release_reason='OFFLINE_REVOKED' WHERE id=$1`, c6)
	// I15 revoked rider offered the same order (revocation dated before the offer).
	_, off7, c7 := assigned()
	exec(`UPDATE slot_claims SET state='RELEASED', release_reason='OFFLINE_REVOKED',
		released_at = (SELECT created_at FROM offers WHERE id=$2) - interval '1 second' WHERE id=$1`, c7, off7)
	exec(`UPDATE route_stops SET position = position + 100 WHERE order_id=$1 AND type='PICKUP'`, o4)

	rows, err := s.pool.Query(ctx, p1Checks(t))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := map[string]int{}
	for rows.Next() {
		var name string
		var v int
		if err := rows.Scan(&name, &v); err != nil {
			t.Fatal(err)
		}
		if v > 0 {
			found[name] = v
		}
	}
	want := []string{
		"I06 PICKED_UP orders without exactly one live ASSIGNED claim",
		"I08 DELIVERED orders without exactly one claim released DELIVERED",
		"I08 terminal orders with active stops",
		"I17 active stops whose claim is not a live ASSIGNED claim",
		"I17 ASSIGNED READY orders without exactly an active PICKUP and DROPOFF",
		"I17 active pickup not before its dropoff",
		"I17 riders whose active stop positions are not 0..n-1",
		"I06 ACCEPTED offers whose claim was never assigned or assigned at another time",
		"D06 assignment events that did not bump the public version",
		"I15 assignments revoked at or after pickup",
		"I15 revoked rider offered the same order again",
	}
	for _, k := range want {
		hit := false
		for name := range found {
			if strings.HasPrefix(name, k) {
				hit = true
			}
		}
		if !hit {
			t.Errorf("invariant SQL missed injected violation: %s (found %v)", k, found)
		}
	}
	t.Logf("detected %d/%d injected batch-4 violation classes", len(want), len(want))
}

// Negative control for the batch 5 wake checks (W01..W05; W04 is guarded by
// uq_wake_reconnect_unfinished and is a cross-check): each check reports a
// violation planted directly in SQL behind the application's back.
func TestP1WakeInvariantSQLDetectsInjectedViolations(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 2)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	_, off := s.offerFor(t, w, r, east(200))
	expect(t, s.decline(t, r, off), 200, "")
	assertP1Invariants(t, s) // clean before corruption
	var expireJob uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM dispatch_jobs WHERE offer_id=$1 AND type='EXPIRE_OFFER'`, off).Scan(&expireJob); err != nil {
		t.Fatal(err)
	}
	// W01: the release wake no longer matches its claim's reason.
	exec(`UPDATE wake_events SET release_reason='EXPIRED' WHERE claim_id=(SELECT id FROM slot_claims WHERE offer_id=$1)`, off)
	// W02: a release wake without a claim.
	exec(`INSERT INTO wake_events (id, source_key, rider_id, scope, release_reason) VALUES ($1,'neg:w02',$2,'normal','DELIVERED')`, uuid.New(), r.ID)
	// W03: CONSUMED pointing at a job that is not a dispatch job.
	exec(`INSERT INTO wake_events (id, source_key, rider_id, scope, release_reason, state, outcome_at, outcome_reason, scheduled_job_id)
		VALUES ($1,'neg:w03',$2,'normal','RECONNECT','CONSUMED',clock_timestamp(),'SCHEDULED',$3)`, uuid.New(), r.ID, expireJob)
	// W05: finished without a reason.
	exec(`INSERT INTO wake_events (id, source_key, rider_id, scope, release_reason, state, outcome_at)
		VALUES ($1,'neg:w05',$2,'normal','RECONNECT','NO_ELIGIBLE_WORK',clock_timestamp())`, uuid.New(), r.ID)

	rows, err := s.pool.Query(ctx, p1Checks(t))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := map[string]int{}
	for rows.Next() {
		var name string
		var v int
		if err := rows.Scan(&name, &v); err != nil {
			t.Fatal(err)
		}
		if v > 0 {
			found[name] = v
		}
	}
	for _, k := range []string{"W01 ", "W02 ", "W03 ", "W05 "} {
		hit := false
		for name := range found {
			if strings.HasPrefix(name, k) {
				hit = true
			}
		}
		if !hit {
			t.Errorf("invariant SQL missed injected violation: %s (found %v)", k, found)
		}
	}
	t.Logf("detected: %v", found)
}
