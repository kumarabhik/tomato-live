package batching

import (
	"context"
	"errors"
	"testing"
	"time"

	"tomatolive/internal/domain/batch"
	"tomatolive/internal/domain/batch/batchtest"
	"tomatolive/internal/domain/geo"
)

type fakeEngine struct {
	seq   []int
	err   error
	delay time.Duration
	calls int
}

func (f *fakeEngine) Name() string { return "vroom" }
func (f *fakeEngine) Solve(ctx context.Context, _ batch.Problem) ([]int, error) {
	f.calls++
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return f.seq, f.err
}

type fakeMatrix struct{ err error }

func (f fakeMatrix) Table(_ context.Context, pts []geo.Point) ([][]int64, [][]int64, error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	d, m := batch.HeuristicMatrix(pts, 1, 10)
	return d, m, nil
}

func policy(e Engine, m MatrixSource) (*Policy, map[string]int) {
	seen := map[string]int{}
	return &Policy{Engine: e, Matrix: m, Params: batch.DefaultParams(), RoadFactor: 1, SpeedMPS: 10,
		SolveTimeout: 50 * time.Millisecond, Observe: func(stage, result string, _ time.Duration) { seen[stage+":"+result]++ }}, seen
}

func TestExactPlannerByDefault(t *testing.T) {
	p, start, _, _ := batchtest.Compatible()
	pol, seen := policy(nil, nil)
	d := pol.Plan(context.Background(), start, p)
	if !d.Feasible || d.Engine != "exact" || d.MatrixSource != "heuristic" || d.Fallback != "" {
		t.Fatalf("decision %+v", d)
	}
	if seen["engine:exact"] != 1 || seen["matrix:heuristic"] != 1 {
		t.Fatalf("observations %v", seen)
	}
}

func TestEngineAnswerUsedWhenValid(t *testing.T) {
	p, start, _, _ := batchtest.Compatible()
	e := &fakeEngine{seq: []int{0, 2, 1, 3}}
	pol, _ := policy(e, fakeMatrix{})
	d := pol.Plan(context.Background(), start, p)
	if !d.Feasible || d.Engine != "vroom" || d.MatrixSource != "osrm" {
		t.Fatalf("decision %+v", d)
	}
	if d.MarginalS != d.Plan.DurationS-d.Baseline.DurationS {
		t.Fatal("marginal mismatch")
	}
}

// Unavailable, slow and invalid engines fall back to the exact planner; the
// outcome is the exact optimum, never the engine's bad answer.
func TestEngineFailuresFallBackToExact(t *testing.T) {
	p, start, _, _ := batchtest.Compatible()
	want := batch.Solve(p)
	cases := map[string]struct {
		e        *fakeEngine
		fallback string
	}{
		"unavailable": {&fakeEngine{err: errors.New("connection refused")}, "error"},
		"timeout":     {&fakeEngine{seq: []int{0, 2, 1, 3}, delay: time.Second}, "timeout"},
		"precedence":  {&fakeEngine{seq: []int{1, 0, 2, 3}}, "invalid"},
		"missing":     {&fakeEngine{seq: []int{0, 1}}, "invalid"},
	}
	for name, c := range cases {
		pol, seen := policy(c.e, nil)
		start1 := time.Now()
		d := pol.Plan(context.Background(), start, p)
		if !d.Feasible || d.Engine != "exact" || d.Fallback != c.fallback {
			t.Fatalf("%s: decision engine=%s fallback=%s feasible=%v", name, d.Engine, d.Fallback, d.Feasible)
		}
		if !equal(d.Plan.Sequence, want.Best.Sequence) {
			t.Fatalf("%s: fallback plan %v, want exact %v", name, d.Plan.Sequence, want.Best.Sequence)
		}
		if seen["engine:fallback_"+c.fallback] != 1 {
			t.Fatalf("%s: observations %v", name, seen)
		}
		if time.Since(start1) > 500*time.Millisecond {
			t.Fatalf("%s: solve timeout not enforced", name)
		}
	}
}

// An engine's infeasible verdict is respected (the rider is not batched).
func TestEngineInfeasibleIsRespected(t *testing.T) {
	p, start, _, _ := batchtest.Compatible()
	pol, seen := policy(&fakeEngine{err: ErrInfeasible}, nil)
	d := pol.Plan(context.Background(), start, p)
	if d.Feasible || d.Reason != batch.ReasonNoFeasiblePlan || seen["engine:infeasible"] != 1 {
		t.Fatalf("decision %+v %v", d, seen)
	}
}

// OSRM unavailable: the heuristic matrix is used and labelled.
func TestMatrixFailureUsesHeuristic(t *testing.T) {
	p, start, _, _ := batchtest.Compatible()
	pol, seen := policy(nil, fakeMatrix{err: errors.New("osrm down")})
	d := pol.Plan(context.Background(), start, p)
	if !d.Feasible || d.MatrixSource != "heuristic_fallback" || seen["matrix:heuristic_fallback"] != 1 {
		t.Fatalf("decision %+v %v", d, seen)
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
