// Package batching orchestrates the optional route-aware batching planner
// (FEATURE_BATCHING, ROADMAP P5-01..P5-03, ADR D38). For one rider and one
// new order it obtains a travel matrix (self-hosted OSRM Table when
// configured, otherwise the deterministic heuristic), asks an engine for a
// stop sequence (an unmodified VROOM solver when configured, otherwise the
// exact pure-Go enumeration in domain/batch) and validates the answer with
// domain/batch.Evaluate. Every external answer is an untrusted proposal: an
// error, a timeout or an invalid sequence falls back to the exact planner.
//
// Nothing here touches the database or holds a lock; the dispatch worker
// calls it before the reservation transaction, and the transaction then
// fences the proposal with the rider's route_version.
package batching

import (
	"context"
	"errors"
	"time"

	"tomatolive/internal/domain/batch"
	"tomatolive/internal/domain/geo"
)

// MatrixSource is a road travel matrix provider (osrm.Client.Table).
type MatrixSource interface {
	Table(ctx context.Context, points []geo.Point) (dur, dist [][]int64, err error)
}

// Engine is an external route solver (VROOM). Solve returns a sequence of
// indices into p.Stops, or ErrInfeasible when the solver proves that no
// sequence satisfies the constraints it was given.
type Engine interface {
	Name() string
	Solve(ctx context.Context, p batch.Problem) ([]int, error)
}

// ErrInfeasible is a solver's "no feasible route" answer (not a failure).
var ErrInfeasible = errors.New("solver: no feasible route")

// Policy plans one rider + new order.
type Policy struct {
	Matrix MatrixSource // nil: heuristic matrix only
	Engine Engine       // nil: exact planner only
	Params batch.Params
	// Heuristic matrix model (the live ETA's road factor and speed).
	RoadFactor, SpeedMPS float64
	// SolveTimeout bounds one engine call (default 250 ms).
	SolveTimeout time.Duration
	// Observe receives stage results: ("matrix", "osrm"|"heuristic"|
	// "heuristic_fallback"), ("engine", "exact"|"vroom"|"fallback_error"|
	// "fallback_timeout"|"fallback_invalid"|"infeasible") with durations.
	Observe func(stage, result string, d time.Duration)
}

// Decision is the planning outcome for one rider.
type Decision struct {
	Feasible     bool
	Reason       string
	Plan         batch.Plan
	Baseline     batch.Plan
	MarginalS    int64
	MarginalM    int64
	Engine       string // engine whose sequence was used: exact | vroom
	Fallback     string // why the configured engine's answer was not used
	MatrixSource string // osrm | heuristic | heuristic_fallback
	SolveTime    time.Duration
}

func (p *Policy) observe(stage, result string, d time.Duration) {
	if p.Observe != nil {
		p.Observe(stage, result, d)
	}
}

func (p *Policy) solveTimeout() time.Duration {
	if p.SolveTimeout > 0 {
		return p.SolveTimeout
	}
	return 250 * time.Millisecond
}

// Plan fills prob's matrices from start and the stops, then plans. prob's
// Durations/Distances are ignored on input.
func (p *Policy) Plan(ctx context.Context, start geo.Point, prob batch.Problem) (d Decision) {
	if prob.Params == (batch.Params{}) {
		prob.Params = p.Params
	}
	pts := batch.Points(start, prob.Stops)
	t0 := time.Now()
	if p.Matrix != nil {
		dur, dist, err := p.Matrix.Table(ctx, pts)
		if err == nil {
			prob.Durations, prob.Distances, d.MatrixSource = dur, dist, "osrm"
		} else {
			d.MatrixSource = "heuristic_fallback"
		}
	} else {
		d.MatrixSource = "heuristic"
	}
	if prob.Durations == nil {
		rf, sp := p.RoadFactor, p.SpeedMPS
		if rf <= 0 {
			rf = 1.3
		}
		if sp <= 0 {
			sp = 5
		}
		prob.Durations, prob.Distances = batch.HeuristicMatrix(pts, rf, sp)
	}
	p.observe("matrix", d.MatrixSource, time.Since(t0))

	t1 := time.Now()
	defer func() { d.SolveTime = time.Since(t1) }()
	if p.Engine != nil {
		ectx, cancel := context.WithTimeout(ctx, p.solveTimeout())
		seq, err := p.Engine.Solve(ectx, prob)
		cancel()
		switch {
		case errors.Is(err, ErrInfeasible):
			base, berr := prob.BaselinePlan()
			if berr != nil {
				d.Reason = batch.ReasonInvalidProblem
			} else {
				d.Reason, d.Baseline = batch.ReasonNoFeasiblePlan, base
			}
			d.Engine = p.Engine.Name()
			p.observe("engine", "infeasible", time.Since(t1))
			return d
		case err != nil:
			if errors.Is(err, context.DeadlineExceeded) {
				d.Fallback = "timeout"
			} else {
				d.Fallback = "error"
			}
		default:
			plan, verr := batch.Evaluate(prob, seq)
			if verr == nil {
				base, _ := prob.BaselinePlan()
				d.Feasible, d.Plan, d.Baseline, d.Engine = true, plan, base, p.Engine.Name()
				d.MarginalS, d.MarginalM = plan.DurationS-base.DurationS, plan.DistanceM-base.DistanceM
				p.observe("engine", p.Engine.Name(), time.Since(t1))
				return d
			}
			d.Fallback = "invalid"
		}
		p.observe("engine", "fallback_"+d.Fallback, time.Since(t1))
	}
	r := batch.Solve(prob)
	d.Engine, d.Baseline = "exact", r.Baseline
	if !r.Feasible {
		d.Reason = r.Reason
		if p.Engine == nil {
			p.observe("engine", "infeasible", time.Since(t1))
		}
		return d
	}
	d.Feasible, d.Plan, d.MarginalS, d.MarginalM = true, r.Best, r.MarginalS, r.MarginalM
	if p.Engine == nil {
		p.observe("engine", "exact", time.Since(t1))
	}
	return d
}
