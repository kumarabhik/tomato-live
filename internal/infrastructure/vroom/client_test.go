package vroom

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"testing"
	"time"

	"tomatolive/internal/application/batching"
	"tomatolive/internal/domain/batch"
	"tomatolive/internal/domain/batch/batchtest"
)

func fakeVROOM(t *testing.T, status int, body string, delay time.Duration, got *Request) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if got != nil {
			if err := json.Unmarshal(raw, got); err != nil {
				t.Errorf("request is not JSON: %v", err)
			}
		}
		time.Sleep(delay)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The request uses only v1.15.0 features: one open-route vehicle with free
// capacity, shipments for unpicked orders, delivery jobs for picked orders,
// hard delivery windows from the domain deadlines, priority on existing
// orders and our own matrices.
func TestBuildRequestMapsCommitments(t *testing.T) {
	a := batchtest.NewOrder(batchtest.At(300, 0), batchtest.At(3000, 0), 40*time.Minute)
	a.PickedUp = true
	b := batchtest.NewOrder(batchtest.At(350, 50), batchtest.At(3100, 80), 40*time.Minute)
	p, _ := batchtest.Problem(batchtest.At(0, 0), 2, []batchtest.Order{a}, b)
	req, err := BuildRequest(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Vehicles) != 1 || req.Vehicles[0].StartIndex != 0 || req.Vehicles[0].Capacity[0] != 2 {
		t.Fatalf("vehicle %+v", req.Vehicles)
	}
	if len(req.Jobs) != 1 || req.Jobs[0].Delivery[0] != 1 || req.Jobs[0].Priority != 100 {
		t.Fatalf("picked-up order must be a delivery job with priority: %+v", req.Jobs)
	}
	if len(req.Shipments) != 1 || req.Shipments[0].Priority != 0 || req.Shipments[0].Pickup.ID != 2 || req.Shipments[0].Delivery.ID != 3 {
		t.Fatalf("new order shipment: %+v", req.Shipments)
	}
	base, _ := p.BaselinePlan()
	wantA := int64(p.Deadline(a.ID, base).Sub(p.Now) / time.Second)
	if tw := req.Jobs[0].TimeWindows; len(tw) != 1 || tw[0][1] != wantA {
		t.Fatalf("existing deadline window %v, want [0,%d]", tw, wantA)
	}
	if len(req.Matrices["car"].Durations) != 4 {
		t.Fatal("custom matrix missing")
	}
}

func TestSolveMapsSteps(t *testing.T) {
	p, _, _, _ := batchtest.Compatible()
	srv := fakeVROOM(t, 200, `{"code":0,"unassigned":[],"routes":[{"steps":[
		{"type":"start"},{"type":"pickup","id":1},{"type":"pickup","id":3},
		{"type":"delivery","id":2},{"type":"delivery","id":4}]}]}`, 0, nil)
	seq, err := (&Client{BaseURL: srv.URL}).Solve(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{0, 2, 1, 3}; len(seq) != 4 || seq[0] != want[0] || seq[1] != want[1] || seq[2] != want[2] || seq[3] != want[3] {
		t.Fatalf("seq %v", seq)
	}
}

func TestSolveFailures(t *testing.T) {
	p, _, _, _ := batchtest.Compatible()
	cases := map[string]struct {
		status int
		body   string
		infeas bool
	}{
		"unassigned":   {200, `{"code":0,"unassigned":[{"id":3}],"routes":[]}`, true},
		"code":         {200, `{"code":2,"error":"Invalid shipment"}`, false},
		"http":         {500, `{"code":1,"error":"boom"}`, false},
		"garbage":      {200, `nope`, false},
		"two routes":   {200, `{"code":0,"routes":[{"steps":[]},{"steps":[]}]}`, false},
		"id range":     {200, `{"code":0,"routes":[{"steps":[{"type":"pickup","id":9}]}]}`, false},
		"kind":         {200, `{"code":0,"routes":[{"steps":[{"type":"pickup","id":2}]}]}`, false},
		"unknown type": {200, `{"code":0,"routes":[{"steps":[{"type":"break","id":1}]}]}`, false},
	}
	for name, c := range cases {
		srv := fakeVROOM(t, c.status, c.body, 0, nil)
		_, err := (&Client{BaseURL: srv.URL}).Solve(context.Background(), p)
		if err == nil {
			t.Errorf("%s: expected error", name)
		}
		if errors.Is(err, batching.ErrInfeasible) != c.infeas {
			t.Errorf("%s: infeasible=%v, err %v", name, !c.infeas, err)
		}
	}
	slow := fakeVROOM(t, 200, `{"code":0}`, 300*time.Millisecond, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := (&Client{BaseURL: slow.URL}).Solve(ctx, p); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
}

// TestRealVROOMAgreesWithExactPlanner runs only when TEST_VROOM_URL points at
// the pinned upstream image. On random problems every VROOM answer must pass
// the domain validator; feasibility verdicts and route durations are
// compared with the exact enumeration and reported.
func TestRealVROOMAgreesWithExactPlanner(t *testing.T) {
	base := os.Getenv("TEST_VROOM_URL")
	if base == "" {
		t.Skip("TEST_VROOM_URL not set: real VROOM solver not exercised")
	}
	c := &Client{BaseURL: base}
	rng := rand.New(rand.NewPCG(20261223, 38))
	var agree, vroomOnly, exactOnly, bothInfeasible, equalDur, vroomLonger, vroomShorter int
	var lat []time.Duration
	const n = 200
	for i := 0; i < n; i++ {
		p, _ := batchtest.Random(rng)
		exact := batch.Solve(p)
		start := time.Now()
		seq, err := c.Solve(context.Background(), p)
		lat = append(lat, time.Since(start))
		switch {
		case errors.Is(err, batching.ErrInfeasible):
			if exact.Feasible {
				exactOnly++
			} else {
				bothInfeasible++
			}
		case err != nil:
			t.Fatalf("case %d: real VROOM failed: %v", i, err)
		default:
			plan, verr := batch.Evaluate(p, seq)
			if verr != nil {
				t.Fatalf("case %d: VROOM answer fails the domain validator: %v (%v)", i, verr, seq)
			}
			if !exact.Feasible {
				vroomOnly++
				t.Fatalf("case %d: VROOM found a plan the exact enumeration missed", i)
			}
			agree++
			switch {
			case plan.DurationS == exact.Best.DurationS:
				equalDur++
			case plan.DurationS > exact.Best.DurationS:
				vroomLonger++
			default:
				// The exact planner also weighs food waiting and lateness,
				// so a shorter-duration VROOM route can have a worse objective.
				vroomShorter++
				if plan.Objective < exact.Best.Objective-1e-9 {
					t.Fatalf("case %d: VROOM objective %.1f beats the exact optimum %.1f", i, plan.Objective, exact.Best.Objective)
				}
			}
		}
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	t.Logf("VROOM v1.15.0 vs exact on %d random problems: both feasible %d (equal duration %d, VROOM longer %d, VROOM shorter but worse objective %d), both infeasible %d, exact-only feasible %d, VROOM-only %d; latency p50 %s p95 %s max %s",
		n, agree, equalDur, vroomLonger, vroomShorter, bothInfeasible, exactOnly, vroomOnly, lat[n/2], lat[n*95/100], lat[n-1])
}
