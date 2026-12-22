package jobs

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Handler executes one job. Returning nil acks it. A *PermanentError marks it
// DEAD immediately; any other error retries with backoff. Handlers must be
// idempotent: a job can run more than once (crash before ack, lease expiry).
type Handler func(ctx context.Context, j Job) error

// PermanentError marks a job that can never succeed (poison/malformed).
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return "permanent: " + e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// DeferError asks the worker to run the job again after Delay without
// counting a failure (normal backlog, early timer).
type DeferError struct {
	Delay  time.Duration
	Reason string
}

func (e *DeferError) Error() string { return "deferred: " + e.Reason }

// Worker leases and runs jobs with bounded concurrency.
type Worker struct {
	Queue       *Queue
	Handlers    map[string]Handler
	Concurrency int           // max jobs in flight (default 8)
	Poll        time.Duration // idle poll interval (default 200ms)
	Lease       time.Duration // lease duration (default 30s)
	Log         *slog.Logger
	// Backoff returns the retry delay for the attempt number (1-based).
	Backoff func(attempt int) time.Duration
}

func (w *Worker) defaults() {
	if w.Concurrency <= 0 {
		w.Concurrency = 8
	}
	if w.Poll <= 0 {
		w.Poll = 200 * time.Millisecond
	}
	if w.Lease <= 0 {
		w.Lease = 30 * time.Second
	}
	if w.Backoff == nil {
		w.Backoff = ExponentialBackoff(time.Second, time.Minute)
	}
	if w.Log == nil {
		w.Log = slog.Default()
	}
}

// ExponentialBackoff doubles from base up to max.
func ExponentialBackoff(base, max time.Duration) func(int) time.Duration {
	return func(attempt int) time.Duration {
		d := base
		for i := 1; i < attempt && d < max; i++ {
			d *= 2
		}
		if d > max {
			d = max
		}
		return d
	}
}

func (w *Worker) types() []string {
	ts := make([]string, 0, len(w.Handlers))
	for t := range w.Handlers {
		ts = append(ts, t)
	}
	return ts
}

// RunOnce leases up to Concurrency due jobs, runs them in parallel and waits.
// It returns the number of jobs leased.
func (w *Worker) RunOnce(ctx context.Context) (int, error) {
	w.defaults()
	batch, err := w.Queue.Lease(ctx, w.types(), w.Concurrency, w.Lease)
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, j := range batch {
		wg.Add(1)
		go func(j Job) {
			defer wg.Done()
			w.run(ctx, j)
		}(j)
	}
	wg.Wait()
	return len(batch), nil
}

func (w *Worker) run(ctx context.Context, j Job) {
	h := w.Handlers[j.Type]
	// Bound each handler by the lease so it cannot outlive its ownership.
	hctx, cancel := context.WithTimeout(ctx, w.Lease)
	err := h(hctx, j)
	cancel()
	// Settle with a context that survives worker shutdown.
	sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer scancel()
	var perm *PermanentError
	var def *DeferError
	switch {
	case err == nil:
		if aerr := w.Queue.Ack(sctx, j); aerr != nil {
			w.Log.Warn("job ack failed (lease lost or db error); job will be re-run idempotently", "job_id", j.ID, "type", j.Type, "err", aerr)
			return
		}
		w.Log.Info("job done", "job_id", j.ID, "type", j.Type, "attempt", j.Attempts)
	case errors.As(err, &def):
		if derr := w.Queue.Defer(sctx, j, def.Delay, def.Reason); derr != nil {
			w.Log.Warn("job defer settle failed", "job_id", j.ID, "err", derr)
		}
		w.Log.Debug("job deferred", "job_id", j.ID, "type", j.Type, "delay", def.Delay.String(), "reason", def.Reason)
	case errors.As(err, &perm):
		_ = w.Queue.Retry(sctx, j, 0, err, true)
		w.Log.Error("job dead (permanent failure)", "job_id", j.ID, "type", j.Type, "err", err)
	default:
		delay := w.Backoff(j.Attempts)
		if rerr := w.Queue.Retry(sctx, j, delay, err, false); rerr != nil {
			w.Log.Warn("job retry settle failed", "job_id", j.ID, "err", rerr)
		}
		w.Log.Warn("job failed; retrying", "job_id", j.ID, "type", j.Type, "attempt", j.Attempts, "delay", delay.String(), "err", err)
	}
}

// Run polls until ctx is cancelled, then returns after in-flight jobs finish
// (graceful shutdown: no new leases after cancellation).
func (w *Worker) Run(ctx context.Context) error {
	w.defaults()
	for {
		if ctx.Err() != nil {
			return nil
		}
		n, err := w.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			w.Log.Warn("lease failed", "err", err)
		}
		if n == 0 || err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(w.Poll):
			}
		}
	}
}
