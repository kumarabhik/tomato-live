package surge

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/presence"
)

const nowMS = int64(10_000_000)

func fresh(lat, lng float64) presence.Sample {
	return presence.Sample{Known: true, HeartbeatMS: nowMS - 1000, GoodMS: nowMS - 1000, Lat: lat, Lng: lng, RealPing: true}
}

// Adapted from Codex spikes/h3 TestAggregateDemandSupplyUsesReadyAndFreshFreeSlots.
func TestAggregateDemandSupplyUsesReadyAndFreshFreeSlots(t *testing.T) {
	lat, lng := 12.9716, 77.5946
	stale := fresh(lat, lng)
	stale.GoodMS = nowMS - 2*60*1000 // position two minutes old, heartbeat fresh
	z, sk, err := Aggregate(
		[]DemandOrder{{"default", lat, lng, "READY", true}, {"default", lat, lng, "PICKED_UP", false}},
		[]SupplyRider{{"default", 1, fresh(lat, lng)}, {"default", 0, fresh(lat, lng)}, {"default", 1, stale}},
		8, nowMS)
	if err != nil || len(z) != 1 {
		t.Fatalf("zones=%v err=%v", z, err)
	}
	for _, c := range z {
		if c != (Count{Demand: 1, Free: 1}) {
			t.Fatalf("count=%+v", c)
		}
	}
	if sk.NotWaiting != 1 || sk.Full != 1 || sk.StalePosition != 1 {
		t.Fatalf("skipped=%+v", sk)
	}
}

func TestSupplyExcludesOfflineUnknownStaleAndOccupied(t *testing.T) {
	lat, lng := 51.5074, -0.1278
	offline := fresh(lat, lng)
	offline.HeartbeatMS, offline.GoodMS = nowMS-61_000, nowMS-61_000
	boundary := fresh(lat, lng)
	boundary.GoodMS = nowMS - 55_000 // exactly the dispatch freshness limit: stale
	riders := []SupplyRider{
		{"default", 2, presence.Sample{}}, // UNKNOWN (no Redis record)
		{"default", 2, offline},
		{"default", 2, boundary},
		{"default", 0, fresh(lat, lng)}, // both slots occupied or reserved
		{"default", 2, fresh(lat, lng)}, // the only genuine supply
	}
	z, sk, err := Aggregate(nil, riders, 8, nowMS)
	if err != nil {
		t.Fatal(err)
	}
	if sk.Unknown != 1 || sk.Offline != 1 || sk.StalePosition != 1 || sk.Full != 1 {
		t.Fatalf("skipped=%+v", sk)
	}
	total := 0
	for _, c := range z {
		total += c.Free
	}
	if total != 2 {
		t.Fatalf("free slots counted %d, want 2", total)
	}
}

func TestOrdersHoldingALiveClaimAreNotDemand(t *testing.T) {
	z, sk, _ := Aggregate([]DemandOrder{{"default", 1, 1, "READY", false}, {"default", 1, 1, "READY", true}}, nil, 8, nowMS)
	if sk.NotWaiting != 1 || len(z) != 1 {
		t.Fatalf("zones=%v skipped=%+v", z, sk)
	}
}

func TestCohortsSharingACellAreSeparateZones(t *testing.T) {
	lat, lng := -33.8688, 151.2093
	z, _, _ := Aggregate(
		[]DemandOrder{{"c:a", lat, lng, "READY", true}, {"c:a", lat, lng, "READY", true}},
		[]SupplyRider{{"c:b", 2, fresh(lat, lng)}}, 8, nowMS)
	if len(z) != 2 {
		t.Fatalf("want 2 zones, got %v", z)
	}
	for k, c := range z {
		switch k.Scope {
		case "c:a":
			if c != (Count{Demand: 2}) {
				t.Fatalf("cohort a borrowed supply: %+v", c)
			}
		case "c:b":
			if c != (Count{Free: 2}) {
				t.Fatalf("cohort b got demand: %+v", c)
			}
		}
	}
}

func TestResolutionIsConfigurableAndBounded(t *testing.T) {
	c8, _ := Cell(12.9716, 77.5946, 8)
	c9, _ := Cell(12.9716, 77.5946, 9)
	if c8 == "" || c9 == "" || c8 == c9 {
		t.Fatalf("cells %q %q", c8, c9)
	}
	for _, r := range []int{4, 11, -1} {
		if _, err := Cell(0, 0, r); err == nil {
			t.Errorf("resolution %d accepted", r)
		}
		if _, _, err := Aggregate(nil, nil, r, nowMS); err == nil {
			t.Errorf("aggregate resolution %d accepted", r)
		}
	}
	lat, lng, err := CellCenter(c8)
	if err != nil || math.Abs(lat-12.9716) > 0.01 || math.Abs(lng-77.5946) > 0.01 {
		t.Fatalf("centre %f,%f err=%v", lat, lng, err)
	}
}

func TestGeographicBoundaryCellsAndExtremes(t *testing.T) {
	// Two points ~22 m apart straddling the antimeridian fall in ONE res-8
	// cell (no seam at ±180°, unlike a lat/lng grid); extreme latitudes are
	// valid and distinct.
	pts := [][2]float64{{0, 179.9999}, {0, -179.9999}, {85.05, 0}, {-85.05, 0}}
	var orders []DemandOrder
	for _, p := range pts {
		orders = append(orders, DemandOrder{"default", p[0], p[1], "READY", true})
	}
	z, _, err := Aggregate(orders, nil, 8, nowMS)
	if err != nil || len(z) != 3 {
		t.Fatalf("zones=%d err=%v", len(z), err)
	}
	east, _ := Cell(0, 179.9999, 8)
	if z[ZoneKey{"default", east}].Demand != 2 {
		t.Fatalf("antimeridian neighbours split: %v", z)
	}
	// Points ~1 km apart are different res-8 cells (a zone boundary).
	a, _ := Cell(12.9716, 77.5946, 8)
	b, _ := Cell(12.9806, 77.5946, 8)
	if a == b {
		t.Fatal("1 km apart in one res-8 cell")
	}
}

func TestRatioAndZeroSupply(t *testing.T) {
	if Ratio(Count{Demand: 3, Free: 0}) != 3 || Ratio(Count{Demand: 3, Free: 2}) != 1.5 || Ratio(Count{}) != 0 {
		t.Fatal("ratio")
	}
	zs, _ := Smooth(nil, map[ZoneKey]Count{{"default", "a"}: {Demand: 2}}, DefaultParams())
	if len(zs) != 1 || !zs[0].ZeroSupply || zs[0].Ratio != 2 {
		t.Fatalf("zone=%+v", zs)
	}
}

func TestSmoothingIsBoundedAndHysteretic(t *testing.T) {
	p := DefaultParams()
	k := ZoneKey{"default", "a"}
	// A huge spike is clamped to Cap.
	zs, _ := Smooth(nil, map[ZoneKey]Count{k: {Demand: 1000}}, p)
	if zs[0].Ratio != p.Cap || zs[0].Smoothed != p.Cap || zs[0].Level != 3 {
		t.Fatalf("spike %+v", zs[0])
	}
	// EWMA: 0.5*1 + 0.5*10 = 5.5.
	zs, _ = Smooth(zs, map[ZoneKey]Count{k: {Demand: 1, Free: 1}}, p)
	if zs[0].Smoothed != 5.5 {
		t.Fatalf("ewma %v", zs[0].Smoothed)
	}
	// Level 1 at ratio 1.0; 0.9 stays level 1 (within hysteresis); 0.7 drops.
	prev := []Zone{{ZoneKey: k, Smoothed: 1.0, Level: 1}}
	zs, _ = Smooth(prev, map[ZoneKey]Count{k: {Demand: 9, Free: 10}}, Params{Alpha: 1, Cap: 10, Hysteresis: 0.2})
	if zs[0].Level != 1 {
		t.Fatalf("flapped down at 0.9: %+v", zs[0])
	}
	zs, _ = Smooth(prev, map[ZoneKey]Count{k: {Demand: 7, Free: 10}}, Params{Alpha: 1, Cap: 10, Hysteresis: 0.2})
	if zs[0].Level != 0 {
		t.Fatalf("did not drop at 0.7: %+v", zs[0])
	}
}

func TestVanishedZonesDecayThenDisappear(t *testing.T) {
	p := DefaultParams()
	k := ZoneKey{"default", "a"}
	zs, _ := Smooth(nil, map[ZoneKey]Count{k: {Demand: 2}}, p)
	for i := 0; i < 10 && len(zs) > 0; i++ {
		before := zs[0].Smoothed
		zs, _ = Smooth(zs, nil, p)
		if len(zs) > 0 && zs[0].Smoothed >= before {
			t.Fatal("no decay")
		}
	}
	if len(zs) != 0 {
		t.Fatalf("zone never removed: %+v", zs)
	}
}

func TestZonesAreBounded(t *testing.T) {
	cur := map[ZoneKey]Count{}
	for i := 0; i < 50; i++ {
		cur[ZoneKey{"default", string(rune('a'+i%26)) + string(rune('a'+i/26))}] = Count{Demand: i + 1}
	}
	p := DefaultParams()
	p.MaxZones = 10
	zs, trunc := Smooth(nil, cur, p)
	if !trunc || len(zs) != 10 || zs[0].Smoothed < zs[9].Smoothed {
		t.Fatalf("trunc=%v len=%d", trunc, len(zs))
	}
}

func rid(i int) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(i)}) }

func TestRerankAtAgeGuardIsExactlyBaseline(t *testing.T) {
	p := DefaultScoreParams()
	opts := []Option{
		{RiderID: rid(1), ExactM: 100, Capacity: 2, FreeSlots: 1, Idle: 0},
		{RiderID: rid(2), ExactM: 200, Capacity: 2, FreeSlots: 2, Never: true},
	}
	got := Rerank(opts, p.AgeGuard, p)
	if got[0].RiderID != rid(1) || got[0].Adjustment != 0 || got[1].Adjustment != 0 {
		t.Fatalf("old order not nearest: %+v", got)
	}
	// A fresh order prefers the idle rider 100 m farther (load 400 + idle 300).
	got = Rerank(opts, 0, p)
	if got[0].RiderID != rid(2) || got[0].BaselineRank != 2 {
		t.Fatalf("fresh order: %+v", got)
	}
}

func TestRerankNeverJumpsMoreThanWindow(t *testing.T) {
	p := DefaultScoreParams()
	rng := rand.New(rand.NewPCG(1, 2))
	for trial := 0; trial < 2000; trial++ {
		n := 1 + rng.IntN(12)
		opts := make([]Option, n)
		d := 0.0
		for i := range opts {
			d += rng.Float64() * 800
			opts[i] = Option{RiderID: rid(i), ExactM: d, Capacity: 1 + rng.IntN(3), Idle: time.Duration(rng.IntN(1200)) * time.Second,
				Never: rng.IntN(5) == 0, RiderZoneSmoothed: rng.Float64() * 8, SameZone: rng.IntN(2) == 0}
			opts[i].FreeSlots = 1 + rng.IntN(opts[i].Capacity)
		}
		got := Rerank(opts, time.Duration(rng.IntN(120))*time.Second, p)
		seen := map[uuid.UUID]bool{}
		for i, g := range got {
			seen[g.RiderID] = true
			// Bounded: nobody ahead of a rider is more than WindowM farther.
			for _, later := range got[i+1:] {
				if g.ExactM > later.ExactM+p.WindowM+1e-9 {
					t.Fatalf("trial %d: %.0fm ahead of %.0fm", trial, g.ExactM, later.ExactM)
				}
			}
			maxAdj := p.LoadPenaltyM*2 + p.ZonePenaltyM*p.ZoneRatioCap
			if g.Adjustment > maxAdj+1e-9 || g.Adjustment < -p.IdleBonusM-1e-9 {
				t.Fatalf("unbounded adjustment %v", g.Adjustment)
			}
		}
		if len(seen) != n {
			t.Fatalf("candidates lost or duplicated")
		}
	}
}

func TestRerankKeepsTriedRidersBehindUntried(t *testing.T) {
	p := DefaultScoreParams()
	opts := []Option{
		{RiderID: rid(1), ExactM: 100, Capacity: 2, FreeSlots: 1},
		{RiderID: rid(2), ExactM: 50, Tried: true, Capacity: 2, FreeSlots: 2, Never: true},
	}
	got := Rerank(opts, 0, p)
	if got[0].RiderID != rid(1) || !got[1].Tried {
		t.Fatalf("tried rider jumped ahead: %+v", got)
	}
}

func TestZonePenaltyOnlyForOtherBusierZones(t *testing.T) {
	p := DefaultScoreParams()
	p.IdleBonusM, p.LoadPenaltyM = 0, 0
	a := Option{RiderID: rid(1), ExactM: 100, Capacity: 1, FreeSlots: 1, RiderZoneSmoothed: 4, SameZone: false}
	b := Option{RiderID: rid(2), ExactM: 300, Capacity: 1, FreeSlots: 1, RiderZoneSmoothed: 0.5, SameZone: false}
	if got := Rerank([]Option{a, b}, 0, p); got[0].RiderID != rid(2) {
		t.Fatalf("rider pulled from a starved zone: %+v", got)
	}
	a.SameZone = true // serving demand in its own zone costs nothing
	if got := Rerank([]Option{a, b}, 0, p); got[0].RiderID != rid(1) {
		t.Fatalf("same-zone rider penalised: %+v", got)
	}
}

func TestRerankIsDeterministic(t *testing.T) {
	p := DefaultScoreParams()
	opts := []Option{{RiderID: rid(2), ExactM: 100, Capacity: 1, FreeSlots: 1}, {RiderID: rid(1), ExactM: 100, Capacity: 1, FreeSlots: 1}}
	a, b := Rerank(opts, 0, p), Rerank(opts, 0, p)
	if a[0].RiderID != b[0].RiderID || a[0].RiderID.String() > a[1].RiderID.String() {
		t.Fatal("non-deterministic tie break")
	}
}
