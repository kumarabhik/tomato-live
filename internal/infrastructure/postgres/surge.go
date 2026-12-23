package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/location"
	appsurge "tomatolive/internal/application/surge"
	dom "tomatolive/internal/domain/surge"
)

// SurgeStore implements surge.Store with plain read-only queries (no locks,
// no writes; P4-02).
type SurgeStore struct {
	Pool *pgxpool.Pool
}

// SurgeDemand returns READY, PAID orders that are still waiting for a rider
// (no live claim), oldest first. Restaurant cohort gives the scope.
func (s *SurgeStore) SurgeDemand(ctx context.Context, limit int) ([]dom.DemandOrder, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT o.pickup_lat, o.pickup_lng, ra.cohort_id
		FROM orders o JOIN actors ra ON ra.id = o.restaurant_id
		WHERE o.status = 'READY' AND o.payment_status = 'PAID'
		  AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id = o.id AND c.state IN ('RESERVED','ASSIGNED'))
		ORDER BY o.ready_at
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dom.DemandOrder
	for rows.Next() {
		var d dom.DemandOrder
		var cohort *uuid.UUID
		if err := rows.Scan(&d.Lat, &d.Lng, &cohort); err != nil {
			return nil, err
		}
		d.Scope, d.Status, d.Waiting = location.ScopeFor(cohort), "READY", true
		out = append(out, d)
	}
	return out, rows.Err()
}

// SurgeSupply returns enabled riders (actor enabled, service enabled, cohort
// READY) with their free physical slots: capacity minus live RESERVED or
// ASSIGNED claims, so occupied and reserved slots are never supply.
func (s *SurgeStore) SurgeSupply(ctx context.Context, limit int) ([]appsurge.SupplyRow, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT r.actor_id, a.cohort_id,
		       r.capacity - (SELECT count(*) FROM slot_claims sc WHERE sc.rider_id = r.actor_id AND sc.state IN ('RESERVED','ASSIGNED'))
		FROM riders r
		JOIN actors a ON a.id = r.actor_id
		LEFT JOIN eval_cohorts c ON c.id = a.cohort_id
		WHERE a.enabled AND r.service_enabled AND (c.id IS NULL OR c.status = 'READY')
		ORDER BY r.actor_id
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []appsurge.SupplyRow
	for rows.Next() {
		var r appsurge.SupplyRow
		var cohort *uuid.UUID
		if err := rows.Scan(&r.RiderID, &cohort, &r.FreeSlots); err != nil {
			return nil, err
		}
		r.Scope = location.ScopeFor(cohort)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Workload implements dispatch.WorkloadReader (surge policy only): capacity
// and time since the rider's latest reservation, by the DB clock.
func (s *DispatchStore) Workload(ctx context.Context, riders []uuid.UUID) (map[uuid.UUID]dispatch.Workload, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT r.actor_id, r.capacity,
		       extract(epoch FROM clock_timestamp() - (SELECT max(sc.reserved_at) FROM slot_claims sc WHERE sc.rider_id = r.actor_id))
		FROM riders r WHERE r.actor_id = ANY($1)`, riders)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[uuid.UUID]dispatch.Workload, len(riders))
	for rows.Next() {
		var id uuid.UUID
		var w dispatch.Workload
		var idle *float64
		if err := rows.Scan(&id, &w.Capacity, &idle); err != nil {
			return nil, err
		}
		if idle == nil {
			w.Never = true
		} else {
			w.Idle = time.Duration(*idle * float64(time.Second))
		}
		out[id] = w
	}
	return out, rows.Err()
}
