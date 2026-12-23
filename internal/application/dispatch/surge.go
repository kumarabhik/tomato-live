package dispatch

import (
	"context"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/location"
	appsurge "tomatolive/internal/application/surge"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/domain/surge"
)

// Workload is a rider's current load and idleness (read only when the
// optional surge policy is on, so the baseline SQL path is unchanged).
type Workload struct {
	Capacity int
	Idle     time.Duration // since the rider's latest reservation
	Never    bool          // no reservation ever
}

// WorkloadReader is the PostgreSQL side of the surge policy.
type WorkloadReader interface {
	Workload(ctx context.Context, riders []uuid.UUID) (map[uuid.UUID]Workload, error)
}

// ZoneSource serves the latest fresh zone snapshot.
type ZoneSource interface {
	Current(ctx context.Context, now time.Time) (appsurge.Snapshot, bool, error)
}

// SurgePolicy is the optional surge-aware ordering (P4-03, FEATURE_SURGE,
// ADR D36). It only reorders the already-eligible candidates of the first
// radius step that had any, inside a bounded distance window; it never adds
// or removes candidates, and every reservation still goes through the same
// PostgreSQL transaction and constraints. With Service.Surge nil (the
// default and the evaluator baseline) none of this code runs.
type SurgePolicy struct {
	Zones      ZoneSource
	Workload   WorkloadReader
	Params     surge.ScoreParams
	Resolution int
	// Observe receives "reordered", "unchanged" or "degraded" per dispatch.
	Observe func(result string)
	Now     func() time.Time
}

func (p *SurgePolicy) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *SurgePolicy) observe(r string) {
	if p.Observe != nil {
		p.Observe(r)
	}
}

// surgeChoice is the per-candidate evidence recorded on the offer.
type surgeChoice struct {
	BaselineRank int
	Score        float64
	Adjustment   float64
}

// rerank returns the candidates in surge order plus evidence keyed by
// rider. On any failure it returns the input unchanged ("degraded"): the
// optional policy can never block or fail a dispatch.
func (p *SurgePolicy) rerank(ctx context.Context, oc OrderContext, cands []dom.Candidate) ([]dom.Candidate, map[uuid.UUID]surgeChoice, map[string]any) {
	ev := map[string]any{"policy": "surge"}
	if len(cands) < 2 {
		p.observe("unchanged")
		ev["result"] = "single_candidate"
		return cands, nil, ev
	}
	ids := make([]uuid.UUID, len(cands))
	for i, c := range cands {
		ids[i] = c.RiderID
	}
	wl, err := p.Workload.Workload(ctx, ids)
	if err != nil {
		p.observe("degraded")
		ev["result"] = "degraded_workload"
		return cands, nil, ev
	}
	now := p.now()
	snap, fresh, err := p.Zones.Current(ctx, now)
	zonesOK := err == nil && fresh
	ev["zones"] = zonesOK
	orderScope := location.ScopeFor(oc.CohortID)
	orderCell, cellErr := surge.Cell(oc.Pickup.Lat, oc.Pickup.Lng, p.Resolution)
	age := p.Params.AgeGuard // unknown READY time: behave exactly as nearest
	if oc.ReadyAt != nil {
		age = now.Sub(*oc.ReadyAt)
	}
	ev["order_age_s"] = int64(age.Seconds())
	opts := make([]surge.Option, len(cands))
	for i, c := range cands {
		w := wl[c.RiderID]
		o := surge.Option{RiderID: c.RiderID, ExactM: c.ExactM, Tried: c.Avail.Tried, Capacity: w.Capacity,
			FreeSlots: c.Avail.FreeSlots, Idle: w.Idle, Never: w.Never}
		if w.Capacity == 0 { // no workload row: no load/idle terms
			o.Capacity, o.Idle, o.Never = c.Avail.FreeSlots, 0, false
		}
		if zonesOK && cellErr == nil {
			riderScope := location.ScopeFor(c.Avail.CohortID)
			if cell, err := surge.Cell(c.Sample.Lat, c.Sample.Lng, p.Resolution); err == nil {
				o.RiderZoneSmoothed, _ = snap.ZoneRatio(riderScope, cell)
				o.SameZone = riderScope == orderScope && cell == orderCell
			}
		}
		opts[i] = o
	}
	scored := surge.Rerank(opts, age, p.Params)
	byID := make(map[uuid.UUID]dom.Candidate, len(cands))
	for _, c := range cands {
		byID[c.RiderID] = c
	}
	out := make([]dom.Candidate, len(scored))
	choice := make(map[uuid.UUID]surgeChoice, len(scored))
	changed := false
	for i, s := range scored {
		out[i] = byID[s.RiderID]
		choice[s.RiderID] = surgeChoice{BaselineRank: s.BaselineRank, Score: s.Score, Adjustment: s.Adjustment}
		if s.BaselineRank != i+1 {
			changed = true
		}
	}
	if changed {
		p.observe("reordered")
		ev["result"] = "reordered"
	} else {
		p.observe("unchanged")
		ev["result"] = "unchanged"
	}
	return out, choice, ev
}
