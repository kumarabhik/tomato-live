package worker

import (
	"context"
	"log/slog"
	"time"

	"tomatolive/internal/application/dispatch"
)

// RunRevoker periodically revokes pre-pickup assignments whose rider is known
// offline beyond grace (design §8.2, P1-15). It is a poll over durable state
// (PostgreSQL assignments + Redis presence), not a timer holding state, so a
// restart loses nothing; concurrent workers are safe because Revoke is
// guarded by the exact claim under locks. It stops with ctx.
func RunRevoker(ctx context.Context, d *dispatch.Service, every, grace time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rctx, cancel := context.WithTimeout(ctx, every)
		n, err := d.RevokeOffline(rctx, grace, 200)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("offline revoke scan failed", "err", err)
			}
			continue
		}
		if n > 0 {
			log.Info("offline revoke scan", "revoked", n)
		}
	}
}
