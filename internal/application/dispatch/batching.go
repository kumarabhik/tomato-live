package dispatch

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/batching"
	"tomatolive/internal/domain/batch"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/domain/geo"
)

// PlanStop is one active stop of a rider's plan (unlocked hint).
type PlanStop struct {
	ID      uuid.UUID
	OrderID uuid.UUID
	Kind    batch.Kind
	Point   geo.Point
}

// OrderCommit is the commitment of an order already on a rider's plan.
type OrderCommit struct {
	Promise  time.Time
	ReadyAt  *time.Time
	PickedUp bool
}

// RiderPlan is a rider's plan at RouteVersion (one consistent snapshot).
type RiderPlan struct {
	RouteVersion int64
	// Capacity is the rider's physical capacity minus live RESERVED claims
	// that have no stops yet (pending offers occupy a slot too).
	Capacity int
	Stops    []PlanStop
	Orders   map[uuid.UUID]OrderCommit
}

// NewOrderInfo is the order being dispatched.
type NewOrderInfo struct {
	Pickup, Dropoff geo.Point
	Promise         time.Time
	ReadyAt         *time.Time
}

// BatchReader is the PostgreSQL side of the batching policy (unlocked).
type BatchReader interface {
	BatchContext(ctx context.Context, orderID uuid.UUID, riders []uuid.UUID) (NewOrderInfo, map[uuid.UUID]RiderPlan, error)
}

// ProposalStop is one stop of a proposed sequence. Existing stops carry
// their route_stops id; the new order's two stops have New=true.
type ProposalStop struct {
	StopID  *uuid.UUID `json:"stop_id,omitempty"`
	OrderID uuid.UUID  `json:"order_id"`
	Kind    string     `json:"kind"`
	New     bool       `json:"new,omitempty"`
}

// Proposal is a planned stop sequence for one offer. It is only a proposal:
// the reservation transaction stores it only if the rider's route_version
// still equals BaseRouteVersion, and the accept transaction applies it only
// if the version still matches then (otherwise the baseline FIFO plan).
type Proposal struct {
	BaseRouteVersion int64
	Stops            []ProposalStop
	Engine           string
	Metrics          map[string]any
}

// BatchPolicy is the optional route-aware batching policy (FEATURE_BATCHING,
// P5-01..P5-03, ADR D38). With Service.Batching nil — the default and the
// evaluator baseline — none of this runs.
//
// For the nearest candidates (within WindowM of the nearest, at most
// MaxCandidates) it plans the new order into each rider's current route and
// ranks them (untried before tried, as the baseline) by marginal route time
// plus CustomerWeight × the new order's planned delivery time. Riders whose route cannot absorb the order within
// the bounds are dropped for this attempt. Candidates outside the window keep
// their baseline order after the planned ones. No candidate is ever added,
// and every reservation still uses the same transaction and constraints.
type BatchPolicy struct {
	Reader         BatchReader
	Planner        *batching.Policy
	WindowM        float64       // default 2000
	MaxCandidates  int           // default 8
	AgeGuard       time.Duration // default 90 s: older orders use strict nearest + FIFO
	CustomerWeight float64       // default 0.5
	PickupDwell    time.Duration // stop service times (live ETA's dwell)
	DropoffDwell   time.Duration
	Observe        func(result string)
	Now            func() time.Time
}

func (b *BatchPolicy) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b *BatchPolicy) observe(r string) {
	if b.Observe != nil {
		b.Observe(r)
	}
}

type batchChoice struct {
	BaselineRank int
	Proposal     *Proposal // nil for a rider with no active stops
	Ev           map[string]any
}

// rerank returns the candidates in batching order, the per-rider choices
// and the evidence common to this dispatch. Any failure returns the input
// unchanged ("degraded"): the optional policy never blocks a dispatch.
func (b *BatchPolicy) rerank(ctx context.Context, oc OrderContext, orderID uuid.UUID, cands []dom.Candidate) ([]dom.Candidate, map[uuid.UUID]batchChoice, map[string]any) {
	ev := map[string]any{"policy": "batching"}
	now := b.now()
	ageGuard := b.AgeGuard
	if ageGuard <= 0 {
		ageGuard = 90 * time.Second
	}
	if oc.ReadyAt == nil || now.Sub(*oc.ReadyAt) >= ageGuard {
		ev["result"] = "age_guard"
		b.observe("age_guard")
		return cands, nil, ev
	}
	ev["order_age_s"] = int64(now.Sub(*oc.ReadyAt).Seconds())
	if len(cands) == 0 {
		ev["result"] = "no_candidate"
		return cands, nil, ev
	}
	window, maxN := b.WindowM, b.MaxCandidates
	if window <= 0 {
		window = 2000
	}
	if maxN <= 0 {
		maxN = 8
	}
	w := b.CustomerWeight
	if w <= 0 {
		w = 0.5
	}
	nearest := cands[0].ExactM
	for _, c := range cands {
		if c.ExactM < nearest {
			nearest = c.ExactM
		}
	}
	var considered, rest []int
	for i, c := range cands {
		if len(considered) < maxN && c.ExactM <= nearest+window && c.Sample.Known && c.Sample.GoodMS > 0 {
			considered = append(considered, i)
		} else {
			rest = append(rest, i)
		}
	}
	if len(considered) == 0 {
		ev["result"] = "no_fix"
		b.observe("unchanged")
		return cands, nil, ev
	}
	ids := make([]uuid.UUID, len(considered))
	for k, i := range considered {
		ids[k] = cands[i].RiderID
	}
	nw, plans, err := b.Reader.BatchContext(ctx, orderID, ids)
	if err != nil {
		ev["result"] = "degraded_context"
		b.observe("degraded")
		return cands, nil, ev
	}
	type scored struct {
		idx   int
		tried bool
		score float64
	}
	var keep []scored
	choice := map[uuid.UUID]batchChoice{}
	rejected, batched := 0, 0
	for _, i := range considered {
		c := cands[i]
		rp, ok := plans[c.RiderID]
		if !ok {
			rest = append(rest, i) // no plan row: baseline position, no proposal
			continue
		}
		prob, stopIDs := b.problem(now, orderID, nw, rp)
		start := geo.Point{Lat: c.Sample.Lat, Lng: c.Sample.Lng}
		d := b.Planner.Plan(ctx, start, prob)
		cev := map[string]any{"engine": d.Engine, "matrix": d.MatrixSource, "solve_ms": d.SolveTime.Milliseconds(),
			"existing_orders": len(rp.Orders)}
		if d.Fallback != "" {
			cev["fallback"] = d.Fallback
		}
		if !d.Feasible {
			rejected++
			cev["result"] = d.Reason
			choice[c.RiderID] = batchChoice{BaselineRank: i + 1, Ev: cev}
			continue
		}
		arrival := d.Plan.Arrival[orderID]
		score := float64(d.MarginalS) + w*arrival.Sub(now).Seconds()
		cev["marginal_s"], cev["marginal_m"], cev["eta_s"] = d.MarginalS, d.MarginalM, int64(arrival.Sub(now).Seconds())
		cev["score_s"] = int64(score + 0.5)
		var prop *Proposal
		if len(rp.Stops) > 0 {
			batched++
			seq := make([]ProposalStop, len(d.Plan.Sequence))
			types := make([]string, len(d.Plan.Sequence))
			for k, s := range d.Plan.Sequence {
				st := prob.Stops[s]
				ps := ProposalStop{OrderID: st.OrderID, Kind: string(st.Kind)}
				if s < len(stopIDs) {
					id := stopIDs[s]
					ps.StopID = &id
				} else {
					ps.New = true
				}
				seq[k] = ps
				t := "other"
				if ps.New {
					t = "this"
				}
				types[k] = t + "_" + string(st.Kind)
			}
			cev["sequence"] = types // stop kinds only: no other customer's data
			prop = &Proposal{BaseRouteVersion: rp.RouteVersion, Stops: seq, Engine: d.Engine, Metrics: map[string]any{
				"marginal_s": d.MarginalS, "marginal_m": d.MarginalM, "eta_s": int64(arrival.Sub(now).Seconds()),
				"matrix": d.MatrixSource, "fallback": d.Fallback, "solve_ms": d.SolveTime.Milliseconds()}}
		}
		choice[c.RiderID] = batchChoice{BaselineRank: i + 1, Proposal: prop, Ev: cev}
		keep = append(keep, scored{idx: i, tried: c.Avail.Tried, score: score})
	}
	sort.SliceStable(keep, func(x, y int) bool {
		if keep[x].tried != keep[y].tried {
			return !keep[x].tried // untried riders stay ahead of tried ones (baseline rule)
		}
		if keep[x].score != keep[y].score {
			return keep[x].score < keep[y].score
		}
		return keep[x].idx < keep[y].idx
	})
	sort.Ints(rest)
	out := make([]dom.Candidate, 0, len(keep)+len(rest))
	changed := false
	for k, s := range keep {
		out = append(out, cands[s.idx])
		if s.idx != k {
			changed = true
		}
	}
	for _, i := range rest {
		out = append(out, cands[i])
	}
	if rejected > 0 {
		changed = true
	}
	ev["planned"], ev["rejected"], ev["with_route"] = len(keep), rejected, batched
	switch {
	case changed:
		ev["result"] = "reordered"
		b.observe("reordered")
	default:
		ev["result"] = "unchanged"
		b.observe("unchanged")
	}
	return out, choice, ev
}

// problem maps a rider plan + the new order to a planner problem. The
// returned ids are the route_stops ids of the existing stops (same indices).
func (b *BatchPolicy) problem(now time.Time, orderID uuid.UUID, nw NewOrderInfo, rp RiderPlan) (batch.Problem, []uuid.UUID) {
	prob := batch.Problem{Now: now, Capacity: rp.Capacity, Orders: map[uuid.UUID]batch.OrderInfo{}}
	ids := make([]uuid.UUID, 0, len(rp.Stops))
	for _, s := range rp.Stops {
		svc := b.DropoffDwell
		if s.Kind == batch.Pickup {
			svc = b.PickupDwell
		}
		prob.Stops = append(prob.Stops, batch.Stop{OrderID: s.OrderID, Kind: s.Kind, Point: s.Point, Service: svc})
		ids = append(ids, s.ID)
	}
	for id, oc := range rp.Orders {
		prob.Orders[id] = batch.OrderInfo{Promise: oc.Promise, ReadyAt: oc.ReadyAt, PickedUp: oc.PickedUp}
	}
	prob.Orders[orderID] = batch.OrderInfo{Promise: nw.Promise, ReadyAt: nw.ReadyAt, New: true}
	prob.Stops = append(prob.Stops,
		batch.Stop{OrderID: orderID, Kind: batch.Pickup, Point: nw.Pickup, Service: b.PickupDwell},
		batch.Stop{OrderID: orderID, Kind: batch.Dropoff, Point: nw.Dropoff, Service: b.DropoffDwell})
	return prob, ids
}
