package worker

import (
	"context"
	"log/slog"
	"time"

	"tomatolive/internal/application/recovery"
	"tomatolive/internal/application/wake"
)

// RunWaker consumes durable capacity wake events (P1-16) until ctx ends. It
// polls every poll interval and immediately again while batches are full.
// Wake events survive a crash (lease expiry hands them to another worker).
func RunWaker(ctx context.Context, w *wake.Service, poll time.Duration, log *slog.Logger) {
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		n, err := w.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			log.Warn("wake poll failed", "err", err)
		}
		if n > 0 && err == nil {
			continue // more may be due
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunReconciler runs a reconciliation pass every interval (P1-03, P1-18).
// Passes are idempotent, so several worker processes may run it at once.
func RunReconciler(ctx context.Context, r *recovery.Service, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rctx, cancel := context.WithTimeout(ctx, every)
		_, err := r.RunOnce(rctx)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Warn("reconciliation pass failed", "err", err)
		}
	}
}
