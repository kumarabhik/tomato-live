package dispatch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	appsurge "tomatolive/internal/application/surge"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/presence"
	"tomatolive/internal/domain/surge"
)

// Two riders near a pickup: near (200 m, already carrying one order) and
// far (600 m, idle). Baseline nearest picks near; the surge policy, for a
// fresh order, prefers far (load 400 m + idle bonus 300 m > 400 m gap).
var (
	pickup = geo.Point{Lat: 12.9716, Lng: 77.5946}
	near   = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	far    = uuid.MustParse("00000000-0000-0000-0000-0000000000b2")
)

type fakeLocator struct{ now int64 }

func (f fakeLocator) Nearby(context.Context, string, geo.Point, float64, int) ([]Nearby, error) {
	return []Nearby{{RiderID: near, DistM: 200}, {RiderID: far, DistM: 600}}, nil
}

func (f fakeLocator) Samples(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	pos := map[uuid.UUID]geo.Point{near: {Lat: 12.9734, Lng: 77.5946}, far: {Lat: 12.9770, Lng: 77.5946}}
	out := map[uuid.UUID]presence.Sample{}
	for _, id := range ids {
		p := pos[id]
		out[id] = presence.Sample{Known: true, HeartbeatMS: f.now - 1000, GoodMS: f.now - 1000, Lat: p.Lat, Lng: p.Lng, Scope: "default"}
	}
	return out, f.now, nil
}

type fakeStore struct {
	Store
	readyAt  time.Time
	reserved []ReserveInput
}

func (f *fakeStore) DispatchContext(context.Context, uuid.UUID) (OrderContext, error) {
	r := f.readyAt
	return OrderContext{Status: "READY", PaymentStatus: "PAID", Generation: 1, Pickup: pickup, ReadyAt: &r}, nil
}

func (f *fakeStore) Availability(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]dom.Availability, error) {
	return map[uuid.UUID]dom.Availability{
		near: {Exists: true, Enabled: true, FreeSlots: 1},
		far:  {Exists: true, Enabled: true, FreeSlots: 2},
	}, nil
}

func (f *fakeStore) Reserve(_ context.Context, in ReserveInput) (ReserveResult, error) {
	f.reserved = append(f.reserved, in)
	return ReserveResult{Outcome: Reserved}, nil
}

type fakeWorkload struct{ err error }

func (f fakeWorkload) Workload(context.Context, []uuid.UUID) (map[uuid.UUID]Workload, error) {
	if f.err != nil {
		return nil, f.err
	}
	return map[uuid.UUID]Workload{near: {Capacity: 2, Idle: 5 * time.Second}, far: {Capacity: 2, Never: true}}, nil
}

type noZones struct{}

func (noZones) Current(context.Context, time.Time) (appsurge.Snapshot, bool, error) {
	return appsurge.Snapshot{}, false, nil
}

func run(t *testing.T, policy *SurgePolicy, readyAgo time.Duration) ReserveInput {
	t.Helper()
	now := time.Now()
	st := &fakeStore{readyAt: now.Add(-readyAgo)}
	s := &Service{Store: st, Locator: fakeLocator{now: now.UnixMilli()}, Surge: policy}
	if policy != nil {
		policy.Now = func() time.Time { return now }
	}
	if err := s.Dispatch(context.Background(), uuid.New(), 1); err != nil {
		t.Fatal(err)
	}
	if len(st.reserved) != 1 {
		t.Fatalf("reservations %d", len(st.reserved))
	}
	return st.reserved[0]
}

func policy(w WorkloadReader) *SurgePolicy {
	return &SurgePolicy{Zones: noZones{}, Workload: w, Params: surge.DefaultScoreParams(), Resolution: 8}
}

func TestSurgeOffIsStrictNearestWithBaselineEvidence(t *testing.T) {
	in := run(t, nil, time.Second)
	if in.RiderID != near {
		t.Fatalf("baseline chose %s", in.RiderID)
	}
	if _, ok := in.Evidence["surge"]; ok {
		t.Fatal("surge evidence present with FEATURE_SURGE off")
	}
	want := []string{"rider_id", "generation", "rank", "distance_m", "radius_km", "scope", "fallback", "tried_before", "skipped"}
	if len(in.Evidence) != len(want) {
		t.Fatalf("baseline evidence keys changed: %v", in.Evidence)
	}
	for _, k := range want {
		if _, ok := in.Evidence[k]; !ok {
			t.Fatalf("missing baseline evidence %s", k)
		}
	}
}

func TestSurgeOnPrefersIdleRiderWithinWindow(t *testing.T) {
	var seen []string
	p := policy(fakeWorkload{})
	p.Observe = func(r string) { seen = append(seen, r) }
	in := run(t, p, time.Second)
	if in.RiderID != far {
		t.Fatalf("surge chose %s, want the idle rider", in.RiderID)
	}
	sv, _ := in.Evidence["surge"].(map[string]any)
	if sv["policy"] != "surge" || sv["result"] != "reordered" || sv["baseline_rank"] != 2 || in.Evidence["rank"] != 1 {
		t.Fatalf("evidence %v", in.Evidence)
	}
	if len(seen) != 1 || seen[0] != "reordered" {
		t.Fatalf("observed %v", seen)
	}
}

func TestSurgeOldOrderFallsBackToNearest(t *testing.T) {
	in := run(t, policy(fakeWorkload{}), 2*time.Minute) // older than the 90 s guard
	if in.RiderID != near {
		t.Fatalf("starvation guard failed: %s", in.RiderID)
	}
}

func TestSurgeWorkloadFailureDegradesToNearest(t *testing.T) {
	var seen []string
	p := policy(fakeWorkload{err: errors.New("db down")})
	p.Observe = func(r string) { seen = append(seen, r) }
	in := run(t, p, time.Second)
	if in.RiderID != near || len(seen) != 1 || seen[0] != "degraded" {
		t.Fatalf("chose %s observed %v", in.RiderID, seen)
	}
}

func TestSurgeWindowBoundsTheJump(t *testing.T) {
	p := policy(fakeWorkload{})
	p.Params.WindowM = 100 // far is 400 m behind near: outside the window
	if in := run(t, p, time.Second); in.RiderID != near {
		t.Fatalf("rider outside the window preferred: %s", in.RiderID)
	}
}
