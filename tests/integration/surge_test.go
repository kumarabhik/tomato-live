//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"tomatolive/internal/application/dispatch"
	appsurge "tomatolive/internal/application/surge"
	"tomatolive/internal/domain/geo"
	dsurge "tomatolive/internal/domain/surge"
	"tomatolive/internal/infrastructure/jobs"
	"tomatolive/internal/infrastructure/postgres"
	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/worker"
)

// surgeService builds the real aggregation over this stack's PostgreSQL and
// Redis. The snapshot keys are global, so they are cleared around the test.
func (s *stack) surgeService(t *testing.T) *appsurge.Service {
	t.Helper()
	clear := func() { s.rdb.Del(context.Background(), "surge:snapshot", "surge:tick") }
	clear()
	t.Cleanup(clear)
	return &appsurge.Service{Store: &postgres.SurgeStore{Pool: s.pool}, Presence: s.loc,
		Snapshots: &redisx.SurgeSnapshots{Client: s.rdb}, Params: dsurge.DefaultParams(), Interval: 10 * time.Second}
}

func totals(snap appsurge.Snapshot) map[string][2]int {
	out := map[string][2]int{}
	for _, z := range snap.Zones {
		v := out[z.Scope]
		v[0] += z.Demand
		v[1] += z.Free
		out[z.Scope] = v
	}
	return out
}

// Demand is waiting READY orders only; supply is free slots of fresh, online,
// eligible riders only. Reserved/occupied slots and offline, stale or
// unknown riders never count (P4-02).
func TestSurgeAggregationCountsOnlyWaitingDemandAndAvailableSupply(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	full := s.addRider(t, 1)
	s.mustPing(t, full, east(100))
	held := s.readyOrder(t, w)
	s.drainDueOnce(t) // reserves `full`'s only slot for `held` (pending offer)
	if o := offersOf(t, s, held); len(o) != 1 || o[0].RiderID != full.ID {
		t.Fatalf("setup offers %+v", o)
	}
	avail := s.addRider(t, 2)
	s.mustPing(t, avail, east(200))
	stale := s.addRider(t, 2)
	s.mustPing(t, stale, east(250))
	s.setSample(t, stale.ID, "default", time.Second, 2*time.Minute) // heartbeat fresh, fix 2 min old
	offline := s.addRider(t, 2)
	s.mustPing(t, offline, east(300))
	s.setSample(t, offline.ID, "default", 2*time.Minute, 2*time.Minute)
	_ = s.addRider(t, 2) // never pinged: UNKNOWN
	s.readyOrder(t, w)   // two waiting orders; their dispatch jobs stay queued
	s.readyOrder(t, w)

	svc := s.surgeService(t)
	snap, ran, err := svc.Tick(context.Background())
	if err != nil || !ran {
		t.Fatalf("tick ran=%v err=%v", ran, err)
	}
	if snap.DemandOrders != 2 || snap.FreeSlots != 2 {
		t.Fatalf("demand=%d free=%d, want 2 waiting orders and the 2 slots of the one fresh rider", snap.DemandOrders, snap.FreeSlots)
	}
	sk := snap.Skipped
	// Unknown: our never-pinged rider plus the fixture world's rider (which
	// never pings either).
	if sk.Full != 1 || sk.StalePosition != 1 || sk.Offline != 1 || sk.Unknown != 2 {
		t.Fatalf("skipped %+v", sk)
	}
	tot := totals(snap)
	if tot["default"] != [2]int{2, 2} || len(tot) != 1 {
		t.Fatalf("scope totals %v", tot)
	}
	// The heatmap is admin-readable and reports the same facts.
	h, err := svc.Heatmap(context.Background(), time.Now(), false)
	if err != nil || !h.Fresh || h.AssignmentPolicy != "nearest" || h.DemandOrders != 2 || len(h.Zones) == 0 || h.Zones[0].Center == nil {
		t.Fatalf("heatmap %+v err=%v", h, err)
	}
	// A second worker in the same interval does not aggregate again.
	other := s.surgeService(t)
	other.Snapshots = svc.Snapshots
	s.rdb.Set(context.Background(), "surge:tick", "1", 5*time.Second)
	if _, ran, err := other.Tick(context.Background()); err != nil || ran {
		t.Fatalf("second worker ran=%v err=%v", ran, err)
	}
}

// Two eval cohorts at the same point never share zones: each cohort's demand
// meets only its own riders' supply.
func TestSurgeAggregationPreservesCohortIsolation(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	near := geo.Point{Lat: 19.0760, Lng: 72.8777}
	a := s.cohort(t, 2, near)
	b := s.cohort(t, 3, near)
	s.evalReadyOrder(t, a)
	s.evalReadyOrder(t, a)
	snap, err := s.surgeService(t).Compute(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tot := totals(snap)
	if tot[a.scope] != [2]int{2, 4} || tot[b.scope] != [2]int{0, 6} {
		t.Fatalf("cohort totals a=%v b=%v (want a demand 2/free 4, b demand 0/free 6)", tot[a.scope], tot[b.scope])
	}
}

// surgePolicy wires the real surge policy over this stack.
func (s *stack) surgePolicy(t *testing.T, svc *appsurge.Service) *dispatch.SurgePolicy {
	return &dispatch.SurgePolicy{Zones: svc, Workload: &postgres.DispatchStore{Pool: s.pool},
		Params: dsurge.DefaultScoreParams(), Resolution: dsurge.DefaultResolution}
}

// busyNearIdleFar builds: rider `near` (200 m, carrying one accepted order)
// and rider `far` (700 m, never assigned), then readies one more order and
// dispatches it. Returns the second order's offer.
func busyNearIdleFar(t *testing.T, s *stack) (near, far actor, second offerRow) {
	t.Helper()
	w := newWorld(t, s)
	near = s.addRider(t, 2)
	s.mustPing(t, near, east(200))
	first := s.readyOrder(t, w)
	s.drainDueOnce(t)
	o := offersOf(t, s, first)
	if len(o) != 1 || o[0].RiderID != near.ID {
		t.Fatalf("first order offers %+v", o)
	}
	if st, b, err := s.raw("POST", fmt.Sprintf("/api/riders/%s/offers/%s/accept", near.ID, o[0].ID), near.Token, nil, nil); err != nil || st != 200 {
		t.Fatalf("accept: %d %s %v", st, b, err)
	}
	far = s.addRider(t, 2)
	s.mustPing(t, far, east(700))
	id := s.readyOrder(t, w)
	s.drainDueOnce(t)
	o = offersOf(t, s, id)
	if len(o) != 1 {
		t.Fatalf("second order offers %+v", o)
	}
	return near, far, o[0]
}

func TestSurgeOffKeepsStrictNearest(t *testing.T) {
	s := newStack(t, stackOpts{})
	near, _, second := busyNearIdleFar(t, s)
	if second.RiderID != near.ID {
		t.Fatalf("baseline offered %s, want the nearest rider", second.RiderID)
	}
	var ev map[string]any
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM order_events WHERE order_id=$1 AND type='offer_created' ORDER BY event_seq DESC LIMIT 1`, second.OrderID).Scan(&ev); err != nil {
		t.Fatal(err)
	}
	if _, ok := ev["surge"]; ok {
		t.Fatalf("surge evidence with the flag off: %v", ev)
	}
	assertP1Invariants(t, s)
}

func TestSurgeOnPrefersIdleRiderAndKeepsInvariants(t *testing.T) {
	// The policy needs the stack's pool, so the stack is built first and the
	// policy attached to its dispatch service before any order exists.
	s := newStack(t, stackOpts{})
	svc := s.surgeService(t)
	s.dispatch.Surge = s.surgePolicy(t, svc)
	if _, _, err := svc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, far, second := busyNearIdleFar(t, s)
	if second.RiderID != far.ID {
		t.Fatalf("surge offered %s, want the idle rider within the window", second.RiderID)
	}
	var raw []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM order_events WHERE order_id=$1 AND type='offer_created' ORDER BY event_seq DESC LIMIT 1`, second.OrderID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var ev struct {
		Rank  int `json:"rank"`
		Surge struct {
			Policy       string `json:"policy"`
			Result       string `json:"result"`
			BaselineRank int    `json:"baseline_rank"`
		} `json:"surge"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Rank != 1 || ev.Surge.Policy != "surge" || ev.Surge.Result != "reordered" || ev.Surge.BaselineRank != 2 {
		t.Fatalf("evidence %s", raw)
	}
	// Customer charges are untouched: the order total is what was paid.
	var total, paid string
	if err := s.pool.QueryRow(context.Background(), `SELECT o.total::text, r.amount::text FROM orders o JOIN payment_receipts r ON r.order_id=o.id AND r.applied_to_order WHERE o.id=$1`, second.OrderID).Scan(&total, &paid); err != nil || total != paid {
		t.Fatalf("total %s paid %s err %v", total, paid, err)
	}
	assertP1Invariants(t, s)
}

// Two surge-enabled workers drain a saturated backlog concurrently: every
// slot is used at most once, no order has two live claims, and the excess
// demand stays READY and shows up as zero-supply in the heatmap.
func TestSurgeTwoWorkersSaturatedCapacityKeepInvariants(t *testing.T) {
	s := newStack(t, stackOpts{})
	svc := s.surgeService(t)
	pol := s.surgePolicy(t, svc)
	s.dispatch.Surge = pol
	w := newWorld(t, s)
	for i := 0; i < 6; i++ { // 6 riders x 2 slots = 12 slots
		r := s.addRider(t, 2)
		s.mustPing(t, r, geo.Destination(pickup, float64(i*60), 150+float64(i)*120))
	}
	ids := s.readyOrders(t, w, 16)
	if _, _, err := svc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	mk := func() *jobs.Worker {
		d := &dispatch.Service{Store: &postgres.DispatchStore{Pool: s.pool}, Locator: s.loc, Surge: pol}
		return &jobs.Worker{Queue: s.queue, Handlers: worker.Handlers(s.orders, s.refunder, d), Concurrency: 4, Lease: 30 * time.Second,
			Log: s.worker.Log, Backoff: func(int) time.Duration { return 0 }}
	}
	var wg sync.WaitGroup
	deadline := time.Now().Add(20 * time.Second)
	for _, wk := range []*jobs.Worker{mk(), mk()} {
		wg.Add(1)
		go func(wk *jobs.Worker) {
			defer wg.Done()
			for time.Now().Before(deadline) {
				if n := count(t, s, `SELECT count(*) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED')`); n >= 12 {
					return
				}
				if _, err := wk.RunOnce(context.Background()); err != nil {
					t.Errorf("worker: %v", err)
					return
				}
			}
		}(wk)
	}
	wg.Wait()
	eq(t, "live claims (all 12 slots, never more)", count(t, s, `SELECT count(*) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED')`), 12)
	eq(t, "orders with a live claim", count(t, s, `SELECT count(DISTINCT order_id) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED') AND order_id = ANY($1)`, ids), 12)
	assertP1Invariants(t, s)
	s.rdb.Del(context.Background(), "surge:tick")
	snap, _, err := svc.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	zero := false
	for _, z := range snap.Zones {
		zero = zero || z.ZeroSupply
	}
	if snap.DemandOrders != 4 || snap.FreeSlots != 0 || !zero {
		t.Fatalf("saturated snapshot demand=%d free=%d zero_supply=%v", snap.DemandOrders, snap.FreeSlots, zero)
	}
}
