// Package redisx is the Redis adapter: client, presence and GEO keys.
package redisx

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/eval"

	"tomatolive/internal/observability"
)

// Key layout (design §6). Scope is a cohort ("c:<uuid>") or "default".
func GeoKey(scope string) string      { return "geo:{" + scope + "}:riders" }
func PresenceKey(scope string) string { return "presence:{" + scope + "}:last_seen" }
func LocKey(rider uuid.UUID) string   { return "loc:" + rider.String() }

// LocRetention keeps last-seen evidence well beyond the 600s revoke grace.
const LocRetention = 24 * time.Hour

// New builds a client with bounded timeouts without contacting Redis.
func New(url string) (*redis.Client, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	opt.DialTimeout = 3 * time.Second
	opt.ReadTimeout = 2 * time.Second
	opt.WriteTimeout = 2 * time.Second
	c := redis.NewClient(opt)
	c.AddHook(observability.RedisHook{}) // command counts, failures, latency
	return c, nil
}

// Open connects and pings Redis.
func Open(ctx context.Context, url string) (*redis.Client, error) {
	c, err := New(url)
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := c.Ping(pctx).Err(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return c, nil
}

// seedScript atomically writes GEO membership, presence and the latest sample
// for one rider using Redis server time. real_ping=0 marks a seed sample so it
// is never mistaken for a genuinely pinging rider (design §3.2, D08).
// KEYS[1]=geo KEYS[2]=presence KEYS[3]=loc ; ARGV: lng lat rider scope retention_s
var seedScript = redis.NewScript(`
local t = redis.call('TIME')
local ms = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
redis.call('GEOADD', KEYS[1], ARGV[1], ARGV[2], ARGV[3])
redis.call('ZADD', KEYS[2], ms, ARGV[3])
redis.call('HSET', KEYS[3], 'lat', ARGV[2], 'lng', ARGV[1], 'observed_ms', ms, 'hb_ms', ms, 'good_ms', ms, 'real_ping', '0', 'scope', ARGV[4], 'source', 'seed')
redis.call('EXPIRE', KEYS[3], tonumber(ARGV[5]))
return ms
`)

// Presence implements eval.Presence.
type Presence struct{ Client *redis.Client }

// SeedRiders writes seed presence for every rider, pipelined in batches.
func (p *Presence) SeedRiders(ctx context.Context, scope string, riders []eval.RiderSeed) error {
	if err := seedScript.Load(ctx, p.Client).Err(); err != nil {
		return err
	}
	const batch = 200
	for i := 0; i < len(riders); i += batch {
		end := min(i+batch, len(riders))
		cmds, err := p.Client.Pipelined(ctx, func(pl redis.Pipeliner) error {
			for _, r := range riders[i:end] {
				seedScript.EvalSha(ctx, pl,
					[]string{GeoKey(scope), PresenceKey(scope), LocKey(r.ID)},
					strconv.FormatFloat(r.Position.Lng, 'f', -1, 64),
					strconv.FormatFloat(r.Position.Lat, 'f', -1, 64),
					r.ID.String(), scope, int(LocRetention.Seconds()))
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, c := range cmds {
			if c.Err() != nil {
				return c.Err()
			}
		}
	}
	return nil
}

// RemoveRiders deletes presence entries for the given riders (seed cleanup).
func (p *Presence) RemoveRiders(ctx context.Context, scope string, ids []uuid.UUID) error {
	members := make([]any, len(ids))
	keys := make([]string, len(ids))
	for i, id := range ids {
		members[i] = id.String()
		keys[i] = LocKey(id)
	}
	_, err := p.Client.Pipelined(ctx, func(pl redis.Pipeliner) error {
		pl.ZRem(ctx, GeoKey(scope), members...)
		pl.ZRem(ctx, PresenceKey(scope), members...)
		pl.Del(ctx, keys...)
		return nil
	})
	return err
}
