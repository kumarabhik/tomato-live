package worker

import (
	"context"
	"log/slog"
	"time"

	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/observability"
)

// RunSweeper periodically removes riders whose heartbeat is >= 60s old from
// the GEO indexes (compare-and-remove), keeping presence evidence for 24h
// (design §6.1, P1-06). It is bounded per scope and stops with ctx.
func RunSweeper(ctx context.Context, loc *redisx.Location, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		sctx, cancel := context.WithTimeout(ctx, every)
		res, err := loc.Sweep(sctx, 1000)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("presence sweep failed", "err", err)
			}
			continue
		}
		observability.PresenceSwept(int(res.GeoRemoved), int(res.Expired))
		if res.GeoRemoved > 0 || res.Expired > 0 {
			log.Info("presence sweep", "scopes", res.Scopes, "geo_removed", res.GeoRemoved, "presence_expired", res.Expired)
		}
	}
}
