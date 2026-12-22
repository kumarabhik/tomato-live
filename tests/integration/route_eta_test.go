//go:build integration

package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/infrastructure/osrm"
)

// P2-01/P2-02: a capacity-2 rider holds two orders. The second order's ETA
// runs through the stops planned before its dropoff; cancelling the first
// removes its stops (route_version advances) and the second order's ETA
// drops. Pickup keeps the slot (capacity released only at a terminal
// status), and a prediction snapshot is recorded apart from outcomes.
func TestRoutePlanETAWithTwoOrdersAndCancellation(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	idA, offA := s.offerFor(t, w, r, east(300))
	if res := s.accept(t, r, offA); res.status != 200 {
		t.Fatalf("accept A %d %s", res.status, res.body)
	}
	idB, offB := s.offerFor(t, w, r, east(300))
	if res := s.accept(t, r, offB); res.status != 200 {
		t.Fatalf("accept B %d %s", res.status, res.body)
	}
	ctx := context.Background()
	cust := orders.Principal{ID: w.Customer.ID, Role: order.RoleCustomer}
	plan, err := s.tstore.Plan(ctx, r.ID)
	if err != nil || len(plan.Stops) != 4 {
		t.Fatalf("plan %+v %v", plan, err)
	}
	snapB, err := s.tracking.Snapshot(ctx, cust, idB)
	if err != nil {
		t.Fatal(err)
	}
	if snapB.ETA.ETASeconds == nil || snapB.ETA.StopsBefore < 1 || snapB.Location == nil {
		t.Fatalf("B must count A's planned stops: %+v", snapB.ETA)
	}
	// The estimate equals the deterministic path through the plan.
	stops := make([]eta.Stop, 0, len(plan.Stops))
	for _, st := range plan.Stops {
		stops = append(stops, eta.Stop{OrderID: st.OrderID, Kind: st.Kind, Point: st.Point})
	}
	pts, dwell, before, ok := eta.Path(east(300), stops, idB, testETA)
	var travel int64
	for _, l := range eta.HeuristicLegs(pts, testETA) {
		travel += l
	}
	if !ok || before != snapB.ETA.StopsBefore || *snapB.ETA.ETASeconds != travel+int64(dwell.Seconds()) {
		t.Fatalf("ETA %d != path %d+%v (before %d/%d)", *snapB.ETA.ETASeconds, travel, dwell, before, snapB.ETA.StopsBefore)
	}

	rv := routeVersion(t, s, r.ID)
	if res := s.setStatus(t, w.Admin, idA, "CANCELLED"); res.status != 200 {
		t.Fatalf("cancel A %d %s", res.status, res.body)
	}
	if routeVersion(t, s, r.ID) <= rv {
		t.Fatal("route_version must advance when A's stops leave the plan")
	}
	after, err := s.tracking.Snapshot(ctx, cust, idB)
	if err != nil {
		t.Fatal(err)
	}
	if after.ETA.StopsBefore != 0 || *after.ETA.ETASeconds >= *snapB.ETA.ETASeconds {
		t.Fatalf("B ETA must drop after A is cancelled: %d -> %d (stops %d)", *snapB.ETA.ETASeconds, *after.ETA.ETASeconds, after.ETA.StopsBefore)
	}
	if sa, err := s.tracking.Snapshot(ctx, cust, idA); err != nil || sa.Location != nil || sa.ETA.ETASeconds != nil {
		t.Fatalf("cancelled A must show no location/ETA: %+v %v", sa.ETA, err)
	}

	// Pickup keeps the claim (and the slot) live; delivery releases it.
	if res := s.statusBody(t, r, idB, `{"status":"PICKED_UP"}`); res.status != 200 {
		t.Fatalf("pickup %d %s", res.status, res.body)
	}
	eq(t, "slot still held after pickup", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND state='ASSIGNED'`, idB), 1)
	pu, _ := s.tracking.Snapshot(ctx, cust, idB)
	if pu.ETA.ETASeconds == nil || pu.ETA.ETASeconds != nil && *pu.ETA.ETASeconds >= *after.ETA.ETASeconds {
		t.Fatalf("after pickup only the dropoff remains: %+v", pu.ETA)
	}
	if count(t, s, `SELECT count(*) FROM eta_predictions WHERE order_id=$1`, idB) < 1 {
		t.Fatal("prediction snapshots not recorded")
	}
	assertP1Invariants(t, s)
}

// Optional road-aware ETA through a real self-hosted OSRM engine (upstream
// C++ osrm-backend). Runs only when TEST_OSRM_URL points at a local engine;
// the provider's legs replace the heuristic only when the call succeeds, and
// an unreachable engine falls back to the heuristic without failing.
func TestRoutePlanETAWithRealOSRM(t *testing.T) {
	url := os.Getenv("TEST_OSRM_URL")
	if url == "" {
		t.Skip("TEST_OSRM_URL not set (self-hosted OSRM required; public demo servers are never used)")
	}
	ctx := context.Background()
	for _, tc := range []struct {
		name, base, method string
	}{{"engine", url, "osrm"}, {"unreachable falls back", "http://127.0.0.1:1", "heuristic"}} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStack(t, stackOpts{router: &osrm.Client{BaseURL: tc.base, Timeout: 500 * time.Millisecond}})
			w := newWorld(t, s)
			r := s.addRider(t, 1)
			id, _, _ := s.assignedFor(t, w, r)
			sn, err := s.tracking.Snapshot(ctx, orders.Principal{ID: w.Customer.ID, Role: order.RoleCustomer}, id)
			if err != nil {
				t.Fatal(err)
			}
			if sn.ETA.ETASeconds == nil || sn.ETA.Method != tc.method {
				t.Fatalf("method %q eta %v, want %q", sn.ETA.Method, sn.ETA.ETASeconds, tc.method)
			}
			t.Logf("%s: eta_seconds=%d method=%s", tc.name, *sn.ETA.ETASeconds, sn.ETA.Method)
		})
	}
}
