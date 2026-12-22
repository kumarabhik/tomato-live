package worker

import (
	"context"
	"log/slog"
	"time"

	"tomatolive/internal/application/relay"
)

// RunRelay drains the transactional outbox (P2-03) until ctx ends. It polls
// every poll interval and immediately again while batches come back full.
// Delivery is at-least-once: a crash after publish but before the row is
// marked republishes it once the lease expires; consumers deduplicate by
// public version and always re-read PostgreSQL.
func RunRelay(ctx context.Context, r *relay.Service, poll time.Duration, log *slog.Logger) {
	t := time.NewTicker(poll)
	defer t.Stop()
	for {
		n, err := r.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			log.Warn("outbox relay poll failed", "err", err)
		}
		if n > 0 && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
