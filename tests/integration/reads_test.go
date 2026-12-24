//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/infrastructure/osrm"
)

// Role-scoped read APIs (frontend F2-02, ADR D40) against real PostgreSQL and
// Redis: ownership, redaction, keyset pagination, the rider workspace's slot
// lifecycle, authoritative offer deadlines and the admin summaries.

type listPage struct {
	Orders []struct {
		ID                    uuid.UUID        `json:"id"`
		Status                string           `json:"status"`
		CustomerID            *uuid.UUID       `json:"customer_id"`
		RestaurantName        string           `json:"restaurant_name"`
		Dropoff               *json.RawMessage `json:"dropoff"`
		ItemCount             int              `json:"item_count"`
		PendingOfferExpiresAt *time.Time       `json:"pending_offer_expires_at"`
		Assignment            *struct {
			RiderID uuid.UUID `json:"rider_id"`
			Active  bool      `json:"active"`
		} `json:"assignment"`
	} `json:"orders"`
	NextCursor *string `json:"next_cursor"`
	Limit      int     `json:"limit"`
}

func (s *stack) getJSON(t testing.TB, path, token string, want int, v any) {
	t.Helper()
	st, b, err := s.raw("GET", path, token, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st != want {
		t.Fatalf("GET %s: status %d want %d: %s", path, st, want, b)
	}
	if v != nil {
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("GET %s: %v: %s", path, err, b)
		}
	}
}

func ids(p listPage) map[uuid.UUID]bool {
	m := map[uuid.UUID]bool{}
	for _, o := range p.Orders {
		m[o.ID] = true
	}
	return m
}

func TestReadOrdersRoleScopingRedactionAndPagination(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	var mine []uuid.UUID
	for i := 0; i < 3; i++ {
		r := s.createOrder(t, w.Customer, uuid.NewString(), orderJSON(w.Restaurant.ID, "120.00"))
		mine = append(mine, decodeOrder(t, r).ID)
	}
	other := decodeOrder(t, s.createOrder(t, w.Customer2, uuid.NewString(), orderJSON(w.Restaurant2.ID, "80.00"))).ID

	var p listPage
	s.getJSON(t, "/api/orders", w.Customer.Token, 200, &p)
	if len(p.Orders) != 3 || ids(p)[other] {
		t.Fatalf("customer must see exactly their 3 orders: %+v", ids(p))
	}
	for _, o := range p.Orders {
		if o.CustomerID == nil || *o.CustomerID != w.Customer.ID || o.Dropoff == nil || o.ItemCount != 1 || o.RestaurantName != "Test Kitchen 1" {
			t.Fatalf("customer view: %+v", o)
		}
	}
	s.getJSON(t, "/api/orders", w.Customer2.Token, 200, &p)
	if len(p.Orders) != 1 || !ids(p)[other] {
		t.Fatalf("customer2 must see only their order: %+v", ids(p))
	}
	s.getJSON(t, "/api/orders", w.Restaurant.Token, 200, &p)
	if len(p.Orders) != 3 || ids(p)[other] {
		t.Fatalf("restaurant must see only its own orders: %+v", ids(p))
	}
	for _, o := range p.Orders {
		if o.CustomerID != nil || o.Dropoff != nil {
			t.Fatalf("restaurant must not receive customer id or drop-off: %+v", o)
		}
	}
	s.getJSON(t, "/api/orders", w.Restaurant2.Token, 200, &p)
	if len(p.Orders) != 1 || !ids(p)[other] {
		t.Fatalf("restaurant2 scope: %+v", ids(p))
	}
	// A rider without assignments sees nothing (not even pending offers).
	s.getJSON(t, "/api/orders", w.Rider.Token, 200, &p)
	if len(p.Orders) != 0 {
		t.Fatalf("rider without assignment: %+v", ids(p))
	}
	// Admin sees everything; a cohort filter that matches nothing is empty.
	s.getJSON(t, "/api/orders?limit=100", w.Admin.Token, 200, &p)
	if !ids(p)[other] || !ids(p)[mine[0]] {
		t.Fatal("admin must see every order")
	}
	s.getJSON(t, "/api/orders?cohort="+uuid.NewString(), w.Admin.Token, 200, &p)
	if len(p.Orders) != 0 {
		t.Fatal("unknown cohort must be empty")
	}

	// Keyset pagination: 2 + 1, newest first, no overlap, no gaps.
	seen := map[uuid.UUID]bool{}
	s.getJSON(t, "/api/orders?limit=2", w.Customer.Token, 200, &p)
	if len(p.Orders) != 2 || p.NextCursor == nil {
		t.Fatalf("first page: %d %v", len(p.Orders), p.NextCursor)
	}
	if p.Orders[0].ID != mine[2] || p.Orders[1].ID != mine[1] {
		t.Fatal("newest first")
	}
	for k := range ids(p) {
		seen[k] = true
	}
	c1 := *p.NextCursor

	// The cursor is bound to its caller, role, endpoint and filters (ADR
	// D42): replayed in any other context it is rejected with the standard
	// envelope, before any row is read.
	rejected := func(name, path, token string) {
		t.Helper()
		st, b, err := s.raw("GET", path, token, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var env struct {
			Error struct {
				Code      string `json:"code"`
				RequestID string `json:"request_id"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &env)
		if st != 400 || env.Error.Code != "INVALID_REQUEST" || env.Error.RequestID == "" {
			t.Fatalf("%s: status %d body %s, want 400 INVALID_REQUEST envelope", name, st, b)
		}
	}
	rejected("cross-user", "/api/orders?limit=2&cursor="+c1, w.Customer2.Token)
	rejected("cross-role", "/api/orders?limit=2&cursor="+c1, w.Restaurant.Token)
	rejected("cross-role admin", "/api/orders?limit=2&cursor="+c1, w.Admin.Token)
	rejected("changed filter", "/api/orders?limit=2&active=true&cursor="+c1, w.Customer.Token)
	rejected("changed status", "/api/orders?limit=2&status=PLACED&cursor="+c1, w.Customer.Token)
	rejected("cross-endpoint", "/api/admin/riders?limit=2&cursor="+c1, w.Admin.Token)
	rejected("malformed", "/api/orders?limit=2&cursor=1.AAAA.AAAA", w.Customer.Token)
	rejected("legacy unsigned", "/api/orders?limit=2&cursor=MjAyNi0xMi0yNFQwMDowMDowMFp8MDAwMDAwMDAtMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAw", w.Customer.Token)
	// An admin cursor for one cohort is not valid for another.
	var ap listPage
	s.getJSON(t, "/api/orders?limit=1", w.Admin.Token, 200, &ap)
	if ap.NextCursor == nil {
		t.Fatal("admin first page must have a cursor")
	}
	rejected("cross-cohort", "/api/orders?limit=1&cohort="+uuid.NewString()+"&cursor="+*ap.NextCursor, w.Admin.Token)

	s.getJSON(t, "/api/orders?limit=2&cursor="+c1, w.Customer.Token, 200, &p)
	if len(p.Orders) != 1 || p.NextCursor != nil || seen[p.Orders[0].ID] || p.Orders[0].ID != mine[0] {
		t.Fatalf("second page: %+v", p)
	}

	// Filters and bounds.
	s.getJSON(t, "/api/orders?status=READY", w.Customer.Token, 200, &p)
	if len(p.Orders) != 0 {
		t.Fatal("no READY orders yet")
	}
	s.getJSON(t, "/api/orders?active=false", w.Customer.Token, 200, &p)
	if len(p.Orders) != 0 {
		t.Fatal("no terminal orders yet")
	}
	s.getJSON(t, "/api/orders?limit=101", w.Customer.Token, 400, nil)
	s.getJSON(t, "/api/orders?cohort="+uuid.NewString(), w.Restaurant.Token, 403, nil)
	s.getJSON(t, "/api/orders", "", 401, nil)
}

type overviewJSON struct {
	FreeSlots int `json:"free_slots"`
	Capacity  int `json:"capacity"`
	Presence  struct {
		State    string `json:"state"`
		Position *struct {
			Lat float64 `json:"lat"`
		} `json:"position"`
	} `json:"presence"`
	Session struct {
		DurableEpoch int64 `json:"durable_epoch"`
		SessionAware bool  `json:"session_aware"`
	} `json:"session"`
	Slots []struct {
		SlotNo  int        `json:"slot_no"`
		State   string     `json:"state"`
		OrderID *uuid.UUID `json:"order_id"`
	} `json:"slots"`
	Offers []struct {
		OfferID    uuid.UUID `json:"offer_id"`
		OrderID    uuid.UUID `json:"order_id"`
		ExpiresAt  time.Time `json:"expires_at"`
		ExpiresInS float64   `json:"expires_in_seconds"`
	} `json:"offers"`
	Assignments []struct {
		OrderID uuid.UUID `json:"order_id"`
		Status  string    `json:"status"`
		Plan    struct {
			Planner string `json:"planner"`
			Outcome string `json:"outcome"`
		} `json:"plan"`
	} `json:"assignments"`
	Route struct {
		Version int64 `json:"route_version"`
		Stops   []struct {
			Type    string    `json:"type"`
			OrderID uuid.UUID `json:"order_id"`
		} `json:"stops"`
	} `json:"route"`
}

func slotStates(o overviewJSON) map[string]int {
	m := map[string]int{}
	for _, s := range o.Slots {
		m[s.State]++
	}
	return m
}

func TestRiderOverviewTracksSlotsOffersAssignmentsAndRoute(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	path := "/api/riders/" + r.ID.String() + "/overview"

	var ov overviewJSON
	s.getJSON(t, path, r.Token, 200, &ov)
	if ov.Capacity != 2 || ov.FreeSlots != 2 || slotStates(ov)["FREE"] != 2 || ov.Presence.State != "UNKNOWN" || len(ov.Offers) != 0 {
		t.Fatalf("fresh rider: %+v", ov)
	}

	orderID, offerID := s.offerFor(t, w, r, east(300))
	s.getJSON(t, path, r.Token, 200, &ov)
	if len(ov.Offers) != 1 || ov.Offers[0].OfferID != offerID || ov.Offers[0].OrderID != orderID {
		t.Fatalf("pending offer: %+v", ov.Offers)
	}
	// The deadline is the database's 30 s offer deadline, not a client guess.
	var dbExp time.Time
	if err := s.pool.QueryRow(t.Context(), `SELECT expires_at FROM offers WHERE id=$1`, offerID).Scan(&dbExp); err != nil {
		t.Fatal(err)
	}
	if !ov.Offers[0].ExpiresAt.Equal(dbExp) || ov.Offers[0].ExpiresInS <= 0 || ov.Offers[0].ExpiresInS > 30 {
		t.Fatalf("offer deadline %v (in %.2fs), db %v", ov.Offers[0].ExpiresAt, ov.Offers[0].ExpiresInS, dbExp)
	}
	if slotStates(ov)["RESERVED"] != 1 || ov.FreeSlots != 1 || ov.Presence.State != "ONLINE" || ov.Presence.Position == nil {
		t.Fatalf("reserved slot / presence: %+v", ov)
	}
	// The restaurant sees that an offer is pending; the customer does not.
	var p listPage
	s.getJSON(t, "/api/orders?status=READY", w.Restaurant.Token, 200, &p)
	if len(p.Orders) != 1 || p.Orders[0].PendingOfferExpiresAt == nil || !p.Orders[0].PendingOfferExpiresAt.Equal(dbExp) {
		t.Fatalf("restaurant pending offer: %+v", p.Orders)
	}

	if a := s.accept(t, r, offerID); a.status != 200 {
		t.Fatalf("accept: %d %s", a.status, a.body)
	}
	s.getJSON(t, path, r.Token, 200, &ov)
	if len(ov.Offers) != 0 || len(ov.Assignments) != 1 || ov.Assignments[0].OrderID != orderID || slotStates(ov)["ASSIGNED"] != 1 {
		t.Fatalf("after accept: %+v", ov)
	}
	if ov.Assignments[0].Plan.Planner != "baseline_fifo" || ov.Assignments[0].Plan.Outcome != "BASELINE" {
		t.Fatalf("flags off: baseline FIFO plan expected: %+v", ov.Assignments[0].Plan)
	}
	if len(ov.Route.Stops) != 2 || ov.Route.Stops[0].Type != "PICKUP" || ov.Route.Stops[1].Type != "DROPOFF" || int(ov.Route.Version) != routeVersion(t, s, r.ID) {
		t.Fatalf("route: %+v", ov.Route)
	}
	// Now the rider's order list holds exactly this order; another rider's
	// list and overview stay closed.
	s.getJSON(t, "/api/orders", r.Token, 200, &p)
	if len(p.Orders) != 1 || p.Orders[0].ID != orderID || p.Orders[0].CustomerID != nil || p.Orders[0].Dropoff == nil {
		t.Fatalf("rider list: %+v", p.Orders)
	}
	r2 := s.addRider(t, 1)
	s.getJSON(t, "/api/orders", r2.Token, 200, &p)
	if len(p.Orders) != 0 {
		t.Fatal("another rider must not see this assignment")
	}
	s.getJSON(t, path, r2.Token, 403, nil)

	// Pickup keeps the slot; the pickup stop leaves the plan.
	if st := s.statusBody(t, r, orderID, `{"status":"PICKED_UP"}`); st.status != 200 {
		t.Fatalf("pickup: %d %s", st.status, st.body)
	}
	s.getJSON(t, path, r.Token, 200, &ov)
	if slotStates(ov)["ASSIGNED"] != 1 || ov.FreeSlots != 1 || len(ov.Route.Stops) != 1 || ov.Route.Stops[0].Type != "DROPOFF" || ov.Assignments[0].Status != "PICKED_UP" {
		t.Fatalf("after pickup capacity must be retained: %+v", ov)
	}
	// Delivery releases the slot and empties the plan.
	if st := s.statusBody(t, r, orderID, `{"status":"DELIVERED"}`); st.status != 200 {
		t.Fatalf("deliver: %d %s", st.status, st.body)
	}
	s.getJSON(t, path, r.Token, 200, &ov)
	if ov.FreeSlots != 2 || len(ov.Assignments) != 0 || len(ov.Route.Stops) != 0 {
		t.Fatalf("after delivery: %+v", ov)
	}
	// Delivered history stays readable by the rider (assignment inactive).
	s.getJSON(t, "/api/orders?active=false", r.Token, 200, &p)
	if len(p.Orders) != 1 || p.Orders[0].Status != "DELIVERED" || p.Orders[0].Assignment == nil || p.Orders[0].Assignment.Active {
		t.Fatalf("delivered history: %+v", p.Orders)
	}
	assertP1Invariants(t, s)
}

func TestRiderOverviewShowsExpiredDeadlineAndAcceptIsRefused(t *testing.T) {
	// Short offer lifetime IN-PROCESS only (deployed config is always 30 s).
	s := newStack(t, stackOpts{offerTTL: 1500 * time.Millisecond})
	w := newWorld(t, s)
	r := s.addRider(t, 1)
	_, offerID := s.offerFor(t, w, r, east(200))
	var exp time.Time
	if err := s.pool.QueryRow(t.Context(), `SELECT expires_at FROM offers WHERE id=$1`, offerID).Scan(&exp); err != nil {
		t.Fatal(err)
	}
	// Wait until the database clock is past the deadline (polled on the DB
	// clock, not a fixed sleep), before the expiry job runs.
	for i := 0; ; i++ {
		var past bool
		if err := s.pool.QueryRow(t.Context(), `SELECT clock_timestamp() >= $1`, exp).Scan(&past); err != nil {
			t.Fatal(err)
		}
		if past {
			break
		}
		if i > 100 {
			t.Fatal("deadline never passed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	var ov overviewJSON
	s.getJSON(t, "/api/riders/"+r.ID.String()+"/overview", r.Token, 200, &ov)
	if len(ov.Offers) != 1 || ov.Offers[0].ExpiresInS > 0 {
		t.Fatalf("an offer past its deadline must report expires_in_seconds <= 0: %+v", ov.Offers)
	}
	if a := s.accept(t, r, offerID); a.status != 409 || !json.Valid(a.body) || string(a.body) == "" {
		t.Fatalf("late accept must be refused: %d %s", a.status, a.body)
	} else {
		var env struct{ Error struct{ Code string } }
		_ = json.Unmarshal(a.body, &env)
		if env.Error.Code != "OFFER_EXPIRED" {
			t.Fatalf("late accept code %q", env.Error.Code)
		}
	}
	s.getJSON(t, "/api/riders/"+r.ID.String()+"/overview", r.Token, 200, &ov)
	if len(ov.Offers) != 0 || ov.FreeSlots != 1 {
		t.Fatalf("after the refused accept the slot is free again: %+v", ov)
	}
	// D04 (30 s lifetime) is skipped only because this test shortens the
	// lifetime in-process, as the other expiry tests do.
	assertP1Invariants(t, s, "D04")
}

type routeJSON struct {
	Route struct {
		Version int64 `json:"route_version"`
		Stops   []struct {
			Type string `json:"type"`
		} `json:"stops"`
	} `json:"route"`
	Geometry struct {
		Source      string       `json:"source"`
		Reason      string       `json:"reason"`
		Origin      string       `json:"origin"`
		Coordinates [][2]float64 `json:"coordinates"`
		DistanceM   *float64     `json:"distance_m"`
	} `json:"geometry"`
}

func TestRiderRouteLabelsGeometryHonestly(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	_, offerID := s.offerFor(t, w, r, east(250))
	if a := s.accept(t, r, offerID); a.status != 200 {
		t.Fatalf("accept: %d %s", a.status, a.body)
	}
	var rt routeJSON
	s.getJSON(t, "/api/riders/"+r.ID.String()+"/route", r.Token, 200, &rt)
	if len(rt.Route.Stops) != 2 || rt.Geometry.Source != "none" || rt.Geometry.Reason != "ROUTING_NOT_CONFIGURED" || len(rt.Geometry.Coordinates) != 0 {
		t.Fatalf("without a router no road line may be claimed: %+v", rt)
	}
	s.getJSON(t, "/api/riders/"+r.ID.String()+"/route", w.Admin.Token, 200, &rt)
	s.getJSON(t, "/api/riders/"+r.ID.String()+"/route", w.Customer.Token, 403, nil)
	s.getJSON(t, "/api/riders/"+r.ID.String()+"/route", w.Restaurant.Token, 403, nil)
	s.getJSON(t, "/api/riders/"+uuid.NewString()+"/route", w.Admin.Token, 404, nil)
}

// TestRiderRouteGeometryWithRealOSRM runs against a self-hosted OSRM loaded
// with the synthetic grid around the test restaurant (deploy/osrm).
func TestRiderRouteGeometryWithRealOSRM(t *testing.T) {
	base := os.Getenv("TEST_OSRM_URL")
	if base == "" {
		t.Skip("TEST_OSRM_URL not set: real OSRM engine not exercised")
	}
	s := newStack(t, stackOpts{router: &osrm.Client{BaseURL: base, Timeout: 2 * time.Second}})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	_, offerID := s.offerFor(t, w, r, east(400))
	if a := s.accept(t, r, offerID); a.status != 200 {
		t.Fatalf("accept: %d %s", a.status, a.body)
	}
	var rt routeJSON
	s.getJSON(t, "/api/riders/"+r.ID.String()+"/route", r.Token, 200, &rt)
	if rt.Geometry.Source != "osrm" || rt.Geometry.Origin != "rider_position" || len(rt.Geometry.Coordinates) < 3 || rt.Geometry.DistanceM == nil || *rt.Geometry.DistanceM <= 0 {
		t.Fatalf("real OSRM geometry: %+v", rt.Geometry)
	}
	t.Logf("osrm line: %d points, %.0f m", len(rt.Geometry.Coordinates), *rt.Geometry.DistanceM)
}

func TestAdminRidersAndOverviewAreMeasured(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	orderID, offerID := s.offerFor(t, w, r, east(300))
	if a := s.accept(t, r, offerID); a.status != 200 {
		t.Fatalf("accept: %d %s", a.status, a.body)
	}
	unpaid := decodeOrder(t, s.createOrder(t, w.Customer, uuid.NewString(), orderJSON(w.Restaurant.ID, "50.00"))).ID
	_ = unpaid

	var rp struct {
		Riders []struct {
			RiderID      uuid.UUID   `json:"rider_id"`
			Assigned     int         `json:"assigned_slots"`
			Free         int         `json:"free_slots"`
			ActiveStops  int         `json:"active_stops"`
			ActiveOrders []uuid.UUID `json:"active_order_ids"`
			Presence     struct {
				State string `json:"state"`
			} `json:"presence"`
		} `json:"riders"`
		NextCursor *string `json:"next_cursor"`
	}
	s.getJSON(t, "/api/admin/riders?limit=200", w.Admin.Token, 200, &rp)
	found := false
	for _, x := range rp.Riders {
		if x.RiderID == r.ID {
			found = true
			if x.Assigned != 1 || x.Free != 1 || x.ActiveStops != 2 || len(x.ActiveOrders) != 1 || x.ActiveOrders[0] != orderID || x.Presence.State != "ONLINE" {
				t.Fatalf("rider summary: %+v", x)
			}
		}
	}
	if !found {
		t.Fatal("rider missing from admin list")
	}
	// Pagination is bounded and complete.
	total := len(rp.Riders)
	seen := map[uuid.UUID]bool{}
	path := "/api/admin/riders?limit=1"
	for i := 0; i < total+2; i++ {
		s.getJSON(t, path, w.Admin.Token, 200, &rp)
		for _, x := range rp.Riders {
			if seen[x.RiderID] {
				t.Fatal("rider repeated across pages")
			}
			seen[x.RiderID] = true
		}
		if rp.NextCursor == nil {
			break
		}
		path = "/api/admin/riders?limit=1&cursor=" + *rp.NextCursor
	}
	if len(seen) != total {
		t.Fatalf("paged %d riders, single page had %d", len(seen), total)
	}
	// A riders cursor is bound to its endpoint, cohort and operator.
	s.getJSON(t, "/api/admin/riders?limit=1", w.Admin.Token, 200, &rp)
	if rp.NextCursor != nil {
		for name, path := range map[string]string{
			"riders cursor on /api/orders": "/api/orders?limit=1&cursor=" + *rp.NextCursor,
			"riders cursor, other cohort":  "/api/admin/riders?limit=1&cohort=" + uuid.NewString() + "&cursor=" + *rp.NextCursor,
		} {
			if st, b, _ := s.raw("GET", path, w.Admin.Token, nil, nil); st != 400 || !strings.Contains(string(b), "INVALID_REQUEST") {
				t.Fatalf("%s: %d %s", name, st, b)
			}
		}
	}

	var ov struct {
		Orders struct {
			ActiveByStatus map[string]int `json:"active_by_status"`
			UnpaidPlaced   int            `json:"unpaid_placed"`
			Created        int            `json:"created_in_window"`
		} `json:"orders"`
		Dispatch struct {
			Assignments int      `json:"assignments_in_window"`
			P50         *float64 `json:"ready_to_assignment_p50_seconds"`
		} `json:"dispatch"`
		Riders struct {
			SlotsAssigned    int            `json:"slots_assigned"`
			Presence         map[string]int `json:"presence"`
			PresenceMeasured bool           `json:"presence_measured"`
		} `json:"riders"`
		Delay *struct {
			Classified int `json:"orders_classified"`
		} `json:"delay"`
		Features map[string]any `json:"features"`
	}
	s.getJSON(t, "/api/admin/overview?window=15m", w.Admin.Token, 200, &ov)
	if ov.Orders.ActiveByStatus["READY"] != 1 || ov.Orders.UnpaidPlaced != 1 || ov.Orders.Created != 2 {
		t.Fatalf("orders: %+v", ov.Orders)
	}
	if ov.Dispatch.Assignments != 1 || ov.Dispatch.P50 == nil || *ov.Dispatch.P50 < 0 {
		t.Fatalf("dispatch latency must be measured from ready_at to assigned_at: %+v", ov.Dispatch)
	}
	if ov.Riders.SlotsAssigned < 1 || !ov.Riders.PresenceMeasured || ov.Riders.Presence["ONLINE"] < 1 {
		t.Fatalf("riders: %+v", ov.Riders)
	}
	if ov.Delay == nil || ov.Delay.Classified < 2 {
		t.Fatalf("delay classification: %+v", ov.Delay)
	}
	if ov.Features["eval_mode"] != false {
		t.Fatalf("features: %v", ov.Features)
	}
	var empty struct {
		Orders struct {
			Created int `json:"created_in_window"`
		} `json:"orders"`
	}
	s.getJSON(t, "/api/admin/overview?cohort="+uuid.NewString(), w.Admin.Token, 200, &empty)
	if empty.Orders.Created != 0 {
		t.Fatal("cohort filter must isolate")
	}
	s.getJSON(t, "/api/admin/overview?window=1y", w.Admin.Token, 400, nil)
	s.getJSON(t, "/api/admin/overview", w.Restaurant.Token, 403, nil)
	s.getJSON(t, "/api/admin/riders", r.Token, 403, nil)

	var m struct {
		Process struct {
			Source string `json:"source"`
		} `json:"process"`
		Prometheus struct {
			Configured bool `json:"configured"`
		} `json:"prometheus"`
	}
	s.getJSON(t, "/api/admin/metrics", w.Admin.Token, 200, &m)
	if m.Process.Source != "api_process" || m.Prometheus.Configured {
		t.Fatalf("metrics: %+v", m)
	}
}

// Evaluator cohorts stay isolated in the read APIs: one cohort's restaurant
// never sees another cohort's orders, and the admin cohort filter separates
// them (orders by restaurant cohort, riders by rider cohort).
func TestReadAPIsRespectEvalCohorts(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	adm := newWorld(t, s).Admin
	a := s.cohort(t, 2, pickup)
	b := s.cohort(t, 3, pickup)
	cohortA, cohortB := cohortOf(t, s, a.restaurant.ID), cohortOf(t, s, b.restaurant.ID)
	o := decodeOrder(t, s.callH(t, "POST", "/api/orders", a.customer.Token,
		`{"restaurant_id":"`+a.restaurant.ID.String()+`","total":99.00}`, map[string]string{"Idempotency-Key": uuid.NewString()})).ID

	var p listPage
	s.getJSON(t, "/api/orders", b.restaurant.Token, 200, &p)
	if len(p.Orders) != 0 {
		t.Fatal("cohort B restaurant sees cohort A orders")
	}
	s.getJSON(t, "/api/orders", a.restaurant.Token, 200, &p)
	if len(p.Orders) != 1 || p.Orders[0].ID != o {
		t.Fatalf("cohort A restaurant: %+v", ids(p))
	}
	s.getJSON(t, "/api/orders?cohort="+cohortA.String(), adm.Token, 200, &p)
	if len(p.Orders) != 1 || p.Orders[0].ID != o {
		t.Fatalf("admin cohort A filter: %+v", ids(p))
	}
	s.getJSON(t, "/api/orders?cohort="+cohortB.String(), adm.Token, 200, &p)
	if len(p.Orders) != 0 {
		t.Fatal("admin cohort B filter must not include A's order")
	}
	var rp struct {
		Riders []struct {
			CohortID *uuid.UUID `json:"cohort_id"`
			Presence struct {
				SeedOnly bool `json:"seed_only"`
			} `json:"presence"`
		} `json:"riders"`
	}
	s.getJSON(t, "/api/admin/riders?cohort="+cohortB.String(), adm.Token, 200, &rp)
	if len(rp.Riders) != 3 {
		t.Fatalf("cohort B riders: %d", len(rp.Riders))
	}
	for _, x := range rp.Riders {
		if x.CohortID == nil || *x.CohortID != cohortB {
			t.Fatal("rider from another cohort leaked")
		}
		if !x.Presence.SeedOnly {
			t.Fatal("eval seed positions must be labelled seed_only until the rider pings")
		}
	}
}
