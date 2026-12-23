package batch

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/geo"
)

var now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

// at returns a point dx metres east and dy metres north of a Delhi origin.
func at(dx, dy float64) geo.Point {
	const lat0, lng0 = 28.6139, 77.2090
	return geo.Point{Lat: lat0 + dy/111320, Lng: lng0 + dx/(111320*math.Cos(lat0*math.Pi/180))}
}

type orderSpec struct {
	id              uuid.UUID
	pickup, dropoff geo.Point
	promise         time.Duration // from now
	pickedUp, isNew bool
}

// build makes a problem: existing orders' stops in the given plan order
// (FIFO per order), then the new order. Matrix: haversine at 10 m/s.
func build(t *testing.T, start geo.Point, capacity int, existing []orderSpec, nw orderSpec) Problem {
	t.Helper()
	p := Problem{Now: now, Capacity: capacity, Orders: map[uuid.UUID]OrderInfo{}, Params: DefaultParams()}
	ready := now.Add(-time.Minute)
	for _, o := range existing {
		p.Orders[o.id] = OrderInfo{Promise: now.Add(o.promise), PickedUp: o.pickedUp, ReadyAt: &ready}
		if !o.pickedUp {
			p.Stops = append(p.Stops, Stop{OrderID: o.id, Kind: Pickup, Point: o.pickup, Service: 60 * time.Second})
		}
		p.Stops = append(p.Stops, Stop{OrderID: o.id, Kind: Dropoff, Point: o.dropoff, Service: 60 * time.Second})
	}
	p.Orders[nw.id] = OrderInfo{Promise: now.Add(nw.promise), New: true, ReadyAt: &ready}
	p.Stops = append(p.Stops,
		Stop{OrderID: nw.id, Kind: Pickup, Point: nw.pickup, Service: 60 * time.Second},
		Stop{OrderID: nw.id, Kind: Dropoff, Point: nw.dropoff, Service: 60 * time.Second})
	p.Durations, p.Distances = HeuristicMatrix(Points(start, p.Stops), 1, 10)
	return p
}

func order(pickup, dropoff geo.Point, promise time.Duration) orderSpec {
	return orderSpec{id: uuid.New(), pickup: pickup, dropoff: dropoff, promise: promise}
}

func positions(p Problem, seq []int) map[string]int {
	pos := map[string]int{}
	for i, s := range seq {
		pos[p.Stops[s].OrderID.String()+string(p.Stops[s].Kind)] = i
	}
	return pos
}

func assertPrecedence(t *testing.T, p Problem, seq []int) {
	t.Helper()
	pos := positions(p, seq)
	for id := range p.Orders {
		pi, hasP := pos[id.String()+string(Pickup)]
		di, hasD := pos[id.String()+string(Dropoff)]
		if !hasD {
			t.Fatalf("order %s has no dropoff in %v", id, seq)
		}
		if hasP && pi > di {
			t.Fatalf("order %s dropoff before pickup in %v", id, seq)
		}
	}
}

// Two orders from neighbouring restaurants to neighbouring customers in the
// same direction are interleaved (PA, PB, DA, DB or PB, PA, ...), which is
// shorter than the FIFO baseline plan, and nobody is delayed beyond bounds.
func TestCompatibleOrdersAreBatched(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 40*time.Minute)
	b := order(at(350, 50), at(3100, 80), 40*time.Minute)
	p := build(t, at(0, 0), 2, []orderSpec{a}, b)
	r := Solve(p)
	if !r.Feasible {
		t.Fatalf("expected feasible, got %s", r.Reason)
	}
	assertPrecedence(t, p, r.Best.Sequence)
	pos := positions(p, r.Best.Sequence)
	if pos[b.id.String()+"PICKUP"] > pos[a.id.String()+"DROPOFF"] {
		t.Fatalf("expected B picked up before A's dropoff (interleaved), got %v", r.Best.Sequence)
	}
	if r.Best.DistanceM >= r.FIFO.DistanceM {
		t.Fatalf("batched plan %d m not shorter than FIFO %d m", r.Best.DistanceM, r.FIFO.DistanceM)
	}
	if r.Evaluated != 6 {
		t.Fatalf("2-order enumeration should evaluate 6 precedence-feasible sequences, got %d", r.Evaluated)
	}
	if r.MarginalS <= 0 || r.MarginalS >= r.FIFO.DurationS-r.Baseline.DurationS {
		t.Fatalf("marginal %d s should be positive and below the FIFO marginal %d s", r.MarginalS, r.FIFO.DurationS-r.Baseline.DurationS)
	}
	// A is delayed by at most the detour bound.
	if d := r.Best.Arrival[a.id].Sub(r.Baseline.Arrival[a.id]); d > p.Allowed(r.Baseline.Arrival[a.id]) {
		t.Fatalf("A delayed %s beyond the bound", d)
	}
}

// A third order cannot be planned for a capacity-2 rider already carrying two.
func TestThirdOrderExceedsCapacity(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 40*time.Minute)
	b := order(at(320, 0), at(3050, 0), 40*time.Minute)
	c := order(at(340, 0), at(3100, 0), 40*time.Minute)
	p := build(t, at(0, 0), 2, []orderSpec{a, b}, c)
	r := Solve(p)
	if r.Feasible || r.Reason != ReasonOverCapacity {
		t.Fatalf("expected OVER_CAPACITY, got feasible=%v reason=%s", r.Feasible, r.Reason)
	}
	// Capacity 3 with all three unpicked: feasible, and the load never exceeds 3.
	p3 := build(t, at(0, 0), 3, []orderSpec{a, b}, c)
	r3 := Solve(p3)
	if !r3.Feasible {
		t.Fatalf("capacity 3 should be feasible: %s", r3.Reason)
	}
	if r3.Evaluated != 90 {
		t.Fatalf("3-order full enumeration = 6!/2^3 = 90 sequences, got %d", r3.Evaluated)
	}
	assertPrecedence(t, p3, r3.Best.Sequence)
}

// Load is counted at every step: a capacity-1 rider with an order in the bag
// cannot pick up a second before the first dropoff.
func TestLoadNeverExceedsCapacityAtAnyStep(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 40*time.Minute)
	a.pickedUp = true
	b := order(at(100, 0), at(3100, 0), 60*time.Minute)
	p := build(t, at(0, 0), 2, []orderSpec{a}, b)
	p.Capacity = 1
	p.Orders[a.id] = OrderInfo{Promise: now.Add(40 * time.Minute), PickedUp: true}
	if r := Solve(p); r.Feasible {
		t.Fatalf("capacity 1 with one order in the bag must not take a second order: %v", r.Best.Sequence)
	}
	// Evaluate rejects the explicit over-capacity sequence.
	pb, db, da := 1, 2, 0
	p.Capacity = 2
	if _, err := Evaluate(p, []int{pb, da, db}); err != nil {
		t.Fatalf("capacity 2 sequence should be legal: %v", err)
	}
	p.Capacity = 1
	if _, err := Evaluate(p, []int{pb, da, db}); err == nil {
		t.Fatal("capacity 1: picking up B with A in the bag must fail")
	}
}

// A picked-up (completed pickup) order has only its dropoff; the planner
// never schedules a pickup for it and never visits a completed stop.
func TestCompletedStopsAreNeverPlanned(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 40*time.Minute)
	a.pickedUp = true
	b := order(at(400, 0), at(3100, 0), 40*time.Minute)
	p := build(t, at(350, 0), 2, []orderSpec{a}, b)
	r := Solve(p)
	if !r.Feasible {
		t.Fatalf("expected feasible: %s", r.Reason)
	}
	if len(r.Best.Sequence) != 3 || r.Evaluated != 3 {
		t.Fatalf("picked-up A + new B = 3 stops, 3 sequences; got %v (%d)", r.Best.Sequence, r.Evaluated)
	}
	for _, s := range r.Best.Sequence {
		if p.Stops[s].OrderID == a.id && p.Stops[s].Kind == Pickup {
			t.Fatal("completed pickup was planned")
		}
	}
	// A problem that still contains A's completed pickup is invalid.
	bad := p
	bad.Stops = append([]Stop{{OrderID: a.id, Kind: Pickup, Point: a.pickup}}, p.Stops...)
	if err := bad.Validate(); err == nil {
		t.Fatal("pickup stop for a picked-up order must be rejected")
	}
}

// B in the opposite direction: every interleaving delays A beyond the bound
// and serving B after A delays B far beyond direct service + 3 min, so the
// rider is rejected (excessive detour).
func TestExcessiveDetourIsRejected(t *testing.T) {
	a := order(at(300, 0), at(6000, 0), 30*time.Minute)
	b := order(at(-300, 0), at(-6000, 0), 15*time.Minute)
	p := build(t, at(0, 0), 2, []orderSpec{a}, b)
	r := Solve(p)
	if r.Feasible {
		t.Fatalf("opposite-direction order must be rejected; got %v marginal %ds", r.Best.Sequence, r.MarginalS)
	}
	if r.Reason != ReasonNoFeasiblePlan {
		t.Fatalf("reason %s", r.Reason)
	}
	// The FIFO sequence is explicitly rejected for the new order.
	if _, err := Evaluate(p, p.fifoSeq()); !errors.Is(err, ErrNewLate) {
		t.Fatalf("FIFO should violate the new order's bound, got %v", err)
	}
}

// An on-time existing order is never pushed past its promise, even when the
// detour bound alone would allow it.
func TestPromiseOfExistingOrderIsPreserved(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 0)
	b := order(at(800, 600), at(3000, 900), 60*time.Minute)
	p := build(t, at(0, 0), 2, []orderSpec{a}, b)
	base, err := p.simulate(p.baselineSeq())
	if err != nil {
		t.Fatal(err)
	}
	// Promise A exactly at its baseline arrival: zero slack.
	p.Orders[a.id] = OrderInfo{Promise: base.Arrival[a.id], ReadyAt: p.Orders[a.id].ReadyAt}
	r := Solve(p)
	if !r.Feasible {
		t.Fatalf("FIFO keeps A on time, so a plan exists: %s", r.Reason)
	}
	if r.Best.Arrival[a.id].After(base.Arrival[a.id]) {
		t.Fatalf("A pushed past its promise: %s > %s", r.Best.Arrival[a.id], base.Arrival[a.id])
	}
	pos := positions(p, r.Best.Sequence)
	if pos[b.id.String()+"PICKUP"] < pos[a.id.String()+"DROPOFF"] {
		t.Fatalf("B's detour must come after A's dropoff when A has no slack: %v", r.Best.Sequence)
	}
}

// Evaluate rejects malformed external proposals: missing stops, repeats,
// dropoff before pickup.
func TestEvaluateRejectsInvalidProposals(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 40*time.Minute)
	b := order(at(350, 50), at(3100, 80), 40*time.Minute)
	p := build(t, at(0, 0), 2, []orderSpec{a}, b)
	for name, seq := range map[string][]int{
		"missing":    {0, 2, 1},
		"repeat":     {0, 0, 1, 2},
		"precedence": {1, 0, 2, 3},
		"new-first":  {3, 2, 0, 1},
		"range":      {0, 1, 2, 7},
	} {
		if _, err := Evaluate(p, seq); err == nil {
			t.Errorf("%s: expected rejection of %v", name, seq)
		}
	}
	if _, err := Evaluate(p, []int{0, 2, 1, 3}); err != nil {
		t.Fatalf("legal interleaving rejected: %v", err)
	}
}

// An engine proposal is re-checked against capacity: with more orders than
// the rider's free capacity every sequence, including a well-formed
// interleaving, is rejected (up-front check, with the per-step load check
// as a second guard), and Solve reports OVER_CAPACITY.
func TestEvaluateRejectsOverCapacityInterleaving(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 60*time.Minute)
	b := order(at(350, 50), at(3100, 80), 60*time.Minute)
	p := build(t, at(0, 0), 1, []orderSpec{a}, b)
	for _, seq := range [][]int{{0, 2, 1, 3}, {0, 1, 2, 3}} {
		if _, err := Evaluate(p, seq); err == nil {
			t.Fatalf("capacity 1 with two orders accepted %v", seq)
		}
	}
	if r := Solve(p); r.Feasible || r.Reason != ReasonOverCapacity {
		t.Fatalf("Solve: feasible=%v reason=%q", r.Feasible, r.Reason)
	}
}

// Random problems: Solve is deterministic, its plan always passes Evaluate,
// and no feasible enumerated sequence has a lower objective.
func TestSolveIsDeterministicAndOptimal(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261223, 9))
	feasible := 0
	for i := 0; i < 300; i++ {
		pt := func() geo.Point { return at(rng.Float64()*6000-3000, rng.Float64()*6000-3000) }
		a := order(pt(), pt(), time.Duration(10+rng.IntN(40))*time.Minute)
		a.pickedUp = rng.IntN(3) == 0
		b := order(pt(), pt(), time.Duration(10+rng.IntN(40))*time.Minute)
		p := build(t, pt(), 2, []orderSpec{a}, b)
		r1, r2 := Solve(p), Solve(p)
		if r1.Feasible != r2.Feasible || (r1.Feasible && !equal(r1.Best.Sequence, r2.Best.Sequence)) {
			t.Fatalf("non-deterministic result on case %d", i)
		}
		if !r1.Feasible {
			continue
		}
		feasible++
		if _, err := Evaluate(p, r1.Best.Sequence); err != nil {
			t.Fatalf("case %d: best plan fails Evaluate: %v", i, err)
		}
		assertPrecedence(t, p, r1.Best.Sequence)
		permute(p, func(seq []int) {
			if pl, err := Evaluate(p, seq); err == nil && pl.Objective < r1.Best.Objective-1e-9 {
				t.Fatalf("case %d: %v beats best %v", i, seq, r1.Best.Sequence)
			}
		})
	}
	if feasible == 0 {
		t.Fatal("no feasible random case: generator is broken")
	}
}

// More than MaxExactStops stops: existing order is kept, only insertions.
func TestLargePlansUseInsertionOnly(t *testing.T) {
	var ex []orderSpec
	for i := 0; i < 3; i++ {
		ex = append(ex, order(at(float64(300+50*i), 0), at(float64(3000+100*i), 0), 60*time.Minute))
	}
	nw := order(at(330, 20), at(3050, 20), 60*time.Minute)
	p := build(t, at(0, 0), 4, ex, nw)
	r := Solve(p)
	if !r.Feasible {
		t.Fatalf("expected feasible: %s", r.Reason)
	}
	// 6 existing stops + 2: insertions = C(8,2) = 28.
	if r.Evaluated != 28 {
		t.Fatalf("insertion-only should evaluate 28 sequences, got %d", r.Evaluated)
	}
	k := 0
	for _, s := range r.Best.Sequence {
		if s < 6 {
			if s != k {
				t.Fatalf("existing stops reordered: %v", r.Best.Sequence)
			}
			k++
		}
	}
}

func TestInvalidMatrixIsRejected(t *testing.T) {
	a := order(at(300, 0), at(3000, 0), 40*time.Minute)
	b := order(at(350, 50), at(3100, 80), 40*time.Minute)
	p := build(t, at(0, 0), 2, []orderSpec{a}, b)
	p.Durations = p.Durations[:3]
	if r := Solve(p); r.Feasible || r.Reason != ReasonInvalidProblem {
		t.Fatalf("expected INVALID_PROBLEM, got %+v", r.Reason)
	}
}

func equal(a, b []int) bool {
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
