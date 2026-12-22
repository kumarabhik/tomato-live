package tracking

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/presence"
)

type fakeOrders struct{ v orders.View }

func (f fakeOrders) Get(context.Context, orders.Principal, uuid.UUID) (orders.View, error) {
	return f.v, nil
}

type fakeStore struct {
	plan     Plan
	planErr  error
	predicts int
}

func (f *fakeStore) Plan(context.Context, uuid.UUID) (Plan, error) { return f.plan, f.planErr }
func (f *fakeStore) VisibleEvents(context.Context, uuid.UUID, int64, int) ([]PublicEvent, error) {
	return nil, nil
}
func (f *fakeStore) Timeline(context.Context, uuid.UUID, int) ([]TimelineEvent, error) {
	return nil, nil
}
func (f *fakeStore) DispatchEvidence(context.Context, uuid.UUID) (DispatchEvidence, error) {
	return DispatchEvidence{}, nil
}
func (f *fakeStore) Predict(context.Context, Prediction) error { f.predicts++; return nil }
func (f *fakeStore) ActiveOrders(context.Context, uuid.UUID, int) ([]ActiveOrder, error) {
	return nil, nil
}

type fakePresence struct {
	s   presence.Sample
	err error
}

func (f fakePresence) Samples(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	if f.err != nil {
		return nil, 0, f.err
	}
	return map[uuid.UUID]presence.Sample{ids[0]: f.s}, f.s.HeartbeatMS + 1000, nil
}

type fakeRouter struct {
	legs  []int64
	err   error
	calls int
}

func (r *fakeRouter) Name() string { return "osrm" }
func (r *fakeRouter) Legs(context.Context, []geo.Point) ([]int64, error) {
	r.calls++
	return r.legs, r.err
}

var (
	oid    = uuid.New()
	claim  = uuid.New()
	rider  = uuid.New()
	pickup = geo.Point{Lat: 12.9716, Lng: 77.5946}
	drop   = geo.Point{Lat: 12.98, Lng: 77.60}
	now    = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
)

func view(st order.Status, active bool) orders.View {
	return orders.View{ID: oid, Status: st, Version: 6, PaymentStatus: "PAID", PromisedAt: now.Add(30 * time.Minute),
		Pickup: orders.Point{Lat: pickup.Lat, Lng: pickup.Lng}, Dropoff: orders.Point{Lat: drop.Lat, Lng: drop.Lng},
		Assignment: &orders.Assignment{AssignmentID: claim, RiderID: rider, AssignedAt: now.Add(-5 * time.Minute), Active: active}}
}

func freshSample() presence.Sample {
	ms := now.UnixMilli()
	return presence.Sample{Known: true, HeartbeatMS: ms, GoodMS: ms, Lat: 12.975, Lng: 77.597}
}

func planWith(c uuid.UUID) Plan {
	return Plan{RouteVersion: 3, Stops: []PlanStop{{OrderID: oid, ClaimID: c, Kind: eta.Dropoff, Point: drop}}}
}

func svc(v orders.View, st *fakeStore, p fakePresence, r Router) *Service {
	return &Service{Orders: fakeOrders{v}, Store: st, Presence: p, Router: r, RecordPredictions: true,
		ETA: eta.Params{RoadFactor: 1.3, SpeedMPS: 5, PickupDwell: time.Minute, DropoffDwell: time.Minute},
		Now: func() time.Time { return now }}
}

var cust = orders.Principal{ID: uuid.New(), Role: order.RoleCustomer}

func TestFencedLocationAndETA(t *testing.T) {
	st := &fakeStore{plan: planWith(claim)}
	s, err := svc(view(order.PickedUp, true), st, fakePresence{s: freshSample()}, nil).Snapshot(context.Background(), cust, oid)
	if err != nil {
		t.Fatal(err)
	}
	if s.Location == nil || s.Location.AssignmentID != claim || s.State != eta.LocationFresh || s.ETA.ETASeconds == nil {
		t.Fatalf("fenced snapshot: %+v", s)
	}
	if st.predicts != 1 {
		t.Fatal("prediction not recorded")
	}
}

// The race window: the claim ended between the position read and the plan
// read (the plan now holds another claim for the order, or none). No
// position may be shown.
func TestPlanFenceHidesPositionWhenClaimEnded(t *testing.T) {
	for name, plan := range map[string]Plan{
		"superseded claim": planWith(uuid.New()),
		"no stops":         {RouteVersion: 4},
	} {
		s, err := svc(view(order.Ready, true), &fakeStore{plan: plan}, fakePresence{s: freshSample()}, nil).Snapshot(context.Background(), cust, oid)
		if err != nil {
			t.Fatal(err)
		}
		if s.Location != nil || s.RiderID != nil || s.ETA.ETASeconds != nil {
			t.Fatalf("%s: position leaked or ETA guessed: %+v", name, s)
		}
	}
}

func TestInactiveOrMissingAssignmentNeverReadsPresence(t *testing.T) {
	v := view(order.Delivered, false)
	s, _ := svc(v, &fakeStore{plan: planWith(claim)}, fakePresence{err: errors.New("must not be called")}, nil).Snapshot(context.Background(), cust, oid)
	if s.Location != nil || s.PresenceErr {
		t.Fatalf("delivered: %+v", s)
	}
	v = view(order.Ready, true)
	v.Assignment = nil
	s, _ = svc(v, &fakeStore{plan: planWith(claim)}, fakePresence{err: errors.New("must not be called")}, nil).Snapshot(context.Background(), cust, oid)
	if s.Location != nil || s.ETA.Reason != eta.ReasonAwaitingRider {
		t.Fatalf("unassigned: %+v", s)
	}
}

func TestPresenceDownIsUnknownNotOffline(t *testing.T) {
	s, err := svc(view(order.PickedUp, true), &fakeStore{plan: planWith(claim)}, fakePresence{err: errors.New("redis down")}, nil).Snapshot(context.Background(), cust, oid)
	if err != nil {
		t.Fatal(err)
	}
	if !s.PresenceErr || s.State != eta.LocationUnknown || s.Location != nil || s.ETA.ETASeconds != nil {
		t.Fatalf("%+v", s)
	}
}

func TestPlanErrorIsUnavailable(t *testing.T) {
	_, err := svc(view(order.Ready, true), &fakeStore{planErr: errors.New("db")}, fakePresence{s: freshSample()}, nil).Snapshot(context.Background(), cust, oid)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestRouterUsedOnlyWhenFreshAndFallsBack(t *testing.T) {
	r := &fakeRouter{legs: []int64{100}}
	s, _ := svc(view(order.PickedUp, true), &fakeStore{plan: planWith(claim)}, fakePresence{s: freshSample()}, r).Snapshot(context.Background(), cust, oid)
	if s.ETA.Method != "osrm" || *s.ETA.ETASeconds != 100 {
		t.Fatalf("provider legs not used: %+v", s.ETA)
	}
	bad := &fakeRouter{err: errors.New("timeout")}
	s, _ = svc(view(order.PickedUp, true), &fakeStore{plan: planWith(claim)}, fakePresence{s: freshSample()}, bad).Snapshot(context.Background(), cust, oid)
	if s.ETA.Method != "heuristic" || s.ETA.ETASeconds == nil {
		t.Fatalf("no heuristic fallback: %+v", s.ETA)
	}
	stale := freshSample()
	stale.GoodMS -= 61_000
	never := &fakeRouter{legs: []int64{1}}
	_, _ = svc(view(order.PickedUp, true), &fakeStore{plan: planWith(claim)}, fakePresence{s: stale}, never).Snapshot(context.Background(), cust, oid)
	if never.calls != 0 {
		t.Fatal("router called without a fresh fix")
	}
}
