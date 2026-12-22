//go:build integration

package postgres_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/infrastructure/jobs"
)

// Graceful worker shutdown (P3-05 gap): cancelling Run's context stops new
// leases but lets in-flight handlers FINISH and be acked, instead of
// cancelling them mid-transaction (rollback + retry with backoff). The
// handler context stays bounded by the lease.
func TestWorkerShutdownDrainsInFlightJobs(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	inflight, queued := f.order(t), f.order(t)
	for _, o := range []uuid.UUID{inflight, queued} {
		if _, err := f.pool.Exec(ctx, `INSERT INTO dispatch_jobs (id, dedup_key, type, order_id, run_at) VALUES ($1,$2,'AUTO_CANCEL_UNPAID',$3,$4)`,
			uuid.New(), "drain:"+o.String(), o, time.Now().Add(map[bool]time.Duration{true: -time.Second, false: time.Hour}[o == inflight])); err != nil {
			t.Fatal(err)
		}
	}
	started, release := make(chan struct{}), make(chan struct{})
	var handlerCtxErr atomic.Value
	var runs atomic.Int32
	w := &jobs.Worker{Queue: &jobs.Queue{Pool: f.pool}, Concurrency: 1, Poll: 20 * time.Millisecond, Lease: 10 * time.Second,
		Handlers: map[string]jobs.Handler{"AUTO_CANCEL_UNPAID": func(hctx context.Context, j jobs.Job) error {
			runs.Add(1)
			close(started)
			<-release
			handlerCtxErr.Store(hctx.Err() != nil)
			return hctx.Err()
		}}}
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- w.Run(runCtx) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("job never started")
	}
	stop() // SIGTERM while the job is in flight
	// The queued job becomes due now: a stopped worker must not lease it.
	if _, err := f.pool.Exec(ctx, `UPDATE dispatch_jobs SET run_at = clock_timestamp() WHERE order_id=$1`, queued); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("Run returned before the in-flight job finished")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the in-flight job finished")
	}
	if c, _ := handlerCtxErr.Load().(bool); c {
		t.Fatal("in-flight handler context was cancelled by shutdown (job rolled back instead of drained)")
	}
	var st string
	if err := f.pool.QueryRow(ctx, `SELECT state FROM dispatch_jobs WHERE order_id=$1`, inflight).Scan(&st); err != nil || st != "DONE" {
		t.Fatalf("in-flight job state %q (%v), want DONE", st, err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT state FROM dispatch_jobs WHERE order_id=$1`, queued).Scan(&st); err != nil || st != "QUEUED" {
		t.Fatalf("job leased after shutdown: state %q (%v)", st, err)
	}
	if runs.Load() != 1 {
		t.Fatalf("handler runs = %d", runs.Load())
	}
}
