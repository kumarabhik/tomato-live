//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/batching"
	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/batch"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/infrastructure/postgres"
	"tomatolive/internal/infrastructure/vroom"
)

// Optional route-aware batching (P5, ADR D38) against real PostgreSQL and
// Redis. All orders come from the fixture restaurant; dropoffs vary.

func north(d float64) geo.Point { return geo.Destination(pickup, 0, d) }

func (s *stack) batchPolicy(engine batching.Engine) *dispatch.BatchPolicy {
	return &dispatch.BatchPolicy{Reader: &postgres.DispatchStore{Pool: s.pool},
		Planner: &batching.Policy{Params: batch.DefaultParams(), RoadFactor: testETA.RoadFactor, SpeedMPS: testETA.SpeedMPS,
			Engine: engine, SolveTimeout: time.Second},
		PickupDwell: testETA.PickupDwell, DropoffDwell: testETA.DropoffDwell}
}

// readyOrderTo creates, pays and readies an order with the given dropoff.
func (s *stack) readyOrderTo(t testing.TB, w world, dropoff geo.Point) uuid.UUID {
	t.Helper()
	body := fmt.Sprintf(`{"restaurant_id":"%s","total":499.00,"dropoff":{"lat":%v,"lng":%v},"items":[{"name":"Meal","quantity":1,"price":499.00}]}`,
		w.Restaurant.ID, dropoff.Lat, dropoff.Lng)
	st, b, err := s.raw("POST", "/api/orders", w.Customer.Token, []byte(body), map[string]string{"Idempotency-Key": uuid.NewString()})
	if err != nil || st != 201 {
		t.Fatalf("create: %d %s %v", st, b, err)
	}
	var o struct{ ID uuid.UUID }
	_ = json.Unmarshal(b, &o)
	pay := paymentBody("evt_"+uuid.NewString(), o.ID, "499.00")
	if st, b, err := s.raw("POST", "/api/payments/webhook", "", pay, s.signedHeader(pay)); err != nil || st != 200 {
		t.Fatalf("pay: %d %s %v", st, b, err)
	}
	for _, target := range []string{"ACCEPTED", "READY"} {
		if st, b, err := s.raw("POST", "/api/orders/"+o.ID.String()+"/status", w.Restaurant.Token, []byte(`{"status":"`+target+`"}`), nil); err != nil || st != 200 {
			t.Fatalf("%s: %d %s %v", target, st, b, err)
		}
	}
	return o.ID
}

// loadedRider gives rider r (already pinged) an accepted order to dropoff a.
func (s *stack) loadedRider(t *testing.T, w world, r actor, a geo.Point) uuid.UUID {
	t.Helper()
	id := s.readyOrderTo(t, w, a)
	s.drainDueOnce(t)
	o := offersOf(t, s, id)
	if len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("first order offers %+v (want rider %s)", o, r.ID)
	}
	if rr := s.accept(t, r, o[0].ID); rr.status != 200 {
		t.Fatalf("accept first: %d %s", rr.status, rr.body)
	}
	return id
}

func lastOfferEvidence(t *testing.T, s *stack, orderID uuid.UUID) map[string]any {
	t.Helper()
	var ev map[string]any
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM order_events WHERE order_id=$1 AND type='offer_created' ORDER BY event_seq DESC LIMIT 1`, orderID).Scan(&ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

type stopRow struct {
	Order    uuid.UUID
	Kind     string
	Position int
}

func riderStops(t *testing.T, s *stack, rider uuid.UUID) []stopRow {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT order_id, type, position FROM route_stops WHERE rider_id=$1 AND active ORDER BY position`, rider)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []stopRow
	for rows.Next() {
		var r stopRow
		if err := rows.Scan(&r.Order, &r.Kind, &r.Position); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func pos(stops []stopRow, id uuid.UUID, kind string) int {
	for _, s := range stops {
		if s.Order == id && s.Kind == kind {
			return s.Position
		}
	}
	return -1
}

func routeVer(t *testing.T, s *stack, rider uuid.UUID) int64 {
	t.Helper()
	var v int64
	if err := s.pool.QueryRow(context.Background(), `SELECT route_version FROM riders WHERE actor_id=$1`, rider).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func proposalOutcome(t *testing.T, s *stack, offerID uuid.UUID) string {
	t.Helper()
	var out *string
	if err := s.pool.QueryRow(context.Background(), `SELECT outcome FROM route_proposals WHERE offer_id=$1`, offerID).Scan(&out); err != nil {
		t.Fatalf("proposal for offer %s: %v", offerID, err)
	}
	if out == nil {
		return ""
	}
	return *out
}

// compatibleSetup: rider R (100 m, capacity 2) accepted order A to 3 km north;
// free rider F is NEARER (50 m); order B from the same restaurant to 3.1 km
// almost north is dispatched. Strict nearest would pick F; route-aware
// batching picks R. Returns R, F, A, B and B's offer.
func compatibleSetup(t *testing.T, s *stack) (w world, r, f actor, a, b uuid.UUID, offer offerRow) {
	t.Helper()
	w = newWorld(t, s)
	r = s.addRider(t, 2)
	s.mustPing(t, r, east(100))
	a = s.loadedRider(t, w, r, north(3000))
	f = s.addRider(t, 2)
	s.mustPing(t, f, east(50))
	s.mustPing(t, r, east(100)) // keep R's fix fresh
	b = s.readyOrderTo(t, w, geo.Destination(pickup, 5, 3100))
	s.drainDueOnce(t)
	o := offersOf(t, s, b)
	if len(o) != 1 {
		t.Fatalf("B offers %+v", o)
	}
	return w, r, f, a, b, o[0]
}

// Flag off: the second order goes to the nearest rider exactly as before; no
// batching evidence and no proposal rows (baseline unchanged).
func TestBatchingOffKeepsBaseline(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(500))
	s.loadedRider(t, w, r, north(3000))
	f := s.addRider(t, 2)
	s.mustPing(t, f, east(100))
	b := s.readyOrderTo(t, w, geo.Destination(pickup, 5, 3100))
	s.drainDueOnce(t)
	o := offersOf(t, s, b)
	if len(o) != 1 || o[0].RiderID != f.ID {
		t.Fatalf("baseline must offer the nearest rider %s, got %+v", f.ID, o)
	}
	if _, ok := lastOfferEvidence(t, s, b)["batch"]; ok {
		t.Fatal("batch evidence with the flag off")
	}
	eq(t, "route_proposals with flag off", count(t, s, `SELECT count(*) FROM route_proposals WHERE order_id=$1`, b), 0)
	assertP1Invariants(t, s)
}

// Two compatible orders are batched on the loaded rider, the proposed plan is
// applied atomically with the assignment, A's live ETA reflects the new stop
// and B's tracking view exposes nothing of A.
func TestBatchingCompatibleOrdersShareRoute(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	w, r, _, a, b, offer := compatibleSetup(t, s)
	if offer.RiderID != r.ID {
		t.Fatalf("batching should offer B to the loaded rider on the same route, got %s", offer.RiderID)
	}
	ev := lastOfferEvidence(t, s, b)
	bev, _ := ev["batch"].(map[string]any)
	if bev == nil || bev["policy"] != "batching" || bev["result"] != "reordered" {
		t.Fatalf("batch evidence %v", ev["batch"])
	}
	rider, _ := bev["rider"].(map[string]any)
	if rider["engine"] != "exact" || rider["matrix"] != "heuristic" {
		t.Fatalf("rider evidence %v", rider)
	}
	raw, _ := json.Marshal(ev)
	if strings.Contains(string(raw), a.String()) {
		t.Fatal("B's offer evidence names A's order")
	}
	cust := orders.Principal{ID: w.Customer.ID, Role: order.RoleCustomer}
	before, err := s.tracking.Snapshot(context.Background(), cust, a)
	if err != nil || before.ETA.StopsBefore != 0 {
		t.Fatalf("A before batching: stops_before=%d err=%v", before.ETA.StopsBefore, err)
	}
	v0 := routeVer(t, s, r.ID)
	if rr := s.accept(t, r, offer.ID); rr.status != 200 {
		t.Fatalf("accept B: %d %s", rr.status, rr.body)
	}
	if got := proposalOutcome(t, s, offer.ID); got != "APPLIED" {
		t.Fatalf("proposal outcome %q", got)
	}
	if v := routeVer(t, s, r.ID); v != v0+1 {
		t.Fatalf("route_version %d -> %d, want exactly one bump", v0, v)
	}
	st := riderStops(t, s, r.ID)
	if len(st) != 4 {
		t.Fatalf("stops %+v", st)
	}
	if !(pos(st, a, "PICKUP") < pos(st, a, "DROPOFF") && pos(st, b, "PICKUP") < pos(st, b, "DROPOFF") &&
		pos(st, b, "PICKUP") < pos(st, a, "DROPOFF")) {
		t.Fatalf("expected both pickups before the dropoffs: %+v", st)
	}
	var decided map[string]any
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM order_events WHERE order_id=$1 AND type='route_plan_decided'`, b).Scan(&decided); err != nil {
		t.Fatal(err)
	}
	if decided["outcome"] != "APPLIED" {
		t.Fatalf("route_plan_decided %v", decided)
	}
	if n := count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='route_plan_decided' AND public_version IS NOT NULL`, b); n != 0 {
		t.Fatal("route plan audit event must not be public")
	}
	after, err := s.tracking.Snapshot(context.Background(), cust, a)
	if err != nil || after.ETA.StopsBefore != 1 || after.ETA.ETASeconds == nil {
		t.Fatalf("A after batching: stops_before=%d eta=%v err=%v (want 1 stop before A's dropoff)", after.ETA.StopsBefore, after.ETA.ETASeconds, err)
	}
	sb, err := s.tracking.Snapshot(context.Background(), cust, b)
	if err != nil {
		t.Fatal(err)
	}
	sraw, _ := json.Marshal(sb)
	if strings.Contains(string(sraw), a.String()) || strings.Contains(string(sraw), fmt.Sprintf("%.4f", north(3000).Lat)) {
		t.Fatalf("B's snapshot leaks A: %s", sraw)
	}
	assertP1Invariants(t, s)
}

// An order in the opposite direction is not batched onto the loaded rider:
// the free rider gets it and the rejection is recorded.
func TestBatchingRejectsExcessiveDetour(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(100))
	s.loadedRider(t, w, r, north(3000))
	f := s.addRider(t, 2)
	s.mustPing(t, f, east(600))
	s.mustPing(t, r, east(100))
	b := s.readyOrderTo(t, w, geo.Destination(pickup, 180, 3000))
	s.drainDueOnce(t)
	o := offersOf(t, s, b)
	if len(o) != 1 || o[0].RiderID != f.ID {
		t.Fatalf("opposite-direction order must go to the free rider %s, got %+v", f.ID, o)
	}
	bev, _ := lastOfferEvidence(t, s, b)["batch"].(map[string]any)
	if bev == nil || bev["rejected"] != float64(1) {
		t.Fatalf("expected 1 rejected rider in evidence, got %v", bev)
	}
	assertP1Invariants(t, s)
}

// With only the loaded rider available, an incompatible order waits (no
// excessive detour) until the age guard; then strict nearest + FIFO applies,
// so the order is never starved.
func TestBatchingAgeGuardPreventsStarvation(t *testing.T) {
	s := newStack(t, stackOpts{})
	pol := s.batchPolicy(nil)
	s.dispatch.Batching = pol
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(100))
	a := s.loadedRider(t, w, r, north(3000))
	s.mustPing(t, r, east(100))
	b := s.readyOrderTo(t, w, geo.Destination(pickup, 180, 3000))
	s.drainDueOnce(t)
	if o := offersOf(t, s, b); len(o) != 0 {
		t.Fatalf("within the age guard the incompatible order must wait, got %+v", o)
	}
	var reason string
	if err := s.pool.QueryRow(context.Background(), `SELECT coalesce(last_error,'') FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER' ORDER BY created_at DESC LIMIT 1`, b).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reason, "ROUTE_INFEASIBLE=1") {
		t.Fatalf("deferral reason %q should record the route rejection", reason)
	}
	pol.Now = func() time.Time { return time.Now().Add(2 * time.Minute) } // order older than the 90 s guard
	if _, err := s.pool.Exec(context.Background(), `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE order_id=$1 AND state='QUEUED'`, b); err != nil {
		t.Fatal(err)
	}
	s.mustPing(t, r, east(100))
	s.drainDueOnce(t)
	o := offersOf(t, s, b)
	if len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("after the age guard the nearest rider must get it, got %+v", o)
	}
	eq(t, "no proposal under the age guard", count(t, s, `SELECT count(*) FROM route_proposals WHERE order_id=$1`, b), 0)
	if rr := s.accept(t, r, o[0].ID); rr.status != 200 {
		t.Fatalf("accept: %d %s", rr.status, rr.body)
	}
	st := riderStops(t, s, r.ID)
	if pos(st, b, "PICKUP") < pos(st, a, "DROPOFF") {
		t.Fatalf("age-guarded order must use the FIFO plan: %+v", st)
	}
	assertP1Invariants(t, s)
}

// A capacity-2 rider holding two orders never gets a third.
func TestBatchingThirdOrderCannotExceedCapacity(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	_, r, _, _, b, offer := compatibleSetup(t, s)
	if rr := s.accept(t, r, offer.ID); rr.status != 200 || offer.RiderID != r.ID {
		t.Fatalf("setup accept: %d %s", rr.status, rr.body)
	}
	w := newWorld(t, s)
	s.mustPing(t, r, east(100))
	c := s.readyOrderTo(t, w, geo.Destination(pickup, 3, 3050))
	s.drainDueOnce(t)
	for _, o := range offersOf(t, s, c) {
		if o.RiderID == r.ID {
			t.Fatal("third order offered to a full capacity-2 rider")
		}
	}
	eq(t, "live claims of R", count(t, s, `SELECT count(*) FROM slot_claims WHERE rider_id=$1 AND state IN ('RESERVED','ASSIGNED')`, r.ID), 2)
	_ = b
	assertP1Invariants(t, s)
}

// A route change between the offer and the accept (A picked up) makes the
// proposal stale: the accept succeeds with the baseline FIFO plan, the
// completed pickup stays completed and nothing is reordered.
func TestBatchingStaleProposalAtAcceptUsesFIFO(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	w, r, _, a, b, offer := compatibleSetup(t, s)
	if offer.RiderID != r.ID {
		t.Fatalf("setup: B offered to %s", offer.RiderID)
	}
	if rr := s.statusBody(t, r, a, `{"status":"PICKED_UP"}`); rr.status != 200 {
		t.Fatalf("pickup A: %d %s", rr.status, rr.body)
	}
	if rr := s.accept(t, r, offer.ID); rr.status != 200 {
		t.Fatalf("accept B: %d %s", rr.status, rr.body)
	}
	if got := proposalOutcome(t, s, offer.ID); got != "STALE_FIFO" {
		t.Fatalf("outcome %q, want STALE_FIFO", got)
	}
	st := riderStops(t, s, r.ID)
	if len(st) != 3 || pos(st, a, "PICKUP") != -1 || pos(st, a, "DROPOFF") != 0 || pos(st, b, "PICKUP") != 1 || pos(st, b, "DROPOFF") != 2 {
		t.Fatalf("FIFO after stale proposal: %+v", st)
	}
	eq(t, "A's completed pickup is still completed", count(t, s, `SELECT count(*) FROM route_stops WHERE order_id=$1 AND type='PICKUP' AND NOT active AND end_reason='COMPLETED'`, a), 1)
	_ = w
	assertP1Invariants(t, s)
}

// Cancellation of the existing order between offer and accept: stale, FIFO,
// and the cancelled order keeps no stop.
func TestBatchingCancelBeforeAcceptUsesFIFO(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	w, r, _, a, b, offer := compatibleSetup(t, s)
	if rr := s.statusBody(t, w.Customer, a, `{"status":"CANCELLED"}`); rr.status != 200 {
		t.Fatalf("cancel A: %d %s", rr.status, rr.body)
	}
	if rr := s.accept(t, r, offer.ID); rr.status != 200 {
		t.Fatalf("accept B: %d %s", rr.status, rr.body)
	}
	if got := proposalOutcome(t, s, offer.ID); got != "STALE_FIFO" {
		t.Fatalf("outcome %q", got)
	}
	st := riderStops(t, s, r.ID)
	if len(st) != 2 || pos(st, b, "PICKUP") != 0 || pos(st, b, "DROPOFF") != 1 {
		t.Fatalf("stops %+v", st)
	}
	assertP1Invariants(t, s)
}

// A proposal planned on an older route_version is refused by the reservation
// transaction itself (no offer, no proposal), and accepted on the current one.
func TestBatchingStaleProposalAtReserveIsRefused(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(100))
	s.loadedRider(t, w, r, north(3000))
	b := s.readyOrderTo(t, w, geo.Destination(pickup, 5, 3100))
	var gen int64
	if err := s.pool.QueryRow(context.Background(), `SELECT dispatch_generation FROM orders WHERE id=$1`, b).Scan(&gen); err != nil {
		t.Fatal(err)
	}
	v := routeVer(t, s, r.ID)
	prop := &dispatch.Proposal{BaseRouteVersion: v - 1, Engine: "exact", Stops: []dispatch.ProposalStop{}}
	res, err := s.dstore.Reserve(context.Background(), dispatch.ReserveInput{OrderID: b, Generation: gen, RiderID: r.ID, TTL: 30 * time.Second, Proposal: prop})
	if err != nil || res.Outcome != dispatch.Unavailable || res.Reason != "ROUTE_CHANGED" {
		t.Fatalf("stale proposal: outcome=%v reason=%s err=%v", res.Outcome, res.Reason, err)
	}
	eq(t, "offers after stale reserve", len(offersOf(t, s, b)), 0)
	prop.BaseRouteVersion = v
	res, err = s.dstore.Reserve(context.Background(), dispatch.ReserveInput{OrderID: b, Generation: gen, RiderID: r.ID, TTL: 30 * time.Second, Proposal: prop})
	if err != nil || res.Outcome != dispatch.Reserved {
		t.Fatalf("current proposal: %+v %v", res, err)
	}
	eq(t, "proposal stored", count(t, s, `SELECT count(*) FROM route_proposals WHERE offer_id=$1 AND outcome IS NULL`, res.OfferID), 1)
	// An invalid stored sequence (no stops) is never applied: FIFO.
	if rr := s.accept(t, r, res.OfferID); rr.status != 200 {
		t.Fatalf("accept: %d %s", rr.status, rr.body)
	}
	if got := proposalOutcome(t, s, res.OfferID); got != "INVALID_FIFO" {
		t.Fatalf("outcome %q", got)
	}
	assertP1Invariants(t, s)
}

// Accept of the batched offer races the pickup of the existing order. Lock
// order serializes them; either the plan is applied and then the pickup stop
// ends, or the pickup wins and the accept falls back to FIFO. Invariants hold
// in every interleaving.
func TestBatchingAcceptRacesPickup(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	outcomes := map[string]int{}
	for i := 0; i < 6; i++ {
		_, r, f, a, _, offer := compatibleSetup(t, s)
		if offer.RiderID != r.ID {
			t.Fatalf("round %d: B offered to %s", i, offer.RiderID)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var acc, pick resp
		wg.Add(2)
		go func() { defer wg.Done(); <-start; acc = s.accept(t, r, offer.ID) }()
		go func() { defer wg.Done(); <-start; pick = s.statusBody(t, r, a, `{"status":"PICKED_UP"}`) }()
		close(start)
		wg.Wait()
		if acc.status != 200 || pick.status != 200 {
			t.Fatalf("round %d: accept %d %s pickup %d %s", i, acc.status, acc.body, pick.status, pick.body)
		}
		outcomes[proposalOutcome(t, s, offer.ID)]++
		assertP1Invariants(t, s)
		st := riderStops(t, s, r.ID)
		if len(st) != 3 || pos(st, a, "PICKUP") != -1 {
			t.Fatalf("round %d: stops %+v", i, st)
		}
		// Finish both orders so the next round starts with free riders.
		for _, o := range []uuid.UUID{a, offer.OrderID} {
			if o != a {
				if rr := s.statusBody(t, r, o, `{"status":"PICKED_UP"}`); rr.status != 200 {
					t.Fatalf("pickup B: %d %s", rr.status, rr.body)
				}
			}
			if rr := s.statusBody(t, r, o, `{"status":"DELIVERED"}`); rr.status != 200 {
				t.Fatalf("deliver: %d %s", rr.status, rr.body)
			}
		}
		assertP1Invariants(t, s)
		// Retire this round's riders so the next round starts clean.
		if _, err := s.pool.Exec(context.Background(), `UPDATE riders SET service_enabled=false WHERE actor_id = ANY($1)`, []uuid.UUID{r.ID, f.ID}); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("accept vs pickup outcomes: %v", outcomes)
	if outcomes["APPLIED"]+outcomes["STALE_FIFO"] != 6 {
		t.Fatalf("unexpected outcomes %v", outcomes)
	}
}

// VROOM unreachable: dispatch still batches with the exact planner and the
// fallback is recorded. With TEST_VROOM_URL the real solver is used.
func TestBatchingSolverUnavailableFallsBack(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(&vroom.Client{BaseURL: "http://127.0.0.1:1"})
	_, r, _, _, b, offer := compatibleSetup(t, s)
	if offer.RiderID != r.ID {
		t.Fatalf("fallback planner should still batch; offered %s", offer.RiderID)
	}
	bev, _ := lastOfferEvidence(t, s, b)["batch"].(map[string]any)
	rider, _ := bev["rider"].(map[string]any)
	if rider["engine"] != "exact" || rider["fallback"] != "error" {
		t.Fatalf("rider evidence %v", rider)
	}
	if rr := s.accept(t, r, offer.ID); rr.status != 200 || proposalOutcome(t, s, offer.ID) != "APPLIED" {
		t.Fatalf("accept: %d %s", rr.status, rr.body)
	}
	assertP1Invariants(t, s)
}

func TestBatchingWithRealVROOM(t *testing.T) {
	url := os.Getenv("TEST_VROOM_URL")
	if url == "" {
		t.Skip("TEST_VROOM_URL not set: real VROOM solver not exercised")
	}
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(&vroom.Client{BaseURL: url})
	_, r, _, a, b, offer := compatibleSetup(t, s)
	if offer.RiderID != r.ID {
		t.Fatalf("offered %s", offer.RiderID)
	}
	bev, _ := lastOfferEvidence(t, s, b)["batch"].(map[string]any)
	rider, _ := bev["rider"].(map[string]any)
	if rider["engine"] != "vroom" {
		t.Fatalf("rider evidence %v", rider)
	}
	if rr := s.accept(t, r, offer.ID); rr.status != 200 || proposalOutcome(t, s, offer.ID) != "APPLIED" {
		t.Fatalf("accept: %d %s", rr.status, rr.body)
	}
	st := riderStops(t, s, r.ID)
	if pos(st, b, "PICKUP") > pos(st, a, "DROPOFF") {
		t.Fatalf("VROOM plan should interleave: %+v", st)
	}
	assertP1Invariants(t, s)
}

// Duplicate execution of the same dispatch job (5 concurrent runs) creates
// one offer and at most one proposal.
func TestBatchingDuplicateDispatchJobs(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(100))
	s.loadedRider(t, w, r, north(3000))
	s.mustPing(t, r, east(100))
	b := s.readyOrderTo(t, w, geo.Destination(pickup, 5, 3100))
	var gen int64
	if err := s.pool.QueryRow(context.Background(), `SELECT dispatch_generation FROM orders WHERE id=$1`, b).Scan(&gen); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = s.dispatch.Dispatch(context.Background(), b, gen)
		}()
	}
	close(start)
	wg.Wait()
	eq(t, "offers", len(offersOf(t, s, b)), 1)
	eq(t, "proposals", count(t, s, `SELECT count(*) FROM route_proposals WHERE order_id=$1`, b), 1)
	assertP1Invariants(t, s)
}

// A's open SSE stream receives an eta_update showing B's stop before A's
// dropoff after the batched accept (within the reconcile interval), and no
// event of A's stream carries B's identity or B's coordinates.
func TestBatchingSSEReflectsRouteChange(t *testing.T) {
	s := newStack(t, stackOpts{})
	s.dispatch.Batching = s.batchPolicy(nil)
	w, r, _, a, b, offer := compatibleSetup(t, s)
	if offer.RiderID != r.ID {
		t.Fatalf("setup: offered %s", offer.RiderID)
	}
	c := s.openTrack(t, w.Customer.Token, a, "")
	first := decode(t, c.next(t, "eta_update", 5*time.Second))
	if first["stops_before"] != float64(0) {
		t.Fatalf("before batching: %v", first)
	}
	if rr := s.accept(t, r, offer.ID); rr.status != 200 {
		t.Fatalf("accept B: %d %s", rr.status, rr.body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		e := decode(t, c.next(t, "eta_update", time.Until(deadline)))
		if e["stops_before"] == float64(1) {
			break
		}
	}
	for _, e := range c.quiet(600 * time.Millisecond) {
		if strings.Contains(e.Data, b.String()) || strings.Contains(e.Data, fmt.Sprintf("%.5f", geo.Destination(pickup, 5, 3100).Lat)) {
			t.Fatalf("A's stream leaks B: %s %s", e.Event, e.Data)
		}
	}
	assertP1Invariants(t, s)
}

// A stored proposal whose stop set no longer matches the rider's active stops
// exactly (a stop missing, a stop of another order, a duplicated stop, or a
// dropoff before its pickup) is never applied, even at the right
// route_version: accept falls back to FIFO and records INVALID_FIFO.
func TestBatchingMalformedProposalAtAcceptUsesFIFO(t *testing.T) {
	for name, tamper := range map[string]string{
		"missing stop":    `sequence - 0`,
		"foreign order":   `jsonb_set(sequence, '{0,order_id}', to_jsonb(gen_random_uuid()::text))`,
		"duplicated stop": `jsonb_set(sequence, '{1}', sequence->0)`,
		"dropoff first":   `(SELECT jsonb_agg(e ORDER BY (e->>'kind') ASC, ord) FROM jsonb_array_elements(sequence) WITH ORDINALITY AS x(e, ord))`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newStack(t, stackOpts{})
			s.dispatch.Batching = s.batchPolicy(nil)
			_, r, _, a, b, offer := compatibleSetup(t, s)
			if offer.RiderID != r.ID {
				t.Fatalf("setup: B offered to %s", offer.RiderID)
			}
			tag, err := s.pool.Exec(context.Background(), `UPDATE route_proposals SET sequence = `+tamper+` WHERE offer_id=$1`, offer.ID)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatalf("tamper: %v %v", err, tag)
			}
			if rr := s.accept(t, r, offer.ID); rr.status != 200 {
				t.Fatalf("accept B: %d %s", rr.status, rr.body)
			}
			if got := proposalOutcome(t, s, offer.ID); got != "INVALID_FIFO" {
				t.Fatalf("outcome %q, want INVALID_FIFO", got)
			}
			st := riderStops(t, s, r.ID)
			if len(st) != 4 || pos(st, a, "PICKUP") != 0 || pos(st, a, "DROPOFF") != 1 || pos(st, b, "PICKUP") != 2 || pos(st, b, "DROPOFF") != 3 {
				t.Fatalf("FIFO after malformed proposal: %+v", st)
			}
			assertP1Invariants(t, s)
		})
	}
}
