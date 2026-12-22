// Package jobs is the durable PostgreSQL job queue (design §7.2, D02).
//
// Protocol: business transactions Enqueue jobs with a deterministic dedup key.
// Workers Lease due jobs in a short, separate transaction (FOR UPDATE SKIP
// LOCKED), run the business handler in its own transaction(s), then Ack or
// Retry conditionally on the lease token. A worker that lost its lease cannot
// ack/retry, and handlers are idempotent, so at-least-once execution never
// duplicates business effects (I13). No job row is held while business locks
// are acquired.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Job types (CHECK constraint in migrations/0003_jobs.sql).
const (
	TypeDispatchOrder        = "DISPATCH_ORDER"
	TypeExpireOffer          = "EXPIRE_OFFER"
	TypeRefund               = "REFUND"
	TypeAutoCancelUnpaid     = "AUTO_CANCEL_UNPAID"
	TypeAutoCancelUnaccepted = "AUTO_CANCEL_UNACCEPTED"
	TypeOfflineRevoke        = "OFFLINE_REVOKE"
)

// NewJob describes a job to enqueue inside a business transaction.
type NewJob struct {
	DedupKey  string
	Type      string
	OrderID   *uuid.UUID
	ReceiptID *uuid.UUID
	OfferID   *uuid.UUID
	// ExpectedGeneration fences dispatch work to one order generation.
	ExpectedGeneration *int64
	// RunAfter delays the job relative to the DB clock; zero means now.
	RunAfter time.Duration
	// RunAt, when set, is the absolute due time (e.g. an offer deadline read
	// from the same transaction) and takes precedence over RunAfter.
	RunAt *time.Time
}

// Enqueue inserts a job; an existing job with the same dedup key wins (the
// insert is a no-op). Returns whether a new row was created.
func Enqueue(ctx context.Context, tx pgx.Tx, j NewJob) (bool, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO dispatch_jobs (id, dedup_key, type, order_id, receipt_id, offer_id, expected_generation, run_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, coalesce($8, clock_timestamp() + make_interval(secs => $9)))
		ON CONFLICT (dedup_key) DO NOTHING`,
		uuid.New(), j.DedupKey, j.Type, j.OrderID, j.ReceiptID, j.OfferID, j.ExpectedGeneration, j.RunAt, j.RunAfter.Seconds())
	if err != nil {
		return false, fmt.Errorf("enqueue %s: %w", j.DedupKey, err)
	}
	return tag.RowsAffected() == 1, nil
}

// Job is a leased job.
type Job struct {
	ID         uuid.UUID
	DedupKey   string
	Type       string
	OrderID    *uuid.UUID
	ReceiptID  *uuid.UUID
	OfferID    *uuid.UUID
	Generation *int64 // expected_generation
	Attempts   int    // including the current attempt
	MaxAttempt int
	LeaseToken uuid.UUID
	// DueLag is how long the job had been due when it was leased (DB clock;
	// observability only).
	DueLag time.Duration
}

// Queue leases and settles jobs.
type Queue struct{ Pool *pgxpool.Pool }

// Lease claims up to limit due jobs of the given types: QUEUED with run_at in
// the past, or RUNNING whose lease expired (crashed worker). Each claim gets a
// fresh lease token.
func (q *Queue) Lease(ctx context.Context, types []string, limit int, lease time.Duration) ([]Job, error) {
	var out []Job
	err := pgx.BeginFunc(ctx, q.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			WITH due AS (
				SELECT id FROM dispatch_jobs
				WHERE type = ANY($1)
				  AND ((state = 'QUEUED' AND run_at <= clock_timestamp())
				    OR (state = 'RUNNING' AND lease_until < clock_timestamp()))
				ORDER BY run_at
				LIMIT $2
				FOR UPDATE SKIP LOCKED
			)
			UPDATE dispatch_jobs j
			SET state = 'RUNNING', lease_token = gen_random_uuid(),
			    lease_until = clock_timestamp() + make_interval(secs => $3),
			    attempts = j.attempts + 1, updated_at = clock_timestamp()
			FROM due WHERE j.id = due.id
			RETURNING j.id, j.dedup_key, j.type, j.order_id, j.receipt_id, j.offer_id, j.expected_generation, j.attempts, j.max_attempts, j.lease_token,
			          greatest(extract(epoch FROM clock_timestamp() - j.run_at), 0)::float8`,
			types, limit, lease.Seconds())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var j Job
			var lag float64
			if err := rows.Scan(&j.ID, &j.DedupKey, &j.Type, &j.OrderID, &j.ReceiptID, &j.OfferID, &j.Generation, &j.Attempts, &j.MaxAttempt, &j.LeaseToken, &lag); err != nil {
				return err
			}
			j.DueLag = time.Duration(lag * float64(time.Second))
			out = append(out, j)
		}
		return rows.Err()
	})
	return out, err
}

// ErrLeaseLost means another worker now owns the job; the caller must not
// assume its settle took effect.
var ErrLeaseLost = errors.New("job lease lost")

// Ack marks a job DONE if this worker still holds the lease.
func (q *Queue) Ack(ctx context.Context, j Job) error {
	tag, err := q.Pool.Exec(ctx, `
		UPDATE dispatch_jobs SET state='DONE', completed_at=clock_timestamp(), lease_token=NULL, lease_until=NULL,
		       updated_at=clock_timestamp(), last_error=NULL
		WHERE id=$1 AND state='RUNNING' AND lease_token=$2`, j.ID, j.LeaseToken)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	return nil
}

// Retry requeues the job after delay, or marks it DEAD once attempts are
// exhausted (or when permanent is true).
func (q *Queue) Retry(ctx context.Context, j Job, delay time.Duration, cause error, permanent bool) error {
	msg := ""
	if cause != nil {
		msg = cause.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
	}
	tag, err := q.Pool.Exec(ctx, `
		UPDATE dispatch_jobs
		SET state = CASE WHEN $4 OR attempts >= max_attempts THEN 'DEAD' ELSE 'QUEUED' END,
		    run_at = clock_timestamp() + make_interval(secs => $3),
		    lease_token = NULL, lease_until = NULL, last_error = $5, updated_at = clock_timestamp()
		WHERE id=$1 AND state='RUNNING' AND lease_token=$2`, j.ID, j.LeaseToken, delay.Seconds(), permanent, msg)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	return nil
}

// Defer requeues the job after delay without counting the attempt as a
// failure. It is used for normal backlog (no free rider yet, an expiry job
// that ran early): such waits must never drive a job to DEAD (design §7.2).
func (q *Queue) Defer(ctx context.Context, j Job, delay time.Duration, reason string) error {
	if len(reason) > 1000 {
		reason = reason[:1000]
	}
	tag, err := q.Pool.Exec(ctx, `
		UPDATE dispatch_jobs
		SET state = 'QUEUED', run_at = clock_timestamp() + make_interval(secs => $3),
		    attempts = greatest(attempts - 1, 0),
		    lease_token = NULL, lease_until = NULL, last_error = $4, updated_at = clock_timestamp()
		WHERE id=$1 AND state='RUNNING' AND lease_token=$2`, j.ID, j.LeaseToken, delay.Seconds(), reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	return nil
}
