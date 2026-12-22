//go:build integration

package integration

import (
	"context"
	"testing"
)

// The old helper treated a continuously re-deferred queue as a failure after
// 50 iterations. This scenario keeps enough capacity for every order, injects
// new due work after the first worker batch, and proves the worker drains both
// the original and newly-created work without a lost wake or starvation.
func TestDrainLivenessWithWorkArrivingDuringDrain(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	for i := 0; i < 10; i++ {
		r := s.addRider(t, 10)
		s.mustPing(t, r, east(float64(300+i)))
	}
	initial := s.readyOrders(t, w, 60)
	if _, err := s.worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	injected := s.readyOrder(t, w)
	for i := 0; i < 100 && count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE state IN ('QUEUED','RUNNING') AND run_at <= clock_timestamp()`) > 0; i++ {
		if _, err := s.worker.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if pending := count(t, s, `SELECT count(*) FROM offers WHERE state='PENDING'`); pending != len(initial)+1 {
		t.Fatalf("drain lost or starved work: pending=%d want=%d injected=%s", pending, len(initial)+1, injected)
	}
	if due := count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE state IN ('QUEUED','RUNNING') AND run_at <= clock_timestamp()`); due != 0 {
		t.Fatalf("due jobs remain after draining: %d", due)
	}
}
