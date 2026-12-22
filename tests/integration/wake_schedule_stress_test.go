//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Many wakes scheduling from the SAME candidate list at the same instant must
// each take a DIFFERENT not-yet-due job while enough exist (one freed slot,
// one scheduled order). Regression for the EvalPlanQual race in
// WakeStore.Schedule where the "not yet due" preference lived only in
// ORDER BY. Repeated rounds widen the interleaving window.
func TestConcurrentWakeSchedulesNeverShareAJob(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	const n, rounds = 12, 6
	for round := 0; round < rounds; round++ {
		orders := s.readyOrders(t, w, n)
		s.deferAll(t)
		riders := make([]uuid.UUID, n)
		for i := range riders {
			riders[i] = s.addRider(t, 1).ID
			if _, err := s.pool.Exec(ctx, `INSERT INTO wake_events (id, source_key, rider_id, scope, release_reason)
				VALUES ($1, $2, $3, 'stress', 'RECONNECT')`, uuid.New(), "stress:"+uuid.NewString(), riders[i]); err != nil {
				t.Fatal(err)
			}
		}
		var jobs []uuid.UUID
		rows, err := s.pool.Query(ctx, `SELECT id FROM dispatch_jobs WHERE order_id = ANY($1) AND state='QUEUED' AND type='DISPATCH_ORDER'`, orders)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			jobs = append(jobs, id)
		}
		rows.Close()
		if len(jobs) != n {
			t.Fatalf("round %d: %d queued jobs, want %d", round, len(jobs), n)
		}
		evs, err := s.wstore.Lease(ctx, n, 30*time.Second)
		if err != nil || len(evs) != n {
			t.Fatalf("round %d: lease %d wakes: %v", round, len(evs), err)
		}
		errs := make([]error, n)
		barrier(n, func(i int) { _, errs[i] = s.wstore.Schedule(ctx, evs[i], jobs, time.Second, false) })
		for _, e := range errs {
			if e != nil {
				t.Fatal(e)
			}
		}
		eq(t, "every wake scheduled a distinct job", count(t, s,
			`SELECT count(DISTINCT scheduled_job_id) FROM wake_events WHERE scope='stress' AND state='CONSUMED' AND scheduled_job_id = ANY($1)`, jobs), n)
		// Close the round: the scheduled jobs are now due; dispatch them so
		// the next round starts from an empty queue.
		s.drainJobs(t)
		if _, err := s.pool.Exec(ctx, `UPDATE wake_events SET scope='stress-done' WHERE scope='stress'`); err != nil {
			t.Fatal(err)
		}
	}
	assertP1Invariants(t, s)
}
