// Package batch is the pure route-aware two-order batching planner (design
// §13.3, D25; ROADMAP P5-01). It has no I/O: the caller supplies the rider's
// start point, the rider's current active stops (completed stops are never
// part of a Problem, so they can never be reordered), the new order's two
// stops and a travel matrix. Evaluate checks one stop sequence against every
// hard constraint; Solve enumerates every precedence-feasible sequence of at
// most MaxExactStops stops (a 2-order plan has at most 6 orderings) and
// otherwise only inserts the new order's stops into the current sequence.
//
// The planner is also the validator of any external solver's proposal
// (VROOM): a proposal is accepted only if Evaluate finds it feasible, so a
// solver bug can never produce an illegal plan.
package batch

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/geo"
)

// Kind is a stop type.
type Kind string

const (
	Pickup  Kind = "PICKUP"
	Dropoff Kind = "DROPOFF"
)

// Stop is one stop to visit. Index 0 of the matrix is the rider's start;
// Stop i (0-based in Problem.Stops) is matrix index i+1.
type Stop struct {
	OrderID uuid.UUID
	Kind    Kind
	Point   geo.Point
	Service time.Duration // dwell at the stop
}

// OrderInfo is the commitment attached to one order.
type OrderInfo struct {
	Promise  time.Time  // stable promised delivery time (never changed here)
	ReadyAt  *time.Time // food ready (READY time); food waits from then until pickup
	New      bool       // the order being dispatched
	PickedUp bool       // already in the rider's bag: only its DROPOFF is a stop
}

// Params are the batching limits (design §13.3 defaults; uncalibrated).
type Params struct {
	// MaxDetour and DetourFraction bound the extra delay an existing order may
	// receive: min(MaxDetour, DetourFraction * its remaining planned time).
	MaxDetour      time.Duration
	DetourFraction float64
	// FoodWaitWeight and LatenessWeight convert seconds of food waiting at a
	// pickup and of promise lateness into objective seconds.
	FoodWaitWeight float64
	LatenessWeight float64
	// MaxExactStops bounds full enumeration (default 6); larger plans keep the
	// existing order and only insert the new order's two stops.
	MaxExactStops int
}

// DefaultParams are design §13.3's initial values.
func DefaultParams() Params {
	return Params{MaxDetour: 3 * time.Minute, DetourFraction: 0.2, FoodWaitWeight: 0.25, LatenessWeight: 2, MaxExactStops: 6}
}

// Problem is one rider and one new order. Stops holds the rider's current
// active stops in their current plan order, followed by exactly two stops of
// the new order (PICKUP then DROPOFF). Durations/Distances are square
// matrices of size len(Stops)+1 (index 0 = start).
type Problem struct {
	Now       time.Time
	Capacity  int
	Stops     []Stop
	Orders    map[uuid.UUID]OrderInfo
	Durations [][]int64 // seconds
	Distances [][]int64 // metres
	Params    Params
}

// Plan is one evaluated sequence (indices into Problem.Stops).
type Plan struct {
	Sequence  []int
	DurationS int64 // time until the last stop's service ends
	DistanceM int64
	Arrival   map[uuid.UUID]time.Time // dropoff service start per order
	FoodWaitS int64
	LateS     int64
	Objective float64
}

// Result of Solve.
type Result struct {
	Feasible  bool
	Reason    string // why no feasible plan exists
	Best      Plan
	Baseline  Plan // current plan without the new order
	FIFO      Plan // current plan with the new order appended (baseline behaviour)
	Evaluated int  // sequences evaluated
	// MarginalS / MarginalM: Best minus Baseline (route completion time and
	// distance added by the new order).
	MarginalS int64
	MarginalM int64
}

// Reasons.
const (
	ReasonInvalidProblem = "INVALID_PROBLEM"
	ReasonNoFeasiblePlan = "NO_FEASIBLE_PLAN"
	ReasonOverCapacity   = "OVER_CAPACITY"
)

// Violation errors from Evaluate.
var (
	ErrSequence   = errors.New("sequence must visit every stop exactly once")
	ErrPrecedence = errors.New("dropoff before its pickup")
	ErrCapacity   = errors.New("load exceeds rider capacity")
	ErrDetour     = errors.New("existing order delayed beyond the detour bound")
	ErrPromise    = errors.New("order pushed past its promise")
	ErrNewLate    = errors.New("new order later than both its promise and direct service plus the detour bound")
)

// Validate checks the problem shape.
func (p Problem) Validate() error {
	n := len(p.Stops)
	if n < 2 {
		return fmt.Errorf("%s: need the new order's two stops", ReasonInvalidProblem)
	}
	if len(p.Durations) != n+1 || len(p.Distances) != n+1 {
		return fmt.Errorf("%s: matrix size %d/%d, want %d", ReasonInvalidProblem, len(p.Durations), len(p.Distances), n+1)
	}
	for i := range p.Durations {
		if len(p.Durations[i]) != n+1 || len(p.Distances[i]) != n+1 {
			return fmt.Errorf("%s: matrix row %d", ReasonInvalidProblem, i)
		}
		for j := range p.Durations[i] {
			if p.Durations[i][j] < 0 || p.Distances[i][j] < 0 {
				return fmt.Errorf("%s: negative matrix entry", ReasonInvalidProblem)
			}
		}
	}
	np, nd := p.Stops[n-2], p.Stops[n-1]
	if np.Kind != Pickup || nd.Kind != Dropoff || np.OrderID != nd.OrderID || !p.Orders[np.OrderID].New {
		return fmt.Errorf("%s: last two stops must be the new order's PICKUP, DROPOFF", ReasonInvalidProblem)
	}
	seen := map[string]bool{}
	for _, s := range p.Stops {
		info, ok := p.Orders[s.OrderID]
		if !ok {
			return fmt.Errorf("%s: stop of unknown order", ReasonInvalidProblem)
		}
		k := s.OrderID.String() + string(s.Kind)
		if seen[k] {
			return fmt.Errorf("%s: duplicate stop", ReasonInvalidProblem)
		}
		seen[k] = true
		if s.Kind == Pickup && info.PickedUp {
			return fmt.Errorf("%s: picked-up order has a pickup stop", ReasonInvalidProblem)
		}
	}
	for id, info := range p.Orders {
		if !seen[id.String()+string(Dropoff)] {
			return fmt.Errorf("%s: order without dropoff", ReasonInvalidProblem)
		}
		if !info.PickedUp && !seen[id.String()+string(Pickup)] {
			return fmt.Errorf("%s: unpicked order without pickup", ReasonInvalidProblem)
		}
	}
	if p.Capacity < len(p.Orders) {
		return fmt.Errorf("%s: %d orders for capacity %d", ReasonOverCapacity, len(p.Orders), p.Capacity)
	}
	return nil
}

func (p Problem) params() Params {
	d := DefaultParams()
	q := p.Params
	if q.MaxDetour <= 0 {
		q.MaxDetour = d.MaxDetour
	}
	if q.DetourFraction <= 0 {
		q.DetourFraction = d.DetourFraction
	}
	if q.MaxExactStops <= 0 {
		q.MaxExactStops = d.MaxExactStops
	}
	return q
}

// simulate walks a sequence. It checks only sequence shape, precedence and
// capacity; commitments are checked by Evaluate against Baseline/FIFO.
func (p Problem) simulate(seq []int) (Plan, error) {
	n := len(p.Stops)
	used := make([]bool, n)
	picked := map[uuid.UUID]bool{}
	load := 0
	for id, info := range p.Orders {
		if info.PickedUp {
			picked[id] = true
			if inSeq(p, seq, id) {
				load++
			}
		}
	}
	if load > p.Capacity {
		return Plan{}, ErrCapacity
	}
	pl := Plan{Sequence: append([]int(nil), seq...), Arrival: map[uuid.UUID]time.Time{}}
	cur, t := 0, int64(0)
	for _, s := range seq {
		if s < 0 || s >= n || used[s] {
			return Plan{}, ErrSequence
		}
		used[s] = true
		st := p.Stops[s]
		t += p.Durations[cur][s+1]
		pl.DistanceM += p.Distances[cur][s+1]
		cur = s + 1
		info := p.Orders[st.OrderID]
		switch st.Kind {
		case Pickup:
			picked[st.OrderID] = true
			load++
			if load > p.Capacity {
				return Plan{}, ErrCapacity
			}
			if info.ReadyAt != nil {
				at := p.Now.Add(time.Duration(t) * time.Second)
				if w := at.Sub(*info.ReadyAt); w > 0 {
					pl.FoodWaitS += int64(w / time.Second)
				}
			}
		case Dropoff:
			if !picked[st.OrderID] {
				return Plan{}, ErrPrecedence
			}
			arr := p.Now.Add(time.Duration(t) * time.Second)
			pl.Arrival[st.OrderID] = arr
			if late := arr.Sub(info.Promise); late > 0 {
				pl.LateS += int64(late / time.Second)
			}
			load--
		}
		t += int64(st.Service / time.Second)
	}
	pl.DurationS = t
	q := p.params()
	pl.Objective = float64(pl.DurationS) + q.FoodWaitWeight*float64(pl.FoodWaitS) + q.LatenessWeight*float64(pl.LateS) + float64(pl.DistanceM)*1e-6
	return pl, nil
}

func inSeq(p Problem, seq []int, id uuid.UUID) bool {
	for _, s := range seq {
		if s >= 0 && s < len(p.Stops) && p.Stops[s].OrderID == id {
			return true
		}
	}
	return false
}

// baselineSeq is the current plan (existing stops in order) and fifoSeq the
// current plan with the new order appended.
func (p Problem) baselineSeq() []int {
	seq := make([]int, len(p.Stops)-2)
	for i := range seq {
		seq[i] = i
	}
	return seq
}

func (p Problem) fifoSeq() []int {
	seq := make([]int, len(p.Stops))
	for i := range seq {
		seq[i] = i
	}
	return seq
}

// Allowed is the extra delay an existing order may receive relative to its
// baseline arrival: min(MaxDetour, DetourFraction × remaining planned time).
func (p Problem) Allowed(baselineArrival time.Time) time.Duration {
	q := p.params()
	rem := baselineArrival.Sub(p.Now)
	if rem < 0 {
		rem = 0
	}
	a := time.Duration(float64(rem) * q.DetourFraction)
	if a > q.MaxDetour {
		a = q.MaxDetour
	}
	return a
}

// Direct is when the new order would be dropped off if this rider served it
// alone, straight from the start point (no other stops).
func (p Problem) Direct() time.Time {
	n := len(p.Stops)
	t := p.Durations[0][n-1] + int64(p.Stops[n-2].Service/time.Second) + p.Durations[n-1][n]
	return p.Now.Add(time.Duration(t) * time.Second)
}

// Deadline is the latest acceptable dropoff time for order id given the
// baseline plan: an existing order gets min(baseline+Allowed, max(promise,
// baseline)), so an on-time order is never pushed past its promise and a late
// one is never delayed further; the new order gets max(promise, Direct() +
// MaxDetour), so batching may not delay it by more than MaxDetour beyond
// what this rider could do alone (excessive detours are rejected).
func (p Problem) Deadline(id uuid.UUID, baseline Plan) time.Time {
	info := p.Orders[id]
	if info.New {
		d := p.Direct().Add(p.params().MaxDetour)
		if info.Promise.After(d) {
			d = info.Promise
		}
		return d
	}
	b := baseline.Arrival[id]
	d := b.Add(p.Allowed(b))
	keep := info.Promise
	if b.After(keep) {
		keep = b
	}
	if keep.Before(d) {
		d = keep
	}
	return d
}

// BaselinePlan evaluates the rider's current plan without the new order.
func (p Problem) BaselinePlan() (Plan, error) {
	if err := p.Validate(); err != nil {
		return Plan{}, err
	}
	return p.simulate(p.baselineSeq())
}

// Evaluate checks seq against every hard constraint and returns its plan.
// Baseline and FIFO are computed from the problem itself.
func Evaluate(p Problem, seq []int) (Plan, error) {
	if err := p.Validate(); err != nil {
		return Plan{}, err
	}
	base, err := p.simulate(p.baselineSeq())
	if err != nil {
		return Plan{}, fmt.Errorf("baseline plan: %w", err)
	}
	fifo, err := p.simulate(p.fifoSeq())
	if err != nil {
		return Plan{}, fmt.Errorf("fifo plan: %w", err)
	}
	_ = fifo
	return p.check(seq, base)
}

func (p Problem) check(seq []int, base Plan) (Plan, error) {
	if len(seq) != len(p.Stops) {
		return Plan{}, ErrSequence
	}
	pl, err := p.simulate(seq)
	if err != nil {
		return Plan{}, err
	}
	for id, info := range p.Orders {
		arr := pl.Arrival[id]
		if arr.After(p.Deadline(id, base)) {
			switch {
			case info.New:
				return Plan{}, ErrNewLate
			case arr.After(info.Promise) && !base.Arrival[id].After(info.Promise):
				return Plan{}, ErrPromise
			default:
				return Plan{}, ErrDetour
			}
		}
	}
	return pl, nil
}

// Solve finds the feasible sequence with the smallest objective; ties break
// on the lexicographically smallest sequence (deterministic).
func Solve(p Problem) Result {
	if err := p.Validate(); err != nil {
		reason := ReasonInvalidProblem
		if strings.HasPrefix(err.Error(), ReasonOverCapacity) {
			reason = ReasonOverCapacity
		}
		return Result{Reason: reason}
	}
	base, err := p.simulate(p.baselineSeq())
	if err != nil {
		return Result{Reason: ReasonInvalidProblem}
	}
	fifo, err := p.simulate(p.fifoSeq())
	if err != nil {
		return Result{Reason: ReasonOverCapacity}
	}
	res := Result{Baseline: base, FIFO: fifo}
	var best *Plan
	consider := func(seq []int) {
		res.Evaluated++
		pl, err := p.check(seq, base)
		if err != nil {
			return
		}
		if best == nil || pl.Objective < best.Objective-1e-9 ||
			(math.Abs(pl.Objective-best.Objective) <= 1e-9 && lexLess(pl.Sequence, best.Sequence)) {
			c := pl
			best = &c
		}
	}
	n := len(p.Stops)
	if n <= p.params().MaxExactStops {
		permute(p, consider)
	} else {
		insertions(n, consider)
	}
	if best == nil {
		res.Reason = ReasonNoFeasiblePlan
		return res
	}
	res.Feasible, res.Best = true, *best
	res.MarginalS = best.DurationS - base.DurationS
	res.MarginalM = best.DistanceM - base.DistanceM
	return res
}

// permute enumerates sequences where every pickup precedes its dropoff.
func permute(p Problem, visit func([]int)) {
	n := len(p.Stops)
	pickupOf := make([]int, n) // dropoff index -> its pickup index or -1
	for i := range pickupOf {
		pickupOf[i] = -1
	}
	for i, s := range p.Stops {
		if s.Kind != Dropoff {
			continue
		}
		for j, t := range p.Stops {
			if t.Kind == Pickup && t.OrderID == s.OrderID {
				pickupOf[i] = j
			}
		}
	}
	used := make([]bool, n)
	seq := make([]int, 0, n)
	var rec func()
	rec = func() {
		if len(seq) == n {
			visit(seq)
			return
		}
		for i := 0; i < n; i++ {
			if used[i] || (pickupOf[i] >= 0 && !used[pickupOf[i]]) {
				continue
			}
			used[i] = true
			seq = append(seq, i)
			rec()
			seq = seq[:len(seq)-1]
			used[i] = false
		}
	}
	rec()
}

// insertions keeps stops 0..n-3 in order and inserts the new pickup (n-2)
// at position i and the new dropoff (n-1) at position j > i.
func insertions(n int, visit func([]int)) {
	m := n - 2
	for i := 0; i <= m; i++ {
		for j := i + 1; j <= m+1; j++ {
			seq := make([]int, 0, n)
			k := 0
			for pos := 0; pos < n; pos++ {
				switch pos {
				case i:
					seq = append(seq, n-2)
				case j:
					seq = append(seq, n-1)
				default:
					seq = append(seq, k)
					k++
				}
			}
			visit(seq)
		}
	}
}

func lexLess(a, b []int) bool {
	for i := range a {
		if i >= len(b) {
			return false
		}
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// HeuristicMatrix builds a deterministic matrix: Haversine × roadFactor for
// distance, at speedMPS for duration (rounded up), the same leg model as the
// live ETA (eta.TravelSeconds).
func HeuristicMatrix(points []geo.Point, roadFactor, speedMPS float64) (dur, dist [][]int64) {
	n := len(points)
	dur, dist = make([][]int64, n), make([][]int64, n)
	for i := range points {
		dur[i], dist[i] = make([]int64, n), make([]int64, n)
		for j := range points {
			if i == j {
				continue
			}
			m := geo.HaversineMeters(points[i], points[j]) * roadFactor
			dist[i][j] = int64(math.Ceil(m))
			dur[i][j] = int64(math.Ceil(m / speedMPS))
		}
	}
	return dur, dist
}

// Points returns the matrix points: start followed by every stop.
func Points(start geo.Point, stops []Stop) []geo.Point {
	pts := make([]geo.Point, 0, len(stops)+1)
	pts = append(pts, start)
	for _, s := range stops {
		pts = append(pts, s.Point)
	}
	return pts
}

// SortedOrders returns the problem's order ids in ascending order (stable
// iteration for evidence).
func (p Problem) SortedOrders() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(p.Orders))
	for id := range p.Orders {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids
}
