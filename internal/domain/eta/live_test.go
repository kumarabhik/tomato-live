package eta

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/presence"
)

var lp = Params{PrepEstimate: 900 * time.Second, DispatchAllowance: 120 * time.Second, PickupDwell: 60 * time.Second,
	DropoffDwell: 60 * time.Second, PromiseBuffer: 300 * time.Second, RoadFactor: 1.3, SpeedMPS: 5}

// eastM returns a point m metres east of the base on the equator-ish base.
func eastM(m float64) geo.Point {
	base := geo.Point{Lat: 12.9716, Lng: 77.5946}
	return geo.Point{Lat: base.Lat, Lng: base.Lng + m/(111320.0*0.97447)} // cos(12.97°)
}

func fresh(now time.Time, p geo.Point) (LocationState, *Fix) {
	return LocationFresh, &Fix{Point: p, ObservedAt: now.Add(-2 * time.Second)}
}

func TestStageTable(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	promise := now.Add(40 * time.Minute)
	a := uuid.New()
	pick, drop := eastM(0), eastM(1000)
	base := Input{OrderID: a, Now: now, PromisedAt: promise, Pickup: pick, Dropoff: drop}

	in := base
	in.Status = order.Placed
	r := Estimate(in, lp)
	// prep 900 + dispatch 120 + dwell 60 + travel ceil(1000*1.3/5)=260
	if r.ETASeconds == nil || *r.ETASeconds != 1340 || r.Confidence != "low" || r.Reason != ReasonRoughPreDispatch {
		t.Fatalf("PLACED rough estimate: %+v", r)
	}

	in = base
	in.Status = order.Accepted
	due := now.Add(5 * time.Minute)
	in.PrepDueAt = &due
	if r := Estimate(in, lp); r.ETASeconds == nil || *r.ETASeconds != 300+120+60+260 {
		t.Fatalf("ACCEPTED uses remaining prep: %+v", r)
	}

	in = base
	in.Status = order.Ready
	if r := Estimate(in, lp); r.ETASeconds != nil || r.Reason != ReasonAwaitingRider {
		t.Fatalf("READY unassigned has no estimate: %+v", r)
	}

	for st, want := range map[LocationState]string{LocationUnknown: ReasonLocationUnknown, LocationOffline: ReasonRiderOffline, LocationStale: ReasonLocationStale} {
		in = base
		in.Status, in.Assigned, in.Location = order.PickedUp, true, st
		in.Stops = []Stop{{a, Dropoff, drop}}
		if r := Estimate(in, lp); r.ETASeconds != nil || !r.Stale || r.Reason != want {
			t.Fatalf("%s: estimate must be withheld: %+v", st, r)
		}
	}

	for _, st := range []order.Status{order.Delivered, order.Cancelled} {
		in = base
		in.Status = st
		if r := Estimate(in, lp); r.ETASeconds != nil {
			t.Fatalf("terminal %s has no outstanding ETA: %+v", st, r)
		}
	}
}

// The ETA for the second order includes every stop before its dropoff:
// rider -> PA -> DA -> PB -> DB, plus pickup dwell at PA and PB and the
// dropoff dwell at DA. Two of those stops (PA, DA) belong to another order;
// B's own pickup is service time, not a stop "before yours".
func TestSecondOrderIncludesPrecedingStops(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	a, b := uuid.New(), uuid.New()
	rider := eastM(0)
	stops := []Stop{{a, Pickup, eastM(500)}, {a, Dropoff, eastM(1500)}, {b, Pickup, eastM(2000)}, {b, Dropoff, eastM(3000)}}
	loc, fix := fresh(now, rider)
	in := Input{OrderID: b, Status: order.Ready, Now: now, PromisedAt: now.Add(time.Hour), Assigned: true, Location: loc, Fix: fix, Stops: stops}
	r := Estimate(in, lp)
	points, dwell, before, _ := Path(rider, stops, b, lp)
	var travel int64
	for _, l := range HeuristicLegs(points, lp) {
		travel += l
	}
	want := travel + int64(dwell.Seconds())
	if r.ETASeconds == nil || *r.ETASeconds != want || before != 2 || r.StopsBefore != 2 || dwell != 180*time.Second {
		t.Fatalf("B ETA %v want %d (before=%d dwell=%v)", r.ETASeconds, want, before, dwell)
	}
	direct := TravelSeconds(rider, eastM(3000), lp.RoadFactor, lp.SpeedMPS)
	if *r.ETASeconds <= direct {
		t.Fatalf("B ETA %d must exceed the direct distance %d", *r.ETASeconds, direct)
	}
	// A cancelled: its stops leave the plan and B's ETA drops.
	in.Stops = stops[2:]
	if r2 := Estimate(in, lp); *r2.ETASeconds >= *r.ETASeconds || r2.StopsBefore != 0 {
		t.Fatalf("after A's stops are removed B ETA must drop: %v -> %v", *r.ETASeconds, *r2.ETASeconds)
	}
	// Plan without B's dropoff (inconsistent) -> no estimate, not a guess.
	in.Stops = stops[:2]
	if r3 := Estimate(in, lp); r3.ETASeconds != nil || r3.Reason != ReasonPlanUnavailable {
		t.Fatalf("missing target stop: %+v", r3)
	}
}

// Stationary rider: the estimate does not shrink while the rider stays put
// (no speed is inferred from jitter), and it may grow; the arrival time moves
// later as time passes.
func TestStationaryRiderDoesNotLookFast(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	a := uuid.New()
	stops := []Stop{{a, Dropoff, eastM(2000)}}
	mk := func(at time.Time) Result {
		loc, fix := fresh(at, eastM(0))
		return Estimate(Input{OrderID: a, Status: order.PickedUp, Now: at, PromisedAt: now.Add(10 * time.Minute), Assigned: true, Location: loc, Fix: fix, Stops: stops}, lp)
	}
	r1, r2 := mk(now), mk(now.Add(30*time.Second))
	if *r1.ETASeconds != *r2.ETASeconds || !r2.ArrivalAt.After(*r1.ArrivalAt) {
		t.Fatalf("stationary: %d/%v -> %d/%v", *r1.ETASeconds, r1.ArrivalAt, *r2.ETASeconds, r2.ArrivalAt)
	}
	// Late: the promise is kept as is; the estimate reports the risk.
	late := mk(now.Add(9 * time.Minute))
	if !late.AtRisk || !late.PromisedAt.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("at-risk estimate keeps the original promise: %+v", late)
	}
}

func TestProviderLegsAndConfidence(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	a := uuid.New()
	stops := []Stop{{a, Pickup, eastM(500)}, {a, Dropoff, eastM(1500)}}
	in := Input{OrderID: a, Status: order.Ready, Now: now, PromisedAt: now.Add(time.Hour), Assigned: true,
		Location: LocationFresh, Fix: &Fix{Point: eastM(0), ObservedAt: now.Add(-40 * time.Second)}, Stops: stops,
		Legs: []int64{100, 200}, Method: "osrm"}
	r := Estimate(in, lp)
	if *r.ETASeconds != 100+200+60 || r.Method != "osrm" || r.Confidence != "low" {
		t.Fatalf("provider legs: %+v", r)
	}
	in.Legs = []int64{100} // wrong arity -> deterministic fallback, labelled heuristic
	if r := Estimate(in, lp); r.Method != "heuristic" {
		t.Fatalf("mismatched provider legs must fall back: %+v", r)
	}
}

func TestLocationFrom(t *testing.T) {
	now := int64(10_000_000)
	if st, f := LocationFrom(presence.Sample{}, now); st != LocationUnknown || f != nil {
		t.Fatal("no record is UNKNOWN")
	}
	good := presence.Sample{Known: true, HeartbeatMS: now - 1000, GoodMS: now - 2000, Lat: 1, Lng: 2}
	if st, f := LocationFrom(good, now); st != LocationFresh || f == nil || f.Point.Lat != 1 {
		t.Fatalf("fresh: %v %v", st, f)
	}
	poor := presence.Sample{Known: true, HeartbeatMS: now - 1000, GoodMS: now - 61_000}
	if st, _ := LocationFrom(poor, now); st != LocationStale {
		t.Fatalf("alive but old fix is STALE: %v", st)
	}
	off := presence.Sample{Known: true, HeartbeatMS: now - 60_000, GoodMS: now - 60_000}
	if st, _ := LocationFrom(off, now); st != LocationOffline {
		t.Fatalf("60 s heartbeat is OFFLINE: %v", st)
	}
}
