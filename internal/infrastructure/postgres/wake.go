package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/wake"
	"tomatolive/internal/domain/geo"
)

// WakeStore implements wake.Store. Its transactions touch only wake_events
// and dispatch_jobs rows (the queue), never order/rider business rows with
// locks, so they cannot invert the business lock order (design §7.2).
type WakeStore struct{ Pool *pgxpool.Pool }

func (s *WakeStore) Lease(ctx context.Context, limit int, lease time.Duration) ([]wake.Event, error) {
	rows, err := s.Pool.Query(ctx, `
		WITH due AS (
			SELECT id FROM wake_events
			WHERE (state = 'QUEUED' AND run_at <= clock_timestamp())
			   OR (state = 'RUNNING' AND lease_until < clock_timestamp())
			ORDER BY run_at
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE wake_events w
		SET state = 'RUNNING', lease_token = gen_random_uuid(),
		    lease_until = clock_timestamp() + make_interval(secs => $2), attempts = w.attempts + 1
		FROM due WHERE w.id = due.id
		RETURNING w.id, w.rider_id, w.scope, w.release_reason, w.attempts, w.lease_token`, limit, lease.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (wake.Event, error) {
		var e wake.Event
		err := r.Scan(&e.ID, &e.RiderID, &e.Scope, &e.Reason, &e.Attempts, &e.LeaseToken)
		return e, err
	})
}

func (s *WakeStore) Rider(ctx context.Context, riderID uuid.UUID) (wake.Rider, error) {
	r := wake.Rider{}
	err := s.Pool.QueryRow(ctx, `
		SELECT a.enabled AND rd.service_enabled AND (c.id IS NULL OR c.status = 'READY'), a.cohort_id,
		       rd.capacity - (SELECT count(*) FROM slot_claims sc WHERE sc.rider_id = rd.actor_id AND sc.state IN ('RESERVED','ASSIGNED'))
		FROM riders rd JOIN actors a ON a.id = rd.actor_id
		LEFT JOIN eval_cohorts c ON c.id = a.cohort_id
		WHERE rd.actor_id = $1`, riderID).Scan(&r.Eligible, &r.CohortID, &r.FreeSlots)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	r.Exists = err == nil
	return r, err
}

func (s *WakeStore) Candidates(ctx context.Context, riderID uuid.UUID, cohort *uuid.UUID, p geo.Point, radiusM float64, limit int) ([]uuid.UUID, error) {
	// Bounding box first (index-friendly prefilter), then exact haversine.
	dLat := radiusM / 111_320.0
	cos := math.Cos(p.Lat * math.Pi / 180)
	dLng := 180.0
	if cos > 1e-6 {
		dLng = math.Min(180, radiusM/(111_320.0*cos))
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT j.id
		FROM orders o
		JOIN actors ra ON ra.id = o.restaurant_id
		JOIN dispatch_jobs j ON j.order_id = o.id AND j.type = 'DISPATCH_ORDER'
		     AND j.expected_generation = o.dispatch_generation AND j.state IN ('QUEUED','RUNNING')
		WHERE o.status = 'READY' AND o.payment_status = 'PAID'
		  AND ra.cohort_id IS NOT DISTINCT FROM $1::uuid
		  AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id = o.id AND c.state IN ('RESERVED','ASSIGNED'))
		  AND NOT EXISTS (SELECT 1 FROM slot_claims x WHERE x.order_id = o.id AND x.rider_id = $2::uuid AND x.release_reason = 'OFFLINE_REVOKED')
		  AND o.pickup_lat BETWEEN $3::float8 - $6::float8 AND $3::float8 + $6::float8
		  AND ($7::float8 >= 180 OR o.pickup_lng BETWEEN $4::float8 - $7::float8 AND $4::float8 + $7::float8)
		  AND 2 * 6371008.8 * asin(least(1, sqrt(
		        power(sin(radians(o.pickup_lat - $3::float8) / 2), 2) +
		        cos(radians($3::float8)) * cos(radians(o.pickup_lat)) * power(sin(radians(o.pickup_lng - $4::float8) / 2), 2)))) <= $5::float8
		ORDER BY o.ready_at, o.id
		LIMIT $8`, cohort, riderID, p.Lat, p.Lng, radiusM, dLat, dLng, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (s *WakeStore) Schedule(ctx context.Context, ev wake.Event, jobIDs []uuid.UUID, retryIn time.Duration, final bool) (wake.ScheduleResult, error) {
	var res wake.ScheduleResult
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockWakeLease(ctx, tx, ev); err != nil {
			return err
		}
		// Prefer a job that is not yet due (a due job is already scheduled),
		// then the oldest READY order. Never touch a RUNNING lease.
		//
		// The "not yet due" preference must be a WHERE predicate, not only an
		// ORDER BY key: under READ COMMITTED a row whose locker committed
		// after this statement's snapshot is locked anyway, and PostgreSQL's
		// recheck (EvalPlanQual) re-evaluates WHERE but not ORDER BY. With
		// the preference only in ORDER BY, two concurrent wakes could both
		// "schedule" the same job and leave the second freed slot unserved
		// (CODEX batch-06 race-suite flake of
		// TestConcurrentWakesScheduleDistinctJobs). A due job is taken only
		// when no not-yet-due candidate is lockable.
		err := tx.QueryRow(ctx, `
			SELECT j.id FROM dispatch_jobs j JOIN orders o ON o.id = j.order_id
			WHERE j.id = ANY($1) AND j.state = 'QUEUED' AND j.run_at > clock_timestamp()
			ORDER BY o.ready_at, o.id
			LIMIT 1
			FOR UPDATE OF j SKIP LOCKED`, jobIDs).Scan(&res.JobID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				SELECT j.id FROM dispatch_jobs j JOIN orders o ON o.id = j.order_id
				WHERE j.id = ANY($1) AND j.state = 'QUEUED'
				ORDER BY o.ready_at, o.id
				LIMIT 1
				FOR UPDATE OF j SKIP LOCKED`, jobIDs).Scan(&res.JobID)
		}
		switch {
		case err == nil:
			if _, err := tx.Exec(ctx, `UPDATE dispatch_jobs SET run_at = least(run_at, clock_timestamp()), updated_at = clock_timestamp()
				WHERE id = $1`, res.JobID); err != nil {
				return err
			}
			res.Scheduled = true
			return finishWake(ctx, tx, ev, wake.StateConsumed, "SCHEDULED", &res.JobID, nil)
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		// Nothing lockable: inspect ALL relevant unfinished jobs, including
		// ones locked by other transactions or RUNNING (design §8.1).
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM dispatch_jobs WHERE id = ANY($1) AND state IN ('QUEUED','RUNNING')`,
			jobIDs).Scan(&res.Unfinished); err != nil {
			return err
		}
		switch {
		case res.Unfinished == 0:
			return finishWake(ctx, tx, ev, wake.StateNoEligibleWork, "CANDIDATES_FINISHED", nil, nil)
		case final:
			return finishWake(ctx, tx, ev, wake.StateObsolete, "RETRY_CAP", nil, nil)
		default:
			res.Requeued = true
			return retryWake(ctx, tx, ev, retryIn, "UNFINISHED_WORK", nil)
		}
	})
	return res, err
}

func (s *WakeStore) Finish(ctx context.Context, ev wake.Event, state, reason string, lastErr error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockWakeLease(ctx, tx, ev); err != nil {
			return err
		}
		return finishWake(ctx, tx, ev, state, reason, nil, lastErr)
	})
}

func (s *WakeStore) Retry(ctx context.Context, ev wake.Event, delay time.Duration, reason string, lastErr error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockWakeLease(ctx, tx, ev); err != nil {
			return err
		}
		return retryWake(ctx, tx, ev, delay, reason, lastErr)
	})
}

func lockWakeLease(ctx context.Context, tx pgx.Tx, ev wake.Event) error {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM wake_events WHERE id = $1 AND state = 'RUNNING' AND lease_token = $2 FOR UPDATE`,
		ev.ID, ev.LeaseToken).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return wake.ErrLeaseLost
	}
	return err
}

func errText(err error) *string {
	if err == nil {
		return nil
	}
	m := err.Error()
	if len(m) > 1000 {
		m = m[:1000]
	}
	return &m
}

func finishWake(ctx context.Context, tx pgx.Tx, ev wake.Event, state, reason string, job *uuid.UUID, lastErr error) error {
	_, err := tx.Exec(ctx, `
		UPDATE wake_events SET state = $2, outcome_reason = $3, scheduled_job_id = $4, last_error = coalesce($5, last_error),
		       outcome_at = clock_timestamp(), lease_token = NULL, lease_until = NULL
		WHERE id = $1`, ev.ID, state, reason, job, errText(lastErr))
	if err != nil {
		return fmt.Errorf("finish wake: %w", err)
	}
	return nil
}

func retryWake(ctx context.Context, tx pgx.Tx, ev wake.Event, delay time.Duration, reason string, lastErr error) error {
	_, err := tx.Exec(ctx, `
		UPDATE wake_events SET state = 'QUEUED', run_at = clock_timestamp() + make_interval(secs => $2),
		       outcome_reason = $3, last_error = coalesce($4, last_error), lease_token = NULL, lease_until = NULL
		WHERE id = $1`, ev.ID, delay.Seconds(), reason, errText(lastErr))
	if err != nil {
		return fmt.Errorf("retry wake: %w", err)
	}
	return nil
}

// ReconnectHint commits a coalesced RECONNECT wake for a rider that just
// came back from known-offline or unknown, only if the rider has a free
// slot. At most one unfinished RECONNECT wake exists per rider
// (uq_wake_reconnect_unfinished); a duplicate is a no-op. This is the only
// PostgreSQL write on the location path and it happens on state transitions,
// never on steady-state pings.
func (s *WakeStore) ReconnectHint(ctx context.Context, riderID uuid.UUID, scope string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO wake_events (id, source_key, rider_id, scope, release_reason)
		SELECT $1::uuid, 'reconnect:' || $1::uuid::text, r.actor_id, $3::text, 'RECONNECT'
		FROM riders r
		WHERE r.actor_id = $2::uuid
		  AND r.capacity > (SELECT count(*) FROM slot_claims sc WHERE sc.rider_id = r.actor_id AND sc.state IN ('RESERVED','ASSIGNED'))
		ON CONFLICT DO NOTHING`, uuid.New(), riderID, scope)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
