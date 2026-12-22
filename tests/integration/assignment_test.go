//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/geo"
)

// assignmentJSON is the order view's assignment object.
type assignmentJSON struct {
	AssignmentID uuid.UUID `json:"assignment_id"`
	OfferID      uuid.UUID `json:"offer_id"`
	RiderID      uuid.UUID `json:"rider_id"`
	Active       bool      `json:"active"`
}

func assignmentOf(t testing.TB, r resp) *assignmentJSON {
	t.Helper()
	o := decodeOrder(t, r)
	if string(o.Assignment) == "null" {
		return nil
	}
	var a assignmentJSON
	if err := json.Unmarshal(o.Assignment, &a); err != nil {
		t.Fatalf("assignment: %s", o.Assignment)
	}
	return &a
}

// offerFor pings the rider at p, readies an order and runs the worker; the
// only fresh rider gets the single pending offer.
func (s *stack) offerFor(t *testing.T, w world, r actor, p geo.Point) (orderID, offerID uuid.UUID) {
	t.Helper()
	s.mustPing(t, r, p)
	id := s.readyOrder(t, w)
	// Only the work due now: with a short test TTL an unbounded drain can run
	// the new offer's own expiry job when a round is slow (Batch 5, D32).
	s.drainDueOnce(t)
	offs := offersOf(t, s, id)
	if len(offs) != 1 || offs[0].RiderID != r.ID || offs[0].State != "PENDING" {
		t.Fatalf("offer for %s: %+v", r.ID, offs)
	}
	return id, offs[0].ID
}

func (s *stack) accept(t testing.TB, r actor, offer uuid.UUID) resp {
	t.Helper()
	st, b, err := s.raw("POST", "/api/riders/"+r.ID.String()+"/offers/"+offer.String()+"/accept", r.Token, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return resp{status: st, body: b}
}

func (s *stack) decline(t testing.TB, r actor, offer uuid.UUID) resp {
	t.Helper()
	st, b, err := s.raw("POST", "/api/riders/"+r.ID.String()+"/offers/"+offer.String()+"/decline", r.Token, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return resp{status: st, body: b}
}

func (s *stack) statusBody(t testing.TB, a actor, id uuid.UUID, body string) resp {
	t.Helper()
	st, b, err := s.raw("POST", "/api/orders/"+id.String()+"/status", a.Token, []byte(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	return resp{status: st, body: b}
}

func routeVersion(t testing.TB, s *stack, rider uuid.UUID) int {
	t.Helper()
	return count(t, s, `SELECT route_version::int FROM riders WHERE actor_id=$1`, rider)
}

// activeStops returns the rider's active plan as "TYPE:order-prefix" in
// position order, plus whether positions are exactly 0..n-1.
func activeStops(t testing.TB, s *stack, rider uuid.UUID) ([]string, bool) {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT type, order_id, position FROM route_stops WHERE rider_id=$1 AND active ORDER BY position`, rider)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	contiguous, i := true, 0
	for rows.Next() {
		var typ string
		var oid uuid.UUID
		var pos int
		if err := rows.Scan(&typ, &oid, &pos); err != nil {
			t.Fatal(err)
		}
		out = append(out, typ+":"+oid.String()[:8])
		if pos != i {
			contiguous = false
		}
		i++
	}
	return out, contiguous
}

func stop(typ string, id uuid.UUID) string { return typ + ":" + id.String()[:8] }

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// P1-11: accept turns the exact pending offer into the assignment on the
// same reserved slot, appends the baseline PICKUP -> DROPOFF stops, writes
// one public event; replays are 200 with no effects; another rider's offer
// is 404; the later expiry job is a no-op.
func TestAcceptAssignsReservedSlotAndBuildsStops(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r, other := s.addRider(t, 2), s.addRider(t, 1)
	id, offer := s.offerFor(t, w, r, east(300))
	_, _, vBefore, _ := orderState(t, s, id)
	rv := routeVersion(t, s, r.ID)

	res := s.accept(t, r, offer)
	if res.status != 200 {
		t.Fatalf("accept: %d %s", res.status, res.body)
	}
	o := decodeOrder(t, res)
	a := assignmentOf(t, res)
	if o.Status != "READY" || a == nil || a.OfferID != offer || a.RiderID != r.ID || !a.Active {
		t.Fatalf("accept body: %s", res.body)
	}
	eq(t, "offer ACCEPTED before its deadline", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND state='ACCEPTED' AND accepted_at < expires_at`, offer), 1)
	eq(t, "claim ASSIGNED on the reserved slot", count(t, s, `SELECT count(*) FROM slot_claims WHERE id=$1 AND offer_id=$2 AND state='ASSIGNED' AND slot_no=1`, a.AssignmentID, offer), 1)
	if got, ok := activeStops(t, s, r.ID); !ok || !sameList(got, []string{stop("PICKUP", id), stop("DROPOFF", id)}) {
		t.Fatalf("stops: %v contiguous=%v", got, ok)
	}
	eq(t, "route_version bumped once", routeVersion(t, s, r.ID), rv+1)
	if _, _, v, _ := orderState(t, s, id); v != vBefore+1 {
		t.Fatalf("assignment must bump the public version once: %d -> %d", vBefore, v)
	}
	eq(t, "public assignment event", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='assignment_confirmed' AND public_version IS NOT NULL`, id), 1)
	exactEmptyOffers(t, s.call(t, "GET", "/api/riders/"+r.ID.String()+"/offers", r.Token, nil))

	// Replay: 200, same assignment, no new event or stop.
	again := s.accept(t, r, offer)
	if again.status != 200 || assignmentOf(t, again).AssignmentID != a.AssignmentID {
		t.Fatalf("replay: %d %s", again.status, again.body)
	}
	eq(t, "replay adds no event", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='assignment_confirmed'`, id), 1)
	eq(t, "replay adds no stop", count(t, s, `SELECT count(*) FROM route_stops WHERE order_id=$1`, id), 2)
	// Another rider cannot accept (or learn about) this offer.
	expect(t, s.accept(t, other, offer), 404, "OFFER_NOT_FOUND")
	expect(t, s.accept(t, r, uuid.New()), 404, "OFFER_NOT_FOUND")
	// The assigned rider can now read the order; the other rider cannot.
	if g := s.call(t, "GET", "/api/orders/"+id.String(), r.Token, nil); g.status != 200 || assignmentOf(t, g).RiderID != r.ID {
		t.Fatalf("assigned rider GET: %d %s", g.status, g.body)
	}
	expect(t, s.call(t, "GET", "/api/orders/"+id.String(), other.Token, nil), 404, "NOT_FOUND")
	// The expiry job, when due, sees ACCEPTED and does nothing.
	if err := s.dispatch.Expire(context.Background(), offer); err != nil {
		t.Fatalf("expire after accept: %v", err)
	}
	eq(t, "still assigned", count(t, s, `SELECT count(*) FROM slot_claims WHERE id=$1 AND state='ASSIGNED'`, a.AssignmentID), 1)

	// A second order for the same capacity-2 rider appends after the first.
	id2, offer2 := s.offerFor(t, w, r, east(300))
	if res := s.accept(t, r, offer2); res.status != 200 {
		t.Fatalf("second accept: %d %s", res.status, res.body)
	}
	if got, ok := activeStops(t, s, r.ID); !ok || !sameList(got, []string{stop("PICKUP", id), stop("DROPOFF", id), stop("PICKUP", id2), stop("DROPOFF", id2)}) {
		t.Fatalf("two-order plan: %v contiguous=%v", got, ok)
	}
	eq(t, "two ASSIGNED claims on distinct slots", count(t, s, `SELECT count(DISTINCT slot_no) FROM slot_claims WHERE rider_id=$1 AND state='ASSIGNED'`, r.ID), 2)
	assertP1Invariants(t, s)
}

// P1-11/P1-12: an accept at or after the DB deadline is 409 OFFER_EXPIRED,
// and the expiry + redispatch it performed is committed (not rolled back
// with the error). The old offer never resurrects; the new one is unaffected.
func TestAcceptAfterDeadlineExpiresAndRedispatches(t *testing.T) {
	s := newStack(t, stackOpts{offerTTL: 700 * time.Millisecond})
	w := newWorld(t, s)
	a, b := s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, b, east(600))
	id, old := s.offerFor(t, w, a, east(200))
	waitUntilDBPast(t, s, old)

	expect(t, s.accept(t, a, old), 409, "OFFER_EXPIRED")
	eq(t, "offer expired by the accept", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND state='EXPIRED'`, old), 1)
	eq(t, "claim released EXPIRED with wake", count(t, s, `SELECT count(*) FROM slot_claims c JOIN wake_events w ON w.claim_id=c.id
		WHERE c.offer_id=$1 AND c.release_reason='EXPIRED'`, old), 1)
	eq(t, "generation 2 job committed", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER' AND expected_generation=2`, id), 1)
	expect(t, s.accept(t, a, old), 409, "OFFER_EXPIRED")

	s.mustPing(t, a, east(200))
	s.mustPing(t, b, east(600))
	s.drainJobs(t)
	offs := offersOf(t, s, id)
	if len(offs) != 2 || offs[1].RiderID != b.ID || offs[1].State != "PENDING" {
		t.Fatalf("redispatch to the untried rider: %+v", offs)
	}
	if res := s.accept(t, b, offs[1].ID); res.status != 200 {
		t.Fatalf("new offer accept: %d %s", res.status, res.body)
	}
	expect(t, s.accept(t, a, old), 409, "OFFER_EXPIRED")
	eq(t, "exactly the new assignment", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND state='ASSIGNED' AND offer_id=$2`, id, offs[1].ID), 1)
	assertP1Invariants(t, s, "D04")
}

// P1-12: decline releases the slot, redispatches on a new generation to an
// untried rider; a repeated decline is a no-op; a declined offer cannot be
// accepted; an accepted offer cannot be declined.
func TestDeclineReleasesAndRedispatches(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	a, b := s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, b, east(600))
	id, off := s.offerFor(t, w, a, east(200))

	res := s.decline(t, a, off)
	var body struct {
		OfferID uuid.UUID `json:"offer_id"`
		State   string    `json:"state"`
	}
	if res.status != 200 || json.Unmarshal(res.body, &body) != nil || body.State != "DECLINED" || body.OfferID != off {
		t.Fatalf("decline: %d %s", res.status, res.body)
	}
	eq(t, "claim released DECLINED", count(t, s, `SELECT count(*) FROM slot_claims WHERE offer_id=$1 AND release_reason='DECLINED'`, off), 1)
	eq(t, "generation advanced", count(t, s, `SELECT count(*) FROM orders WHERE id=$1 AND dispatch_generation=2`, id), 1)
	_, _, v, seq := orderState(t, s, id)
	if r := s.decline(t, a, off); r.status != 200 {
		t.Fatalf("repeated decline: %d %s", r.status, r.body)
	}
	if _, _, v2, seq2 := orderState(t, s, id); v2 != v || seq2 != seq {
		t.Fatal("repeated decline had effects")
	}
	expect(t, s.accept(t, a, off), 409, "OFFER_DECLINED")

	s.mustPing(t, a, east(200))
	s.mustPing(t, b, east(600))
	s.drainJobs(t)
	offs := offersOf(t, s, id)
	if len(offs) != 2 || offs[1].RiderID != b.ID || offs[1].Generation != 2 {
		t.Fatalf("redispatch prefers the untried rider: %+v", offs)
	}
	if r := s.accept(t, b, offs[1].ID); r.status != 200 {
		t.Fatalf("accept: %d %s", r.status, r.body)
	}
	expect(t, s.decline(t, b, offs[1].ID), 409, "OFFER_ALREADY_ACCEPTED")
	expect(t, s.decline(t, a, offs[1].ID), 404, "OFFER_NOT_FOUND")
	eq(t, "decline audit is not public", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='offer_declined' AND public_version IS NULL`, id), 1)
	assertP1Invariants(t, s)
}

// P1-12 regression: three successive offers (expired, declined, accepted).
// Old offers never resurrect; event_seq is contiguous and counts every audit
// event; the public version moves only for customer-visible changes.
func TestThreeSuccessiveOffersSequenceAndVersions(t *testing.T) {
	s := newStack(t, stackOpts{offerTTL: 700 * time.Millisecond})
	w := newWorld(t, s)
	r1, r2, r3 := s.addRider(t, 1), s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, r2, east(400))
	s.mustPing(t, r3, east(800))
	id, o1 := s.offerFor(t, w, r1, east(100))
	_, _, vReady, _ := orderState(t, s, id)

	waitUntilDBPast(t, s, o1)
	for _, p := range []struct {
		a actor
		d float64
	}{{r1, 100}, {r2, 400}, {r3, 800}} {
		s.mustPing(t, p.a, east(p.d))
	}
	s.drainJobs(t) // expires o1, offers r2
	offs := offersOf(t, s, id)
	if len(offs) != 2 || offs[1].RiderID != r2.ID {
		t.Fatalf("second offer: %+v", offs)
	}
	if r := s.decline(t, r2, offs[1].ID); r.status != 200 {
		t.Fatalf("decline: %d %s", r.status, r.body)
	}
	s.drainJobs(t) // offers r3 (untried)
	offs = offersOf(t, s, id)
	if len(offs) != 3 || offs[2].RiderID != r3.ID || offs[2].Generation != 3 {
		t.Fatalf("third offer: %+v", offs)
	}
	if r := s.accept(t, r3, offs[2].ID); r.status != 200 {
		t.Fatalf("accept third: %d %s", r.status, r.body)
	}
	expect(t, s.accept(t, r1, o1), 409, "OFFER_EXPIRED")
	expect(t, s.accept(t, r2, offs[1].ID), 409, "OFFER_DECLINED")

	rows, err := s.pool.Query(context.Background(), `SELECT type, public_version FROM order_events WHERE order_id=$1 AND event_seq > (
		SELECT event_seq FROM order_events WHERE order_id=$1 AND type='status_ready') ORDER BY event_seq`, id)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	var pvs []*int64
	for rows.Next() {
		var typ string
		var pv *int64
		if err := rows.Scan(&typ, &pv); err != nil {
			t.Fatal(err)
		}
		types, pvs = append(types, typ), append(pvs, pv)
	}
	rows.Close()
	want := []string{"offer_created", "offer_expired", "offer_created", "offer_declined", "offer_created", "assignment_confirmed"}
	if !sameList(types, want) {
		t.Fatalf("event sequence after READY: %v want %v", types, want)
	}
	for i, pv := range pvs {
		if (types[i] == "assignment_confirmed") != (pv != nil) {
			t.Fatalf("event %s public_version=%v", types[i], pv)
		}
	}
	if _, _, v, _ := orderState(t, s, id); v != vReady+1 {
		t.Fatalf("three offers + accept must bump the public version once: %d -> %d", vReady, v)
	}
	eq(t, "event_seq contiguous", count(t, s, `SELECT count(*) FROM (SELECT event_seq, row_number() OVER (ORDER BY event_seq) rn FROM order_events WHERE order_id=$1) x WHERE event_seq<>rn`, id), 0)
	assertP1Invariants(t, s, "D04")
}

// P1-13: pickup and delivery act on the exact live assignment; the stop plan
// is rebuilt under the rider lock (out-of-plan pickup allowed, pickup before
// dropoff preserved, positions contiguous); delivery releases the exact claim
// once with its wake event; replays are safe; fences and other riders are
// refused; cancellation removes the stops and ends the assignment.
func TestPickupDeliveryReleaseAndStopPlan(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r, other := s.addRider(t, 2), s.addRider(t, 1)
	idA, offA := s.offerFor(t, w, r, east(300))
	if res := s.accept(t, r, offA); res.status != 200 {
		t.Fatalf("accept A: %d %s", res.status, res.body)
	}
	idB, offB := s.offerFor(t, w, r, east(300))
	resB := s.accept(t, r, offB)
	if resB.status != 200 {
		t.Fatalf("accept B: %d %s", resB.status, resB.body)
	}
	asgB := assignmentOf(t, resB)

	// Fences and ownership.
	expect(t, s.statusBody(t, r, idB, `{"status":"PICKED_UP","offer_id":"`+offA.String()+`"}`), 409, "ASSIGNMENT_ENDED")
	expect(t, s.statusBody(t, r, idB, `{"status":"PICKED_UP","assignment_id":"`+uuid.NewString()+`"}`), 409, "ASSIGNMENT_ENDED")
	expect(t, s.statusBody(t, other, idB, `{"status":"PICKED_UP"}`), 404, "NOT_FOUND")
	expect(t, s.statusBody(t, r, idB, `{"status":"DELIVERED"}`), 409, "ILLEGAL_TRANSITION")

	// Out-of-plan pickup of B with a matching fence.
	rv := routeVersion(t, s, r.ID)
	res := s.statusBody(t, r, idB, `{"status":"PICKED_UP","assignment_id":"`+asgB.AssignmentID.String()+`","offer_id":"`+offB.String()+`"}`)
	if res.status != 200 || decodeOrder(t, res).Status != "PICKED_UP" {
		t.Fatalf("pickup B: %d %s", res.status, res.body)
	}
	if got, ok := activeStops(t, s, r.ID); !ok || !sameList(got, []string{stop("PICKUP", idA), stop("DROPOFF", idA), stop("DROPOFF", idB)}) {
		t.Fatalf("plan after pickup B: %v contiguous=%v", got, ok)
	}
	eq(t, "pickup bumps route_version", routeVersion(t, s, r.ID), rv+1)
	if r2 := s.statusBody(t, r, idB, `{"status":"PICKED_UP"}`); r2.status != 200 {
		t.Fatalf("pickup replay: %d %s", r2.status, r2.body)
	}
	expect(t, s.statusBody(t, w.Restaurant, idB, `{"status":"CANCELLED"}`), 409, "CANCEL_AFTER_PICKUP")

	// Delivery releases the exact claim once.
	if d := s.statusBody(t, r, idB, `{"status":"DELIVERED"}`); d.status != 200 || decodeOrder(t, d).Status != "DELIVERED" {
		t.Fatalf("deliver B: %d %s", d.status, d.body)
	}
	_, _, v, seq := orderState(t, s, idB)
	if d := s.statusBody(t, r, idB, `{"status":"DELIVERED"}`); d.status != 200 {
		t.Fatalf("delivery replay: %d %s", d.status, d.body)
	}
	if _, _, v2, seq2 := orderState(t, s, idB); v2 != v || seq2 != seq {
		t.Fatal("delivery replay had effects")
	}
	eq(t, "claim released DELIVERED once", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND release_reason='DELIVERED' AND id=$2`, idB, asgB.AssignmentID), 1)
	eq(t, "delivery wake event", count(t, s, `SELECT count(*) FROM wake_events WHERE claim_id=$1 AND release_reason='DELIVERED'`, asgB.AssignmentID), 1)
	if got, ok := activeStops(t, s, r.ID); !ok || !sameList(got, []string{stop("PICKUP", idA), stop("DROPOFF", idA)}) {
		t.Fatalf("plan after delivery B: %v contiguous=%v", got, ok)
	}
	// Delivered: the rider still reads it (historical) and an accept replay is 200.
	if g := s.call(t, "GET", "/api/orders/"+idB.String(), r.Token, nil); g.status != 200 || assignmentOf(t, g).Active {
		t.Fatalf("delivered GET: %d %s", g.status, g.body)
	}
	if rep := s.accept(t, r, offB); rep.status != 200 || decodeOrder(t, rep).Status != "DELIVERED" {
		t.Fatalf("accept replay after delivery: %d %s", rep.status, rep.body)
	}

	// Cancelling assigned order A ends the assignment and its stops.
	if c := s.statusBody(t, w.Restaurant, idA, `{"status":"CANCELLED"}`); c.status != 200 || assignmentOf(t, c) != nil {
		t.Fatalf("cancel A: %d %s", c.status, c.body)
	}
	eq(t, "claim released CANCELLED", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND release_reason='CANCELLED'`, idA), 1)
	eq(t, "stops ended CANCELLED", count(t, s, `SELECT count(*) FROM route_stops WHERE order_id=$1 AND NOT active AND end_reason='CANCELLED'`, idA), 2)
	expect(t, s.accept(t, r, offA), 409, "ASSIGNMENT_ENDED")
	expect(t, s.statusBody(t, r, idA, `{"status":"PICKED_UP"}`), 404, "NOT_FOUND")
	eq(t, "offer stays ACCEPTED (immutable history)", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND state='ACCEPTED'`, offA), 1)
	if got, _ := activeStops(t, s, r.ID); len(got) != 0 {
		t.Fatalf("plan must be empty: %v", got)
	}
	eq(t, "rider has no live claim", count(t, s, `SELECT count(*) FROM slot_claims WHERE rider_id=$1 AND state IN ('RESERVED','ASSIGNED')`, r.ID), 0)
	assertP1Invariants(t, s)
}
