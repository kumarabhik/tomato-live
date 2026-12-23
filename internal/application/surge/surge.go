// Package surge is the optional zone demand/supply aggregation use case
// (P4-02, ADR D36). A worker tick reads waiting READY demand and rider slot
// availability from PostgreSQL and rider presence from Redis (outside any
// transaction), folds them into the previous snapshot with bounded
// smoothing, and stores the snapshot in Redis for the admin heatmap and the
// optional surge-aware dispatch policy. Nothing here writes PostgreSQL or
// touches claims, offers or payments; a missing or stale snapshot only turns
// the optional policy back into plain nearest.
package surge

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/presence"
	dom "tomatolive/internal/domain/surge"
)

// SupplyRow is one enabled rider (PostgreSQL view).
type SupplyRow struct {
	RiderID   uuid.UUID
	Scope     string
	FreeSlots int
}

// Store is the PostgreSQL side (read-only).
type Store interface {
	SurgeDemand(ctx context.Context, limit int) ([]dom.DemandOrder, error)
	SurgeSupply(ctx context.Context, limit int) ([]SupplyRow, error)
}

// Presence reads rider samples and the Redis clock.
type Presence interface {
	Samples(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error)
}

// Snapshots persists the latest snapshot and coordinates ticks across
// workers (Redis; ephemeral and non-authoritative).
type Snapshots interface {
	Load(ctx context.Context) (Snapshot, bool, error)
	Save(ctx context.Context, s Snapshot, ttl time.Duration) error
	// TryTick claims the tick for one worker for ttl (SET NX PX).
	TryTick(ctx context.Context, ttl time.Duration) (bool, error)
}

// Snapshot is one aggregation result.
type Snapshot struct {
	Resolution   int            `json:"resolution"`
	ComputedAt   time.Time      `json:"computed_at"` // Redis clock at aggregation
	Zones        []dom.Zone     `json:"zones"`
	Truncated    bool           `json:"truncated"`
	DemandOrders int            `json:"demand_orders_counted"`
	FreeSlots    int            `json:"free_slots_counted"`
	Skipped      dom.Skipped    `json:"skipped"`
	Limits       SnapshotLimits `json:"limits"`
}

// SnapshotLimits records the read bounds used (truncation is reported, never
// hidden).
type SnapshotLimits struct {
	DemandLimit  int  `json:"demand_limit"`
	SupplyLimit  int  `json:"supply_limit"`
	DemandCapped bool `json:"demand_capped"`
	SupplyCapped bool `json:"supply_capped"`
}

// ZoneRatio returns the smoothed ratio of (scope, cell) and whether the zone
// is in the snapshot.
func (s Snapshot) ZoneRatio(scope, cell string) (float64, bool) {
	for _, z := range s.Zones {
		if z.Scope == scope && z.Cell == cell {
			return z.Smoothed, true
		}
	}
	return 0, false
}

// Service runs ticks and serves the current snapshot.
type Service struct {
	Store     Store
	Presence  Presence
	Snapshots Snapshots
	Params    dom.Params
	// Interval between ticks; snapshots older than 3×Interval are stale.
	Interval    time.Duration
	DemandLimit int // default 5000
	SupplyLimit int // default 5000
	// Observe receives each saved snapshot (metrics port).
	Observe func(Snapshot)
	// OnSkip, if set, is called when another worker already holds this
	// interval's tick (Run only).
	OnSkip func()

	mu       sync.Mutex
	cached   Snapshot
	cachedOK bool
	cachedAt time.Time
}

func (s *Service) interval() time.Duration {
	if s.Interval > 0 {
		return s.Interval
	}
	return 10 * time.Second
}

func lim(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// Tick aggregates once if this worker wins the tick. ran is false when
// another worker owns the current interval.
func (s *Service) Tick(ctx context.Context) (snap Snapshot, ran bool, err error) {
	ok, err := s.Snapshots.TryTick(ctx, s.interval()-s.interval()/10)
	if err != nil || !ok {
		return Snapshot{}, false, err
	}
	snap, err = s.Compute(ctx)
	if err != nil {
		return Snapshot{}, true, err
	}
	if err := s.Snapshots.Save(ctx, snap, 3*s.interval()); err != nil {
		return Snapshot{}, true, err
	}
	if s.Observe != nil {
		s.Observe(snap)
	}
	return snap, true, nil
}

// Compute builds the next snapshot from current evidence and the previous
// snapshot (smoothing state); it does not save it.
func (s *Service) Compute(ctx context.Context) (Snapshot, error) {
	dl, sl := lim(s.DemandLimit, 5000), lim(s.SupplyLimit, 5000)
	demand, err := s.Store.SurgeDemand(ctx, dl)
	if err != nil {
		return Snapshot{}, fmt.Errorf("surge demand: %w", err)
	}
	rows, err := s.Store.SurgeSupply(ctx, sl)
	if err != nil {
		return Snapshot{}, fmt.Errorf("surge supply: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		if r.FreeSlots > 0 {
			ids = append(ids, r.RiderID)
		}
	}
	samples, nowMS, err := s.Presence.Samples(ctx, ids)
	if err != nil {
		return Snapshot{}, fmt.Errorf("surge presence: %w", err)
	}
	riders := make([]dom.SupplyRider, len(rows))
	for i, r := range rows {
		riders[i] = dom.SupplyRider{Scope: r.Scope, FreeSlots: r.FreeSlots, Sample: samples[r.RiderID]}
	}
	counts, sk, err := dom.Aggregate(demand, riders, s.Params.Resolution, nowMS)
	if err != nil {
		return Snapshot{}, err
	}
	prev, ok, err := s.Snapshots.Load(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("surge previous snapshot: %w", err)
	}
	if !ok || prev.Resolution != s.Params.Resolution {
		prev = Snapshot{} // resolution changed: restart smoothing
	}
	zones, trunc := dom.Smooth(prev.Zones, counts, s.Params)
	snap := Snapshot{Resolution: s.Params.Resolution, ComputedAt: time.UnixMilli(nowMS).UTC(), Zones: zones, Truncated: trunc,
		Skipped: sk, Limits: SnapshotLimits{DemandLimit: dl, SupplyLimit: sl, DemandCapped: len(demand) >= dl, SupplyCapped: len(rows) >= sl}}
	for _, c := range counts {
		snap.DemandOrders += c.Demand
		snap.FreeSlots += c.Free
	}
	if snap.Zones == nil {
		snap.Zones = []dom.Zone{}
	}
	return snap, nil
}

// Current returns the latest snapshot if it is fresh (younger than
// 3×Interval by the given clock). It is cached in-process for one second so
// dispatch does not read Redis per candidate.
func (s *Service) Current(ctx context.Context, now time.Time) (Snapshot, bool, error) {
	s.mu.Lock()
	if s.cachedOK && now.Sub(s.cachedAt) < time.Second {
		snap := s.cached
		s.mu.Unlock()
		return snap, s.fresh(snap, now), nil
	}
	s.mu.Unlock()
	snap, ok, err := s.Snapshots.Load(ctx)
	if err != nil || !ok {
		return Snapshot{}, false, err
	}
	s.mu.Lock()
	s.cached, s.cachedOK, s.cachedAt = snap, true, now
	s.mu.Unlock()
	return snap, s.fresh(snap, now), nil
}

func (s *Service) fresh(snap Snapshot, now time.Time) bool {
	return now.Sub(snap.ComputedAt) < 3*s.interval()
}

// Run ticks every Interval until ctx ends.
func (s *Service) Run(ctx context.Context, onErr func(error)) {
	t := time.NewTicker(s.interval())
	defer t.Stop()
	for {
		_, ran, err := s.Tick(ctx)
		if err != nil && ctx.Err() == nil && onErr != nil {
			onErr(err)
		}
		if err == nil && !ran && s.OnSkip != nil {
			s.OnSkip()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ZoneView is one heatmap zone.
type ZoneView struct {
	Scope      string  `json:"scope"`
	Cell       string  `json:"cell"`
	Center     *LatLng `json:"center"`
	Demand     int     `json:"demand"`
	FreeSlots  int     `json:"free_slots"`
	Ratio      float64 `json:"ratio"`
	Smoothed   float64 `json:"smoothed_ratio"`
	Level      int     `json:"level"`
	ZeroSupply bool    `json:"zero_supply"`
}

// LatLng is a cell centre.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Heatmap is the admin view of the latest snapshot. It reports facts as of
// the aggregation time and says explicitly when no fresh snapshot exists.
type Heatmap struct {
	Enabled          bool           `json:"enabled"`
	AssignmentPolicy string         `json:"assignment_policy"` // "nearest" or "surge"
	Resolution       int            `json:"resolution"`
	Fresh            bool           `json:"fresh"`
	AsOf             *time.Time     `json:"as_of"`
	AgeSeconds       *float64       `json:"age_seconds"`
	DemandOrders     int            `json:"demand_orders_counted"`
	FreeSlots        int            `json:"free_slots_counted"`
	Skipped          dom.Skipped    `json:"skipped"`
	Truncated        bool           `json:"truncated"`
	Limits           SnapshotLimits `json:"limits"`
	Zones            []ZoneView     `json:"zones"`
}

// Heatmap builds the admin view. assignment reports whether the surge
// dispatch policy is on (FEATURE_SURGE) or only the heatmap.
func (s *Service) Heatmap(ctx context.Context, now time.Time, assignment bool) (Heatmap, error) {
	h := Heatmap{Enabled: true, AssignmentPolicy: "nearest", Resolution: s.Params.Resolution, Zones: []ZoneView{}}
	if assignment {
		h.AssignmentPolicy = "surge"
	}
	snap, ok, err := s.Snapshots.Load(ctx)
	if err != nil || !ok {
		return h, err
	}
	at := snap.ComputedAt
	age := now.Sub(at).Seconds()
	h.AsOf, h.AgeSeconds, h.Fresh = &at, &age, s.fresh(snap, now)
	h.Resolution, h.DemandOrders, h.FreeSlots, h.Skipped, h.Truncated, h.Limits =
		snap.Resolution, snap.DemandOrders, snap.FreeSlots, snap.Skipped, snap.Truncated, snap.Limits
	for _, z := range snap.Zones {
		v := ZoneView{Scope: z.Scope, Cell: z.Cell, Demand: z.Demand, FreeSlots: z.Free, Ratio: z.Ratio,
			Smoothed: z.Smoothed, Level: z.Level, ZeroSupply: z.ZeroSupply}
		if lat, lng, err := dom.CellCenter(z.Cell); err == nil {
			v.Center = &LatLng{lat, lng}
		}
		h.Zones = append(h.Zones, v)
	}
	return h, nil
}
