//go:build integration

package integration

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

// seedOfferHistory adds n historical (EXPIRED) offers across riders on
// cancelled orders so the planner faces realistic volume.
func seedOfferHistory(t testing.TB, s *stack, w world, riders, n int) {
	t.Helper()
	ctx := context.Background()
	_, err := s.pool.Exec(ctx, `
		WITH r AS (
			INSERT INTO actors (id, role) SELECT gen_random_uuid(), 'rider' FROM generate_series(1, $1) RETURNING id
		), rr AS (
			INSERT INTO riders (actor_id, capacity) SELECT id, 1 FROM r RETURNING actor_id
		)
		INSERT INTO rider_slots (rider_id, slot_no) SELECT actor_id, 1 FROM rr`, riders)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.pool.Exec(ctx, `
		WITH o AS (
			INSERT INTO orders (id, customer_id, restaurant_id, status, total, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng,
			                    dropoff_source, prep_estimate_seconds, promised_at, cancelled_at, cancel_reason, event_seq)
			SELECT gen_random_uuid(), $1, $2, 'CANCELLED', 499.00, 12.97, 77.59, 12.98, 77.60, 'request', 900,
			       now(), now(), 'seed', 1
			FROM generate_series(1, $3) RETURNING id
		), rs AS (SELECT actor_id, row_number() OVER () - 1 AS i FROM riders WHERE actor_id NOT IN (SELECT rider_id FROM slot_claims)),
		   ord AS (SELECT id, row_number() OVER () - 1 AS i FROM o)
		INSERT INTO offers (id, order_id, rider_id, slot_no, generation, attempt_no, state, created_at, expires_at, ended_at)
		SELECT gen_random_uuid(), ord.id, rs.actor_id, 1, 1, 1, 'EXPIRED', now() - interval '1 hour',
		       now() - interval '1 hour' + interval '30 seconds', now() - interval '1 hour' + interval '30 seconds'
		FROM ord JOIN rs ON rs.i = ord.i % (SELECT count(*) FROM rs)`, w.Customer.ID, w.Restaurant.ID, n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `ANALYZE offers; ANALYZE slot_claims; ANALYZE orders`); err != nil {
		t.Fatal(err)
	}
}

// P1-09: the offers poll reads only indexed PENDING rows. With 20k
// historical offers the plan must use the partial index ix_offers_rider_pending.
func TestOffersPollUsesPendingIndex(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	seedOfferHistory(t, s, w, 200, 20000)
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(200))
	id := s.readyOrder(t, w)
	s.drainJobs(t)
	eq(t, "history rows", count(t, s, `SELECT count(*) FROM offers WHERE state='EXPIRED'`), 20000)

	rows, err := s.pool.Query(context.Background(), `EXPLAIN (ANALYZE, BUFFERS)
		SELECT id, order_id FROM offers WHERE rider_id = $1 AND state = 'PENDING' AND expires_at > clock_timestamp()
		ORDER BY created_at, id`, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, l)
	}
	rows.Close()
	plan := strings.Join(lines, "\n")
	t.Logf("offers poll plan:\n%s", plan)
	// Both candidate indexes are partial (WHERE state = 'PENDING'); with one
	// pending row the planner may pick either. The property that matters is
	// that historical rows are never scanned.
	usesPending := strings.Contains(plan, "Index Scan using ix_offers_rider_pending") ||
		strings.Contains(plan, "Index Scan using uq_pending_order_offer")
	if !usesPending || strings.Contains(plan, "Seq Scan on offers") || strings.Contains(plan, "ix_offers_order") {
		t.Fatalf("offers poll must read only a PENDING partial index:\n%s", plan)
	}
	if m := regexp.MustCompile(`shared hit=(\d+)`).FindStringSubmatch(plan); m == nil || len(m[1]) > 2 {
		t.Fatalf("offers poll touched too many buffers:\n%s", plan)
	}
	body := s.call(t, "GET", "/api/riders/"+r.ID.String()+"/offers", r.Token, nil)
	if body.status != 200 || !strings.Contains(string(body.body), id.String()) {
		t.Fatalf("poll: %d %s", body.status, body.body)
	}
}

// BenchmarkOffersPoll measures one authenticated GET /api/riders/{id}/offers
// through the full in-process HTTP stack against real PostgreSQL (auth actor
// read + indexed pending-offer read) with 20k historical offers present.
func BenchmarkOffersPoll(b *testing.B) {
	s := newStack(b, stackOpts{})
	w := newWorld(b, s)
	seedOfferHistory(b, s, w, 200, 20000)
	r := s.addRider(b, 1)
	s.mustPing(b, r, east(200))
	_ = s.readyOrder(b, w)
	for i := 0; i < 5; i++ { // run the dispatch job
		if n, err := s.worker.RunOnce(context.Background()); err != nil || n == 0 {
			break
		}
	}
	path := "/api/riders/" + r.ID.String() + "/offers"
	b.ResetTimer()
	b.Run("serial", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			st, _, err := s.raw("GET", path, r.Token, nil, nil)
			if err != nil || st != 200 {
				b.Fatalf("%d %v", st, err)
			}
		}
	})
	b.Run("parallel", func(b *testing.B) {
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				st, _, err := s.raw("GET", path, r.Token, nil, nil)
				if err != nil || st != 200 {
					b.Errorf("%d %v", st, err)
					return
				}
			}
		})
	})
}
