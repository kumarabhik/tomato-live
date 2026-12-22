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
