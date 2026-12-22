package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/recovery"
)

// RecoveryStore implements recovery.Store. Each repair is one guarded
// INSERT … SELECT with a dedup key, so concurrent reconcilers (one per worker
// process) cannot double-insert. An extra job is harmless: dispatch is fenced
// by generation and live-claim checks under locks, expiry by the guarded
// UPDATE, refunds by the provider idempotency key.
type RecoveryStore struct{ Pool *pgxpool.Pool }

// readyWithoutWork is the shared predicate: a READY+PAID order that nothing
// will ever dispatch (no live claim, no unfinished job for its generation).
const readyWithoutWork = `
	o.status = 'READY' AND o.payment_status = 'PAID'
	AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id = o.id AND c.state IN ('RESERVED','ASSIGNED'))
	AND NOT EXISTS (SELECT 1 FROM dispatch_jobs j WHERE j.order_id = o.id AND j.type = 'DISPATCH_ORDER'
	                AND j.expected_generation = o.dispatch_generation AND j.state IN ('QUEUED','RUNNING'))`

func (s *RecoveryStore) RepairMissingDispatch(ctx context.Context, maxPerGen, limit int) (int, error) {
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO dispatch_jobs (id, dedup_key, type, order_id, expected_generation, run_at)
		SELECT gen_random_uuid(),
		       'reconcile:dispatch:' || o.id || ':' || o.dispatch_generation || ':' || (rc.n + 1),
		       'DISPATCH_ORDER', o.id, o.dispatch_generation, clock_timestamp()
		FROM orders o
		CROSS JOIN LATERAL (SELECT count(*) AS n FROM dispatch_jobs r
		                    WHERE r.order_id = o.id AND r.type = 'DISPATCH_ORDER'
		                      AND r.expected_generation = o.dispatch_generation AND r.dedup_key LIKE 'reconcile:%') rc
		WHERE `+readyWithoutWork+` AND rc.n < $1
		ORDER BY o.ready_at
		LIMIT $2
		ON CONFLICT (dedup_key) DO NOTHING`, maxPerGen, limit)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *RecoveryStore) RepairMissingExpiry(ctx context.Context, limit int) (int, error) {
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO dispatch_jobs (id, dedup_key, type, order_id, offer_id, run_at)
		SELECT gen_random_uuid(),
		       'reconcile:expire:' || f.id || ':' || (SELECT count(*) + 1 FROM dispatch_jobs r WHERE r.offer_id = f.id AND r.type = 'EXPIRE_OFFER'),
		       'EXPIRE_OFFER', f.order_id, f.id, f.expires_at
		FROM offers f
		WHERE f.state = 'PENDING'
		  AND NOT EXISTS (SELECT 1 FROM dispatch_jobs j WHERE j.offer_id = f.id AND j.type = 'EXPIRE_OFFER' AND j.state IN ('QUEUED','RUNNING'))
		ORDER BY f.expires_at
		LIMIT $1
		ON CONFLICT (dedup_key) DO NOTHING`, limit)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *RecoveryStore) OverdueOffers(ctx context.Context, grace time.Duration, limit int) ([]uuid.UUID, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id FROM offers WHERE state = 'PENDING' AND expires_at < clock_timestamp() - make_interval(secs => $1)
		ORDER BY expires_at LIMIT $2`, grace.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (s *RecoveryStore) RepairMissingWakes(ctx context.Context, limit int) (int, error) {
	// Bounded to the last 24 h of releases (older hints are worthless and the
	// I10 SQL check still reports any gap).
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO wake_events (id, source_key, rider_id, scope, claim_id, release_reason)
		SELECT gen_random_uuid(), 'release:' || c.id, c.rider_id,
		       CASE WHEN a.cohort_id IS NULL THEN 'default' ELSE 'c:' || a.cohort_id END, c.id, c.release_reason
		FROM slot_claims c JOIN actors a ON a.id = c.rider_id
		WHERE c.state = 'RELEASED' AND c.released_at > clock_timestamp() - interval '24 hours'
		  AND NOT EXISTS (SELECT 1 FROM wake_events w WHERE w.source_key = 'release:' || c.id)
		ORDER BY c.released_at
		LIMIT $1
		ON CONFLICT DO NOTHING`, limit)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *RecoveryStore) RepairMissingRefunds(ctx context.Context, limit int) (int, error) {
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO dispatch_jobs (id, dedup_key, type, receipt_id, run_at)
		SELECT gen_random_uuid(), 'refund:' || f.receipt_id, 'REFUND', f.receipt_id, clock_timestamp()
		FROM refunds f
		WHERE f.state <> 'COMPLETED'
		  AND NOT EXISTS (SELECT 1 FROM dispatch_jobs j WHERE j.type = 'REFUND' AND j.receipt_id = f.receipt_id)
		LIMIT $1
		ON CONFLICT (dedup_key) DO NOTHING`, limit)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *RecoveryStore) Health(ctx context.Context, overdue time.Duration) (recovery.Health, error) {
	var h recovery.Health
	err := s.Pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM dispatch_jobs WHERE state = 'QUEUED' AND run_at < clock_timestamp() - make_interval(secs => $1)),
		  coalesce((SELECT extract(epoch FROM clock_timestamp() - min(run_at)) FROM dispatch_jobs WHERE state = 'QUEUED' AND run_at <= clock_timestamp()), 0),
		  (SELECT count(*) FROM dispatch_jobs WHERE state = 'RUNNING' AND lease_until < clock_timestamp()),
		  (SELECT count(*) FROM dispatch_jobs WHERE state = 'DEAD'),
		  (SELECT count(*) FROM wake_events WHERE state = 'QUEUED' AND run_at < clock_timestamp() - make_interval(secs => $1)),
		  (SELECT count(*) FROM wake_events WHERE state = 'RUNNING' AND lease_until < clock_timestamp()),
		  (SELECT count(*) FROM wake_events WHERE state = 'DEAD'),
		  (SELECT count(*) FROM orders o WHERE `+readyWithoutWork+`),
		  (SELECT count(*) FROM offers WHERE state = 'PENDING' AND expires_at < clock_timestamp() - make_interval(secs => $1))`,
		overdue.Seconds()).Scan(&h.JobsOverdue, &h.OldestJobLagS, &h.JobLeasesExpired, &h.JobsDead,
		&h.WakesOverdue, &h.WakeLeasesExpired, &h.WakesDead, &h.ReadyWithoutWork, &h.PendingOffersLate)
	return h, err
}
