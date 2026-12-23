package redisx

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	appsurge "tomatolive/internal/application/surge"
)

// Surge snapshot keys (P4-02). Ephemeral, always with a TTL (Redis runs
// noeviction), and never authoritative: losing them only disables the
// optional surge ordering until the next tick.
const (
	surgeSnapshotKey = "surge:snapshot"
	surgeTickKey     = "surge:tick"
)

// SurgeSnapshots implements surge.Snapshots.
type SurgeSnapshots struct {
	Client *redis.Client
}

// Load returns the latest snapshot, if any.
func (s *SurgeSnapshots) Load(ctx context.Context) (appsurge.Snapshot, bool, error) {
	b, err := s.Client.Get(ctx, surgeSnapshotKey).Bytes()
	if errors.Is(err, redis.Nil) {
		return appsurge.Snapshot{}, false, nil
	}
	if err != nil {
		return appsurge.Snapshot{}, false, err
	}
	var snap appsurge.Snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return appsurge.Snapshot{}, false, nil // unreadable (e.g. older format): start over
	}
	return snap, true, nil
}

// Save stores the snapshot with a TTL.
func (s *SurgeSnapshots) Save(ctx context.Context, snap appsurge.Snapshot, ttl time.Duration) error {
	b, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return s.Client.Set(ctx, surgeSnapshotKey, b, ttl).Err()
}

// TryTick lets exactly one worker aggregate per interval (SET NX PX). This
// is coordination for an optional, idempotent computation only.
func (s *SurgeSnapshots) TryTick(ctx context.Context, ttl time.Duration) (bool, error) {
	return s.Client.SetNX(ctx, surgeTickKey, "1", ttl).Result()
}
