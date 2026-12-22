package redisx

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/location"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/presence"
)

// SessKey caches the rider's current durable session epoch (design §6, D11).
func SessKey(rider uuid.UUID) string { return "sess:" + rider.String() }

// SessionTTL bounds the epoch cache; a miss re-hydrates from PostgreSQL.
const SessionTTL = 24 * time.Hour

// ingestScript validates the session epoch and sequence, then atomically
// updates presence (heartbeat), the latest sample and, for trustworthy fixes,
// the GEO indexes and the good-position timestamp. Rejected samples refresh
// nothing. Presence time is Redis server time, never the device clock.
//
// KEYS: 1 geo(scope) 2 presence(scope) 3 loc(rider) 4 sess(rider) 5 geo(global)
// ARGV: 1 rider 2 lng 3 lat 4 scope 5 mode(strict|legacy) 6 token epoch
//
//	7 seq 8 retention_s 9 good(1|0)
var ingestScript = redis.NewScript(`
local sess = redis.call('HMGET', KEYS[4], 'epoch', 'pending')
if not sess[1] or sess[2] == '1' then
  return {0, 'SESSION_UNKNOWN'}
end
local cur = tonumber(sess[1])
local strict = ARGV[5] == 'strict'
if strict then
  if tonumber(ARGV[6]) ~= cur then
    return {0, 'STALE_SESSION'}
  end
  local last = redis.call('HMGET', KEYS[3], 'epoch', 'seq')
  if last[1] and last[2] and tonumber(last[1]) == cur and tonumber(ARGV[7]) <= tonumber(last[2]) then
    return {0, 'STALE_SEQUENCE'}
  end
elseif cur > 0 then
  return {0, 'SESSION_REQUIRED'}
end
local t = redis.call('TIME')
local ms = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
redis.call('ZADD', KEYS[2], ms, ARGV[1])
redis.call('HSET', KEYS[3], 'hb_ms', ms, 'scope', ARGV[4], 'real_ping', '1', 'source', 'ping', 'epoch', cur)
if strict then
  redis.call('HSET', KEYS[3], 'seq', ARGV[7])
end
if ARGV[9] == '1' then
  redis.call('GEOADD', KEYS[1], ARGV[2], ARGV[3], ARGV[1])
  redis.call('GEOADD', KEYS[5], ARGV[2], ARGV[3], ARGV[1])
  redis.call('HSET', KEYS[3], 'lat', ARGV[3], 'lng', ARGV[2], 'good_ms', ms, 'observed_ms', ms)
end
redis.call('EXPIRE', KEYS[3], tonumber(ARGV[8]))
return {1, ms}
`)

// activateScript monotonically installs an epoch: it never lowers a cached
// epoch, clears the activation-in-progress marker and refreshes the TTL.
// KEYS: 1 sess ; ARGV: 1 epoch 2 ttl_s
var activateScript = redis.NewScript(`
local n = tonumber(ARGV[1])
local cur = redis.call('HGET', KEYS[1], 'epoch')
if cur and tonumber(cur) > n then n = tonumber(cur) end
redis.call('HSET', KEYS[1], 'epoch', n)
redis.call('HDEL', KEYS[1], 'pending')
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[2]))
return n
`)

// sweepScript removes a rider from the GEO indexes only if its heartbeat is
// still at or before the cutoff (compare-and-remove: a concurrent fresh ping
// is never deleted). Presence and the latest sample are retained.
// KEYS: 1 presence 2 geo(scope) 3 geo(global) ; ARGV: 1 member 2 cutoff_ms
var sweepScript = redis.NewScript(`
local sc = redis.call('ZSCORE', KEYS[1], ARGV[1])
if sc and tonumber(sc) <= tonumber(ARGV[2]) then
  redis.call('ZREM', KEYS[2], ARGV[1])
  redis.call('ZREM', KEYS[3], ARGV[1])
  return 1
end
return 0
`)

// Location is the Redis adapter for rider pings, session cache, presence
// reads and nearest-rider search.
type Location struct{ Client *redis.Client }

// Ingest runs the atomic ingest script.
func (l *Location) Ingest(ctx context.Context, in location.IngestInput) (location.IngestResult, error) {
	mode, good := "legacy", "0"
	if in.Strict {
		mode = "strict"
	}
	if in.Good {
		good = "1"
	}
	v, err := ingestScript.Run(ctx, l.Client,
		[]string{GeoKey(in.Scope), PresenceKey(in.Scope), LocKey(in.RiderID), SessKey(in.RiderID), GeoKey(location.GlobalScope)},
		in.RiderID.String(), fmtFloat(in.Point.Lng), fmtFloat(in.Point.Lat), in.Scope, mode,
		in.Epoch, in.Seq, int(LocRetention.Seconds()), good).Slice()
	if err != nil {
		return location.IngestResult{}, fmt.Errorf("location ingest: %w", err)
	}
	if len(v) != 2 {
		return location.IngestResult{}, errors.New("location ingest: malformed script reply")
	}
	if ok, _ := v[0].(int64); ok == 1 {
		ms, _ := v[1].(int64)
		return location.IngestResult{Accepted: true, ServerMS: ms}, nil
	}
	reason, _ := v[1].(string)
	return location.IngestResult{Reason: reason}, nil
}

// MarkSessionPending flags an activation in progress: strict pings fail closed
// until ActivateEpoch (or a SQL hydrate) clears it.
func (l *Location) MarkSessionPending(ctx context.Context, rider uuid.UUID) error {
	_, err := l.Client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, SessKey(rider), "pending", "1")
		p.Expire(ctx, SessKey(rider), SessionTTL)
		return nil
	})
	return err
}

// ActivateEpoch monotonically installs epoch and returns the cached value.
func (l *Location) ActivateEpoch(ctx context.Context, rider uuid.UUID, epoch int64) (int64, error) {
	return activateScript.Run(ctx, l.Client, []string{SessKey(rider)}, epoch, int(SessionTTL.Seconds())).Int64()
}

// Now returns the Redis server clock in ms.
func (l *Location) Now(ctx context.Context) (int64, error) {
	t, err := l.Client.Time(ctx).Result()
	if err != nil {
		return 0, err
	}
	return t.UnixMilli(), nil
}

// Samples reads the latest sample for each rider plus the Redis clock, in one
// round trip. Riders with no record are returned as Known=false (UNKNOWN).
func (l *Location) Samples(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	out := make(map[uuid.UUID]presence.Sample, len(ids))
	var tcmd *redis.TimeCmd
	cmds := make([]*redis.SliceCmd, len(ids))
	_, err := l.Client.Pipelined(ctx, func(p redis.Pipeliner) error {
		tcmd = p.Time(ctx)
		for i, id := range ids {
			cmds[i] = p.HMGet(ctx, LocKey(id), "hb_ms", "good_ms", "lat", "lng", "real_ping", "scope")
		}
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("read samples: %w", err)
	}
	now := tcmd.Val().UnixMilli()
	for i, id := range ids {
		f := cmds[i].Val()
		s := presence.Sample{}
		if len(f) == 6 && f[0] != nil {
			s.Known = true
			s.HeartbeatMS = parseInt(f[0])
			s.GoodMS = parseInt(f[1])
			s.Lat, s.Lng = parseFloat(f[2]), parseFloat(f[3])
			s.RealPing = str(f[4]) == "1"
			s.Scope = str(f[5])
		}
		out[id] = s
	}
	return out, now, nil
}

// Nearby returns riders in scope within radiusKm of p, nearest first, at most
// limit. Members that are not UUIDs are skipped.
func (l *Location) Nearby(ctx context.Context, scope string, p geo.Point, radiusKm float64, limit int) ([]dispatch.Nearby, error) {
	locs, err := l.Client.GeoSearchLocation(ctx, GeoKey(scope), &redis.GeoSearchLocationQuery{
		GeoSearchQuery: redis.GeoSearchQuery{Longitude: p.Lng, Latitude: p.Lat, Radius: radiusKm, RadiusUnit: "km",
			Sort: "ASC", Count: limit},
		WithDist: true,
	}).Result()
	if err != nil {
		return nil, fmt.Errorf("geo search: %w", err)
	}
	out := make([]dispatch.Nearby, 0, len(locs))
	for _, g := range locs {
		id, err := uuid.Parse(g.Name)
		if err != nil {
			continue
		}
		out = append(out, dispatch.Nearby{RiderID: id, DistM: g.Dist * 1000})
	}
	return out, nil
}

// SweepResult counts sweeper effects.
type SweepResult struct {
	Scopes      int
	GeoRemoved  int
	Expired     int64 // presence entries older than LocRetention dropped
	ScannedKeys int
}

// Sweep removes riders whose heartbeat is at least presence.OfflineAfter old
// from the GEO indexes (compare-and-remove), across every scope. Presence
// entries and latest samples are kept for LocRetention (24h) so known-offline
// evidence outlives the 600s revoke grace (design §6.1, D12).
func (l *Location) Sweep(ctx context.Context, batch int) (SweepResult, error) {
	var res SweepResult
	now, err := l.Now(ctx)
	if err != nil {
		return res, err
	}
	cutoff := now - presence.OfflineAfter.Milliseconds()
	retain := now - LocRetention.Milliseconds()
	iter := l.Client.Scan(ctx, 0, "presence:{*}:last_seen", 100).Iterator()
	for iter.Next(ctx) {
		key := iter.Val()
		res.ScannedKeys++
		scope, ok := scopeOfPresenceKey(key)
		if !ok {
			continue
		}
		res.Scopes++
		members, err := l.Client.ZRangeByScore(ctx, key, &redis.ZRangeBy{Min: "-inf",
			Max: strconv.FormatInt(cutoff, 10), Count: int64(batch)}).Result()
		if err != nil {
			return res, err
		}
		for _, m := range members {
			n, err := sweepScript.Run(ctx, l.Client, []string{key, GeoKey(scope), GeoKey(location.GlobalScope)}, m, cutoff).Int()
			if err != nil {
				return res, err
			}
			res.GeoRemoved += n
		}
		n, err := l.Client.ZRemRangeByScore(ctx, key, "-inf", "("+strconv.FormatInt(retain, 10)).Result()
		if err != nil {
			return res, err
		}
		res.Expired += n
	}
	return res, iter.Err()
}

func scopeOfPresenceKey(k string) (string, bool) {
	const pre, suf = "presence:{", "}:last_seen"
	if !strings.HasPrefix(k, pre) || !strings.HasSuffix(k, suf) || len(k) <= len(pre)+len(suf) {
		return "", false
	}
	return k[len(pre) : len(k)-len(suf)], true
}

func fmtFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func str(v any) string {
	s, _ := v.(string)
	return s
}

func parseInt(v any) int64 {
	n, _ := strconv.ParseInt(str(v), 10, 64)
	return n
}

func parseFloat(v any) float64 {
	f, _ := strconv.ParseFloat(str(v), 64)
	return f
}
