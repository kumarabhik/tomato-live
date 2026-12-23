package dispatch

// Batch 9 research benchmark (P5, opt-in: BATCHBENCH=1). An offline,
// seeded, discrete-time courier simulation that drives the PRODUCTION
// batching ranking (BatchPolicy.rerank + batching.Policy + domain/batch)
// through a fake BatchReader, and compares it with strict nearest + FIFO.
//
// It exists because the HTTP simulator (internal/simulator) uses a fixed
// pickup->delivery duration and does not follow the planned stop order, so
// it cannot measure travel or lateness effects of route-aware batching.
//
// Arms:
//   A  nearest     strict nearest free rider, stops appended FIFO (baseline)
//   C  batch_exact production policy, exact planner (default engine)
//   C2 batch_vroom production policy, real VROOM engine (TEST_VROOM_URL)
//   D  windowed    FoodMatch-inspired: orders accumulate for a fixed window,
//                  then a greedy min-cost matching over (order, rider) costs
//                  from the same planner (fixed delay: benchmark only)
// Not run: B (surge needs live zone heat; measured in the batch-8 A/B) and
// a global offline optimum (E) — the exact per-route optimum is inside C.
//
// Simplifications (reported with the results): offers are accepted
// instantly (no 30 s offer window or declines), riders move in straight
// lines at the heuristic matrix's effective speed, there is no GPS noise,
// and travel times equal the planner's own heuristic matrix (the planner
// is never surprised by traffic, which favours planning arms).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/batching"
	"tomatolive/internal/domain/batch"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/presence"
	"tomatolive/internal/infrastructure/vroom"
)

const (
	bbRoad   = 1.3
	bbSpeed  = 5.0 // m/s, CITY_SPEED_MPS default
	bbDwell  = 60 * time.Second
	bbCap    = 2
	bbTick   = 5 * time.Second
	bbPrep   = 900 * time.Second
	bbAllow  = 120 * time.Second
	bbBuffer = 300 * time.Second
)

var bbT0 = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

type bbScenario struct {
	Name           string
	Riders, Orders int
	Horizon        time.Duration
	Restaurants    int
	AreaM, DropM   float64
	BurstFrac      float64 // share of orders arriving in the middle 20% of the horizon
	RestaurantSkew float64 // Zipf-like exponent for restaurant popularity
}

type bbOrder struct {
	ID                            uuid.UUID
	Pickup, Dropoff               geo.Point
	Created, Ready, Promise       time.Time
	Assigned, PickedUp, Delivered time.Time
	Rider                         int
	Batched                       bool
}

type bbStop struct {
	ID    uuid.UUID
	Order int
	Kind  batch.Kind
}

type bbRider struct {
	ID      uuid.UUID
	Pos     geo.Point
	Plan    []bbStop
	Dwell   time.Duration
	Live    int
	TravelM float64
	WaitS   float64
}

type bbWorld struct {
	sc     bbScenario
	now    time.Time
	orders []*bbOrder
	byID   map[uuid.UUID]int
	riders []*bbRider
}

func bbGen(sc bbScenario, seed int64) *bbWorld {
	rng := rand.New(rand.NewSource(seed))
	center := geo.Point{Lat: 12.9716, Lng: 77.5946}
	w := &bbWorld{sc: sc, now: bbT0, byID: map[uuid.UUID]int{}}
	rests := make([]geo.Point, sc.Restaurants)
	weights := make([]float64, sc.Restaurants)
	total := 0.0
	for i := range rests {
		rests[i] = geo.Destination(center, rng.Float64()*360, sc.AreaM*math.Sqrt(rng.Float64()))
		weights[i] = 1 / math.Pow(float64(i+1), sc.RestaurantSkew)
		total += weights[i]
	}
	for i := 0; i < sc.Riders; i++ {
		w.riders = append(w.riders, &bbRider{ID: uuid.New(),
			Pos: geo.Destination(center, rng.Float64()*360, sc.AreaM*math.Sqrt(rng.Float64()))})
	}
	for i := 0; i < sc.Orders; i++ {
		var off time.Duration
		if rng.Float64() < sc.BurstFrac {
			off = time.Duration((0.4 + 0.2*rng.Float64()) * float64(sc.Horizon))
		} else {
			off = time.Duration(rng.Float64() * float64(sc.Horizon))
		}
		x, k := rng.Float64()*total, 0
		for ; k < len(weights)-1 && x > weights[k]; k++ {
			x -= weights[k]
		}
		p := rests[k]
		d := geo.Destination(p, rng.Float64()*360, 300+sc.DropM*math.Sqrt(rng.Float64()))
		created := bbT0.Add(off)
		travel := time.Duration(geo.HaversineMeters(p, d)*bbRoad/bbSpeed) * time.Second
		o := &bbOrder{ID: uuid.New(), Pickup: p, Dropoff: d, Created: created, Ready: created.Add(bbPrep),
			Promise: created.Add(bbPrep + bbAllow + bbDwell + travel + bbBuffer), Rider: -1}
		w.orders = append(w.orders, o)
	}
	sort.Slice(w.orders, func(a, b int) bool { return w.orders[a].Created.Before(w.orders[b].Created) })
	for i, o := range w.orders {
		w.byID[o.ID] = i
	}
	return w
}

func (w *bbWorld) stopPoint(s bbStop) geo.Point {
	if s.Kind == batch.Pickup {
		return w.orders[s.Order].Pickup
	}
	return w.orders[s.Order].Dropoff
}

// BatchContext implements BatchReader from the simulated state.
func (w *bbWorld) BatchContext(_ context.Context, orderID uuid.UUID, riders []uuid.UUID) (NewOrderInfo, map[uuid.UUID]RiderPlan, error) {
	o := w.orders[w.byID[orderID]]
	ready := o.Ready
	nw := NewOrderInfo{Pickup: o.Pickup, Dropoff: o.Dropoff, Promise: o.Promise, ReadyAt: &ready}
	want := map[uuid.UUID]bool{}
	for _, id := range riders {
		want[id] = true
	}
	plans := map[uuid.UUID]RiderPlan{}
	for _, r := range w.riders {
		if !want[r.ID] {
			continue
		}
		rp := RiderPlan{Capacity: bbCap, Orders: map[uuid.UUID]OrderCommit{}}
		for _, s := range r.Plan {
			so := w.orders[s.Order]
			rp.Stops = append(rp.Stops, PlanStop{ID: s.ID, OrderID: so.ID, Kind: s.Kind, Point: w.stopPoint(s)})
			rd := so.Ready
			rp.Orders[so.ID] = OrderCommit{Promise: so.Promise, ReadyAt: &rd, PickedUp: !so.PickedUp.IsZero()}
		}
		plans[r.ID] = rp
	}
	return nw, plans, nil
}

func (w *bbWorld) candidates(o *bbOrder, exclude map[int]bool) []dom.Candidate {
	var cs []dom.Candidate
	for i, r := range w.riders {
		if r.Live >= bbCap || exclude[i] {
			continue
		}
		cs = append(cs, dom.Candidate{RiderID: r.ID, ExactM: geo.HaversineMeters(r.Pos, o.Pickup),
			Sample: presence.Sample{Known: true, GoodMS: w.now.UnixMilli(), Lat: r.Pos.Lat, Lng: r.Pos.Lng, RealPing: true},
			Avail:  dom.Availability{Exists: true, Enabled: true, FreeSlots: bbCap - r.Live}})
	}
	sort.SliceStable(cs, func(a, b int) bool { return cs[a].ExactM < cs[b].ExactM })
	return cs
}

func (w *bbWorld) riderIdx(id uuid.UUID) int {
	for i, r := range w.riders {
		if r.ID == id {
			return i
		}
	}
	return -1
}

// assign commits order oi to rider ri with a proposal (nil = FIFO append).
func (w *bbWorld) assign(oi, ri int, prop *Proposal) {
	o, r := w.orders[oi], w.riders[ri]
	o.Assigned, o.Rider, o.Batched = w.now, ri, r.Live > 0
	r.Live++
	pu := bbStop{ID: uuid.New(), Order: oi, Kind: batch.Pickup}
	do := bbStop{ID: uuid.New(), Order: oi, Kind: batch.Dropoff}
	if prop == nil {
		r.Plan = append(r.Plan, pu, do)
		return
	}
	byID := map[uuid.UUID]bbStop{}
	for _, s := range r.Plan {
		byID[s.ID] = s
	}
	plan := make([]bbStop, 0, len(prop.Stops))
	for _, ps := range prop.Stops {
		switch {
		case !ps.New:
			plan = append(plan, byID[*ps.StopID])
		case ps.Kind == string(batch.Pickup):
			plan = append(plan, pu)
		default:
			plan = append(plan, do)
		}
	}
	if len(plan) != len(r.Plan)+2 {
		panic("proposal does not cover the plan")
	}
	r.Plan = plan
}

// step advances riders by one tick.
func (w *bbWorld) step() {
	for _, r := range w.riders {
		budget := bbTick.Seconds()
		for budget > 0 && len(r.Plan) > 0 {
			if r.Dwell > 0 {
				d := math.Min(budget, r.Dwell.Seconds())
				r.Dwell -= time.Duration(d * float64(time.Second))
				budget -= d
				if r.Dwell <= 0 {
					s := r.Plan[0]
					r.Plan = r.Plan[1:]
					o := w.orders[s.Order]
					if s.Kind == batch.Pickup {
						o.PickedUp = w.now
					} else {
						o.Delivered = w.now
						r.Live--
					}
				}
				continue
			}
			s := r.Plan[0]
			target := w.stopPoint(s)
			dist := geo.HaversineMeters(r.Pos, target)
			v := bbSpeed / bbRoad // straight-line speed matching the heuristic matrix
			if dist > 1 {
				move := math.Min(dist, v*budget)
				if move >= dist {
					r.Pos = target
				} else {
					f := move / dist
					r.Pos = geo.Point{Lat: r.Pos.Lat + (target.Lat-r.Pos.Lat)*f, Lng: r.Pos.Lng + (target.Lng-r.Pos.Lng)*f}
				}
				r.TravelM += move
				budget -= move / v
				continue
			}
			if s.Kind == batch.Pickup && w.now.Before(w.orders[s.Order].Ready) {
				r.WaitS += budget // food not ready: rider waits at the restaurant
				budget = 0
				continue
			}
			r.Dwell = bbDwell
		}
	}
	w.now = w.now.Add(bbTick)
}

type bbArm struct {
	Name    string
	Policy  *BatchPolicy // nil: strict nearest + FIFO
	Window  time.Duration
	Planner *batching.Policy
}

func (w *bbWorld) queue() []int {
	var q []int
	for i, o := range w.orders {
		if o.Rider < 0 && !o.Ready.After(w.now) {
			q = append(q, i)
		}
	}
	return q // orders are sorted by creation: FIFO by age
}

func (w *bbWorld) dispatch(ctx context.Context, arm bbArm, stats map[string]int) {
	if arm.Window > 0 {
		if w.now.Sub(bbT0)%arm.Window != 0 {
			return
		}
		w.windowed(ctx, arm, stats)
		return
	}
	for _, oi := range w.queue() {
		o := w.orders[oi]
		cands := w.candidates(o, nil)
		if len(cands) == 0 {
			stats["no_free_rider"]++
			continue
		}
		if arm.Policy == nil {
			w.assign(oi, w.riderIdx(cands[0].RiderID), nil)
			continue
		}
		ready := o.Ready
		out, choice, ev := arm.Policy.rerank(ctx, OrderContext{ReadyAt: &ready}, o.ID, cands)
		stats["rerank_"+fmt.Sprint(ev["result"])]++
		if len(out) == 0 {
			stats["all_route_infeasible"]++
			continue
		}
		ri := w.riderIdx(out[0].RiderID)
		var prop *Proposal
		if c, ok := choice[out[0].RiderID]; ok {
			prop = c.Proposal
		}
		w.assign(oi, ri, prop)
	}
}

// windowed: FoodMatch-inspired accumulate-then-match. Every Window, cost
// every (queued order, free rider) pair with the planner, then greedily take
// the cheapest pair, one order per rider per window (FoodMatch's batching
// and Hungarian matching are replaced by this greedy step).
func (w *bbWorld) windowed(ctx context.Context, arm bbArm, stats map[string]int) {
	type pair struct {
		oi, ri int
		cost   float64
		prop   *Proposal
	}
	var pairs []pair
	for _, oi := range w.queue() {
		o := w.orders[oi]
		ready := o.Ready
		for _, c := range w.candidates(o, nil) {
			if c.ExactM > 3000 {
				continue
			}
			ri := w.riderIdx(c.RiderID)
			nw, plans, _ := w.BatchContext(ctx, o.ID, []uuid.UUID{c.RiderID})
			rp := plans[c.RiderID]
			bp := BatchPolicy{PickupDwell: bbDwell, DropoffDwell: bbDwell}
			prob, ids := bp.problem(w.now, o.ID, nw, rp)
			d := arm.Planner.Plan(ctx, w.riders[ri].Pos, prob)
			if !d.Feasible {
				continue
			}
			age := w.now.Sub(ready).Seconds()
			cost := float64(d.MarginalS) + 0.5*d.Plan.Arrival[o.ID].Sub(w.now).Seconds() - age // age fairness
			var prop *Proposal
			if len(rp.Stops) > 0 {
				seq := make([]ProposalStop, len(d.Plan.Sequence))
				for k, s := range d.Plan.Sequence {
					st := prob.Stops[s]
					seq[k] = ProposalStop{OrderID: st.OrderID, Kind: string(st.Kind)}
					if s < len(ids) {
						id := ids[s]
						seq[k].StopID = &id
					} else {
						seq[k].New = true
					}
				}
				prop = &Proposal{Stops: seq}
			}
			pairs = append(pairs, pair{oi, ri, cost, prop})
		}
	}
	sort.SliceStable(pairs, func(a, b int) bool { return pairs[a].cost < pairs[b].cost })
	usedO, usedR := map[int]bool{}, map[int]bool{}
	for _, p := range pairs {
		if usedO[p.oi] || usedR[p.ri] {
			continue
		}
		usedO[p.oi], usedR[p.ri] = true, true
		w.assign(p.oi, p.ri, p.prop)
	}
	stats["window_rounds"]++
}

type bbResult struct {
	Scenario, Arm   string
	Seed            int64
	Orders          int
	Delivered       int
	Unfinished      int
	CtdMean, CtdP95 float64 // created -> delivered, minutes
	AssignWaitMean  float64 // ready -> assigned, seconds
	AssignWaitP95   float64
	AssignWaitMax   float64
	LateRate        float64
	LateMeanMin     float64 // mean lateness of late orders, minutes
	KmPerOrder      float64
	FoodWaitPerOrd  float64 // rider seconds waiting for food per delivered order
	BatchedRate     float64
	PlannerMS       int64
	Stats           map[string]int
}

func pct(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return s[int(math.Ceil(p*float64(len(s))))-1]
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t / float64(len(xs))
}

func bbRun(t *testing.T, sc bbScenario, seed int64, arm bbArm) bbResult {
	w := bbGen(sc, seed)
	if arm.Policy != nil {
		arm.Policy.Reader = w
		arm.Policy.Now = func() time.Time { return w.now }
	}
	stats := map[string]int{}
	ctx := context.Background()
	start := time.Now()
	end := bbT0.Add(sc.Horizon + bbPrep + 3*time.Hour)
	for w.now.Before(end) {
		w.dispatch(ctx, arm, stats)
		w.step()
		done := true
		for _, o := range w.orders {
			if o.Delivered.IsZero() {
				done = false
				break
			}
		}
		if done {
			break
		}
	}
	planner := time.Since(start)
	res := bbResult{Scenario: sc.Name, Arm: arm.Name, Seed: seed, Orders: len(w.orders), Stats: stats, PlannerMS: planner.Milliseconds()}
	var ctd, aw, lateBy []float64
	late, batched := 0, 0
	for _, o := range w.orders {
		if o.Delivered.IsZero() {
			res.Unfinished++
			continue
		}
		res.Delivered++
		ctd = append(ctd, o.Delivered.Sub(o.Created).Minutes())
		aw = append(aw, o.Assigned.Sub(o.Ready).Seconds())
		if o.Delivered.After(o.Promise) {
			late++
			lateBy = append(lateBy, o.Delivered.Sub(o.Promise).Minutes())
		}
		if o.Batched {
			batched++
		}
	}
	km, wait := 0.0, 0.0
	for _, r := range w.riders {
		km += r.TravelM / 1000
		wait += r.WaitS
	}
	n := float64(max(res.Delivered, 1))
	res.CtdMean, res.CtdP95 = mean(ctd), pct(ctd, 0.95)
	res.AssignWaitMean, res.AssignWaitP95, res.AssignWaitMax = mean(aw), pct(aw, 0.95), pct(aw, 1)
	res.LateRate, res.LateMeanMin = float64(late)/n, mean(lateBy)
	res.KmPerOrder, res.FoodWaitPerOrd, res.BatchedRate = km/n, wait/n, float64(batched)/n
	return res
}

func TestBatchingPolicyBenchmark(t *testing.T) {
	if os.Getenv("BATCHBENCH") != "1" {
		t.Skip("opt-in research benchmark: BATCHBENCH=1")
	}
	scenarios := []bbScenario{
		{Name: "dense_shared_restaurants", Riders: 35, Orders: 120, Horizon: 60 * time.Minute, Restaurants: 6,
			AreaM: 3000, DropM: 2500, BurstFrac: 0.3, RestaurantSkew: 1},
		{Name: "sparse_spread", Riders: 40, Orders: 60, Horizon: 60 * time.Minute, Restaurants: 30,
			AreaM: 6000, DropM: 3500, BurstFrac: 0, RestaurantSkew: 0},
		{Name: "saturated_burst", Riders: 12, Orders: 180, Horizon: 45 * time.Minute, Restaurants: 8,
			AreaM: 3000, DropM: 3000, BurstFrac: 0.5, RestaurantSkew: 1},
	}
	seeds := []int64{20261223, 20261224, 20261225}
	exact := &batching.Policy{Params: batch.DefaultParams(), RoadFactor: bbRoad, SpeedMPS: bbSpeed}
	mk := func(pl *batching.Policy) *BatchPolicy {
		return &BatchPolicy{Planner: pl, PickupDwell: bbDwell, DropoffDwell: bbDwell}
	}
	var vr *batching.Policy
	if u := os.Getenv("TEST_VROOM_URL"); u != "" {
		vr = &batching.Policy{Params: batch.DefaultParams(), RoadFactor: bbRoad, SpeedMPS: bbSpeed,
			Engine: &vroom.Client{BaseURL: u, HTTP: &http.Client{Timeout: 2 * time.Second}}, SolveTimeout: time.Second}
	}
	var all []bbResult
	for _, sc := range scenarios {
		for si, seed := range seeds {
			arms := []bbArm{{Name: "A_nearest_fifo"}, {Name: "C_batch_exact", Policy: mk(exact)},
				{Name: "D_windowed_30s", Window: 30 * time.Second, Planner: exact}}
			if vr != nil && si == 0 {
				arms = append(arms, bbArm{Name: "C2_batch_vroom", Policy: mk(vr)})
			}
			for _, arm := range arms {
				r := bbRun(t, sc, seed, arm)
				all = append(all, r)
				t.Logf("%-25s %-16s seed=%d delivered=%d/%d unfinished=%d ctd_mean=%.1fm ctd_p95=%.1fm assign_wait_mean=%.0fs p95=%.0fs max=%.0fs late=%.1f%% late_mean=%.1fm km/order=%.2f foodwait/order=%.0fs batched=%.1f%% wall=%dms stats=%v",
					r.Scenario, r.Arm, r.Seed, r.Delivered, r.Orders, r.Unfinished, r.CtdMean, r.CtdP95, r.AssignWaitMean,
					r.AssignWaitP95, r.AssignWaitMax, 100*r.LateRate, r.LateMeanMin, r.KmPerOrder, r.FoodWaitPerOrd,
					100*r.BatchedRate, r.PlannerMS, r.Stats)
			}
		}
	}
	if out := os.Getenv("BATCHBENCH_OUT"); out != "" {
		b, _ := json.MarshalIndent(all, "", " ")
		if err := os.WriteFile(out, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
