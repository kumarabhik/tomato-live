//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// P1-04/P1-08/P1-09/P1-10: READY -> durable job -> worker reserves the
// nearest fresh free rider; exact offers shape; 30s DB deadline; expiry job
// and audit event in the same transaction; no public version bump.
func TestReadyDispatchesNearestFreshRider(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	near, far := s.addRider(t, 2), s.addRider(t, 2)
	s.mustPing(t, far, east(900))
	s.mustPing(t, near, east(300))

	id := s.readyOrder(t, w)
	_, _, vReady, _ := orderState(t, s, id)
	eq(t, "no offer before the worker runs", count(t, s, `SELECT count(*) FROM offers WHERE order_id=$1`, id), 0)
	s.drainJobs(t)

	offers := offersOf(t, s, id)
	if len(offers) != 1 || offers[0].RiderID != near.ID || offers[0].State != "PENDING" || offers[0].Generation != 1 || offers[0].Slot != 1 {
		t.Fatalf("offers: %+v", offers)
	}
	off := offers[0]
	// Exact contract shape for the offered rider; empty for the other.
	r := s.call(t, "GET", "/api/riders/"+near.ID.String()+"/offers", near.Token, nil)
	want := `{"offers":[{"offer_id":"` + off.ID.String() + `","order_id":"` + id.String() + `"}]}`
	if r.status != 200 || strings.TrimSpace(string(r.body)) != want {
		t.Fatalf("offers body: %d %s want %s", r.status, r.body, want)
	}
	exactEmptyOffers(t, s.call(t, "GET", "/api/riders/"+far.ID.String()+"/offers", far.Token, nil))

	eq(t, "deadline is exactly created_at + 30s", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND expires_at - created_at = interval '30 seconds'`, off.ID), 1)
	eq(t, "RESERVED claim on the same slot", count(t, s, `SELECT count(*) FROM slot_claims WHERE offer_id=$1 AND state='RESERVED' AND rider_id=$2 AND slot_no=1`, off.ID, near.ID), 1)
	eq(t, "expiry job due exactly at the deadline", count(t, s, `SELECT count(*) FROM dispatch_jobs j JOIN offers o ON o.id=j.offer_id
		WHERE j.type='EXPIRE_OFFER' AND j.offer_id=$1 AND j.run_at=o.expires_at AND j.state='QUEUED' AND j.expected_generation=1`, off.ID), 1)
	eq(t, "dispatch job acked", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER' AND state='DONE'`, id), 1)

	// Audit evidence on the existing event stream; not a public change.
	var payload []byte
	var pv *int64
	if err := s.pool.QueryRow(context.Background(), `SELECT payload, public_version FROM order_events WHERE order_id=$1 AND type='offer_created'`, id).Scan(&payload, &pv); err != nil {
		t.Fatal(err)
	}
	var ev struct {
		Rank      int            `json:"rank"`
		Distance  int64          `json:"distance_m"`
		Skipped   map[string]int `json:"skipped"`
		OfferID   string         `json:"offer_id"`
		ExpiresAt string         `json:"expires_at"`
	}
	_ = json.Unmarshal(payload, &ev)
	if pv != nil || ev.Rank != 1 || ev.OfferID != off.ID.String() || ev.Distance < 280 || ev.Distance > 320 || !sameKeys(ev.Skipped, "OFFLINE", "UNKNOWN", "STALE_POSITION", "FULL", "INELIGIBLE", "COOLDOWN", "CONTENDED") {
		t.Fatalf("offer_created audit: pv=%v %s", pv, payload)
	}
	if _, _, v, _ := orderState(t, s, id); v != vReady {
		t.Fatalf("offer creation must not bump the public version: %d -> %d", vReady, v)
	}
	// The order stays READY with no assignment until accept (P1-11).
	o := decodeOrder(t, s.call(t, "GET", "/api/orders/"+id.String(), w.Customer.Token, nil))
	if o.Status != "READY" || string(o.Assignment) != "null" {
		t.Fatalf("order: %+v", o)
	}
	assertP1Invariants(t, s)
}

// P1-08: nearest rider unavailable -> the next eligible (farther) rider.
func TestNearestUnavailableNextEligibleChosen(t *testing.T) {
	cases := []struct {
		name   string
		reason string
		spoil  func(t *testing.T, s *stack, w world, near actor)
	}{
		{"nearest full", "FULL", func(t *testing.T, s *stack, w world, near actor) {
			// Fill the nearest rider's only slot with another order first.
			other := s.readyOrder(t, w)
			s.drainJobs(t)
			if o := offersOf(t, s, other); len(o) != 1 || o[0].RiderID != near.ID {
				t.Fatalf("setup: %+v", o)
			}
		}},
		{"nearest offline (heartbeat 61s old)", "OFFLINE", func(t *testing.T, s *stack, _ world, near actor) {
			s.setSample(t, near.ID, "default", 61*time.Second, 61*time.Second)
		}},
		{"nearest unknown (no Redis record)", "UNKNOWN", func(t *testing.T, s *stack, _ world, near actor) {
			s.rdb.Del(context.Background(), "loc:"+near.ID.String())
		}},
		{"nearest stale trustworthy GPS (poor fixes only)", "STALE_POSITION", func(t *testing.T, s *stack, _ world, near actor) {
			s.setSample(t, near.ID, "default", time.Second, 56*time.Second)
			// Fresh but poor-accuracy pings keep it ONLINE without a good fix.
			if r := s.ping(t, near, east(100), `,"accuracy":500`); r.status != 200 || !strings.Contains(string(r.body), `"position_quality":"poor"`) {
				t.Fatalf("poor ping: %d %s", r.status, r.body)
			}
		}},
		{"nearest service disabled", "INELIGIBLE", func(t *testing.T, s *stack, _ world, near actor) {
			if _, err := s.pool.Exec(context.Background(), `UPDATE riders SET service_enabled=false WHERE actor_id=$1`, near.ID); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStack(t, stackOpts{})
			w := newWorld(t, s)
			near, far := s.addRider(t, 1), s.addRider(t, 2)
			s.mustPing(t, near, east(100))
			s.mustPing(t, far, east(1500))
			c.spoil(t, s, w, near)
			id := s.readyOrder(t, w)
			s.drainJobs(t)
			o := offersOf(t, s, id)
			if len(o) != 1 || o[0].RiderID != far.ID {
				t.Fatalf("want offer to the farther free rider, got %+v", o)
			}
			var skipped int
			if err := s.pool.QueryRow(context.Background(), `SELECT (payload->'skipped'->>$2)::int FROM order_events
				WHERE order_id=$1 AND type='offer_created'`, id, c.reason).Scan(&skipped); err != nil {
				t.Fatal(err)
			}
			if skipped < 1 {
				t.Fatalf("evidence must count the nearest rider as %s", c.reason)
			}
			assertP1Invariants(t, s)
		})
	}
}

// P1-10: no candidate is normal backlog: the job is deferred (same
// generation, attempts not consumed), never DEAD, and dispatches once a rider
// appears.
func TestNoCandidateRetriesSameGeneration(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.readyOrder(t, w)
	for i := 0; i < 3; i++ {
		s.drainJobs(t)
		if _, err := s.pool.Exec(context.Background(), `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE order_id=$1 AND state='QUEUED'`, id); err != nil {
			t.Fatal(err)
		}
	}
	var state, lastErr string
	var attempts int
	var delay float64
	if err := s.pool.QueryRow(context.Background(), `SELECT state, attempts, coalesce(last_error,''), 0 FROM dispatch_jobs
		WHERE order_id=$1 AND type='DISPATCH_ORDER' AND expected_generation=1`, id).Scan(&state, &attempts, &lastErr, &delay); err != nil {
		t.Fatal(err)
	}
	if state != "QUEUED" || attempts != 0 || !strings.HasPrefix(lastErr, "NO_CANDIDATE") {
		t.Fatalf("job: state=%s attempts=%d err=%q", state, attempts, lastErr)
	}
	// Retry is scheduled within the short 0.5–2s window, not a long backoff.
	s.drainJobs(t)
	eq(t, "retry delay <= 2s", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND state='QUEUED'
		AND run_at <= clock_timestamp() + interval '2 seconds'`, id), 1)
	rider := s.addRider(t, 1)
	s.mustPing(t, rider, east(200))
	if _, err := s.pool.Exec(context.Background(), `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE order_id=$1 AND state='QUEUED'`, id); err != nil {
		t.Fatal(err)
	}
	s.drainJobs(t)
	if o := offersOf(t, s, id); len(o) != 1 || o[0].RiderID != rider.ID || o[0].Generation != 1 {
		t.Fatalf("offer after rider appears: %+v", o)
	}
	assertP1Invariants(t, s)
}

// P1-10/P1-03: expiry at the DB deadline releases the exact claim, advances
// the generation, enqueues the next dispatch and a wake event atomically; the
// next offer prefers an untried rider; a sole rider is re-offered after the
// short reuse backoff (never an indefinite cooldown). The TTL is shortened IN
// PROCESS only (deployed config rejects anything but 30s).
func TestOfferExpiryRedispatchesUntriedThenReuses(t *testing.T) {
	s := newStack(t, stackOpts{offerTTL: 700 * time.Millisecond})
	w := newWorld(t, s)
	a, b := s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, a, east(200))
	s.mustPing(t, b, east(600))
	id := s.readyOrder(t, w)
	s.drainJobs(t)
	first := offersOf(t, s, id)
	if len(first) != 1 || first[0].RiderID != a.ID {
		t.Fatalf("first offer: %+v", first)
	}
	// An early expiry run (before the deadline) defers and changes nothing.
	if err := s.dispatch.Expire(context.Background(), first[0].ID); err == nil || !strings.Contains(err.Error(), "OFFER_NOT_DUE") {
		t.Fatalf("early expiry must defer, got %v", err)
	}
	eq(t, "still pending", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND state='PENDING'`, first[0].ID), 1)

	waitUntilDBPast(t, s, first[0].ID)
	s.mustPing(t, a, east(200)) // keep both fresh
	s.mustPing(t, b, east(600))
	s.drainJobs(t)
	all := offersOf(t, s, id)
	if len(all) != 2 || all[0].State != "EXPIRED" || all[1].RiderID != b.ID || all[1].Generation != 2 || all[1].State != "PENDING" {
		t.Fatalf("after first expiry: %+v", all)
	}
	eq(t, "claim released EXPIRED", count(t, s, `SELECT count(*) FROM slot_claims WHERE offer_id=$1 AND state='RELEASED' AND release_reason='EXPIRED'`, first[0].ID), 1)
	eq(t, "wake event for the freed slot", count(t, s, `SELECT count(*) FROM wake_events w JOIN slot_claims c ON c.id=w.claim_id
		WHERE c.offer_id=$1 AND w.release_reason='EXPIRED' AND w.rider_id=$2 AND w.state='QUEUED'`, first[0].ID, a.ID), 1)
	eq(t, "generation advanced once", count(t, s, `SELECT count(*) FROM orders WHERE id=$1 AND dispatch_generation=2`, id), 1)
	exactEmptyOffers(t, s.call(t, "GET", "/api/riders/"+a.ID.String()+"/offers", a.Token, nil))
	// A stale duplicate dispatch for generation 1 is a no-op.
	if err := s.dispatch.Dispatch(context.Background(), id, 1); err != nil {
		t.Fatalf("old generation dispatch: %v", err)
	}
	eq(t, "no extra offer from an old generation", len(offersOf(t, s, id)), 2)

	// Second expiry: both riders tried. Once a tried rider's short reuse
	// backoff passes, the order is re-offered (never an indefinite cooldown).
	waitUntilDBPast(t, s, all[1].ID)
	deadline := time.Now().Add(6 * time.Second)
	for len(offersOf(t, s, id)) < 3 && time.Now().Before(deadline) {
		s.mustPing(t, a, east(200))
		s.mustPing(t, b, east(600))
		if _, err := s.pool.Exec(context.Background(), `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE order_id=$1 AND state='QUEUED' AND type='DISPATCH_ORDER'`, id); err != nil {
			t.Fatal(err)
		}
		s.drainJobs(t)
		time.Sleep(200 * time.Millisecond)
	}
	third := offersOf(t, s, id)
	if len(third) != 3 || third[2].Generation != 3 || third[2].State != "PENDING" {
		t.Fatalf("reuse after short backoff: %+v", third)
	}
	// Audit events are non-public; versions monotone, event_seq contiguous.
	eq(t, "offer audit events are not public", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type LIKE 'offer_%' AND public_version IS NOT NULL`, id), 0)
	eq(t, "event_seq contiguous", count(t, s, `SELECT count(*) FROM (SELECT event_seq, row_number() OVER (ORDER BY event_seq) rn FROM order_events WHERE order_id=$1) x WHERE event_seq<>rn`, id), 0)
	assertP1Invariants(t, s, "D04")
}

// waitUntilDBPast waits (bounded) until the DB clock is past an offer deadline.
func waitUntilDBPast(t *testing.T, s *stack, offer uuid.UUID) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND clock_timestamp() >= expires_at`, offer) == 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("offer deadline never passed")
}

// P1-10 + I08: cancelling an order that holds a pending offer releases the
// exact claim and ends the offer in the same transaction; the later expiry
// job is a no-op.
func TestCancelReleasesPendingOffer(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(250))
	id := s.readyOrder(t, w)
	s.drainJobs(t)
	off := offersOf(t, s, id)
	if len(off) != 1 {
		t.Fatalf("setup: %+v", off)
	}
	resp := s.setStatus(t, w.Customer, id, "CANCELLED")
	expect(t, resp, 200, "")
	if o := decodeOrder(t, resp); o.Status != "CANCELLED" || o.PaymentStatus != "REFUND_PENDING" {
		t.Fatalf("cancel: %+v", o)
	}
	eq(t, "offer CANCELLED", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND state='CANCELLED' AND ended_at IS NOT NULL`, off[0].ID), 1)
	eq(t, "claim RELEASED CANCELLED", count(t, s, `SELECT count(*) FROM slot_claims WHERE offer_id=$1 AND state='RELEASED' AND release_reason='CANCELLED'`, off[0].ID), 1)
	eq(t, "wake event", count(t, s, `SELECT count(*) FROM wake_events WHERE rider_id=$1 AND release_reason='CANCELLED'`, r.ID), 1)
	exactEmptyOffers(t, s.call(t, "GET", "/api/riders/"+r.ID.String()+"/offers", r.Token, nil))
	if err := s.dispatch.Expire(context.Background(), off[0].ID); err != nil {
		t.Fatalf("expiry after cancel must be a no-op: %v", err)
	}
	s.drainJobs(t)
	eq(t, "refund completed once", count(t, s, `SELECT count(*) FROM refunds f JOIN payment_receipts p ON p.id=f.receipt_id WHERE p.order_id=$1 AND f.state='COMPLETED'`, id), 1)
	assertP1Invariants(t, s)
	// The freed slot is immediately reusable by another order.
	id2 := s.readyOrder(t, w)
	s.drainJobs(t)
	if o := offersOf(t, s, id2); len(o) != 1 || o[0].RiderID != r.ID || o[0].Slot != 1 {
		t.Fatalf("slot reuse: %+v", o)
	}
	assertP1Invariants(t, s)
}

// P1-04: READY + generation + job + event are one transaction. A failure
// injected after the job insert (a real trigger in this test DB) rolls back
// everything: no job, status unchanged. A worker that is down after commit
// loses nothing: the durable job is dispatched when a worker returns.
func TestReadyAtomicWithDispatchJob(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(300))
	id := s.mustOrder(t, w)
	expect(t, s.pay(t, "evt_"+uuid.NewString(), id, "499.00"), 200, "")
	expect(t, s.setStatus(t, w.Restaurant, id, "ACCEPTED"), 200, "")

	for _, q := range []string{
		`CREATE FUNCTION fail_ready() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		   IF NEW.type = 'status_ready' THEN RAISE EXCEPTION 'injected crash before READY commit'; END IF; RETURN NEW; END $$`,
		`CREATE TRIGGER trg_fail_ready AFTER INSERT ON order_events FOR EACH ROW EXECUTE FUNCTION fail_ready()`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, s.setStatus(t, w.Restaurant, id, "READY"), 500, "INTERNAL")
	if st, _, _, _ := orderState(t, s, id); st != "ACCEPTED" {
		t.Fatalf("rolled-back READY left status %s", st)
	}
	eq(t, "no dispatch job after rollback", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER'`, id), 0)
	eq(t, "generation unchanged", count(t, s, `SELECT count(*) FROM orders WHERE id=$1 AND dispatch_generation=0`, id), 1)
	if _, err := s.pool.Exec(ctx, `DROP TRIGGER trg_fail_ready ON order_events; DROP FUNCTION fail_ready()`); err != nil {
		t.Fatal(err)
	}

	expect(t, s.setStatus(t, w.Restaurant, id, "READY"), 200, "")
	eq(t, "job committed with READY", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER' AND state='QUEUED' AND expected_generation=1`, id), 1)
	// "Worker down" after commit: nothing runs, nothing is lost.
	time.Sleep(50 * time.Millisecond)
	eq(t, "no offer without a worker", count(t, s, `SELECT count(*) FROM offers WHERE order_id=$1`, id), 0)
	s.drainJobs(t) // a worker comes back
	if o := offersOf(t, s, id); len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("offer after worker recovery: %+v", o)
	}
	assertP1Invariants(t, s)
}

// sameKeys reports whether m has exactly the given keys.
func sameKeys(m map[string]int, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}
