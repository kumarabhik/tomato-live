package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/relay"
)

// OutboxStore leases and settles outbox rows for the relay (P2-03). These
// transactions touch only outbox rows (queue-level lock, never order rows).
type OutboxStore struct{ Pool *pgxpool.Pool }

// Lease claims up to limit unpublished rows that are not leased (or whose
// lease expired), oldest first, with SKIP LOCKED so relays never block or
// double-lease.
func (s *OutboxStore) Lease(ctx context.Context, limit int, lease time.Duration) ([]relay.Event, error) {
	rows, err := s.Pool.Query(ctx, `
		UPDATE outbox_events o
		SET lease_token = gen_random_uuid(), lease_until = clock_timestamp() + make_interval(secs => $2), attempts = o.attempts + 1
		WHERE o.event_id IN (
			SELECT event_id FROM outbox_events
			WHERE published_at IS NULL AND (lease_until IS NULL OR lease_until < clock_timestamp())
			ORDER BY created_at, event_id
			LIMIT $1
			FOR UPDATE SKIP LOCKED)
		RETURNING o.event_id, o.order_id, o.event_seq, o.public_version, o.type, o.attempts, o.lease_token`, limit, lease.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (relay.Event, error) {
		var e relay.Event
		err := r.Scan(&e.EventID, &e.OrderID, &e.EventSeq, &e.PublicVersion, &e.Type, &e.Attempts, &e.LeaseToken)
		return e, err
	})
}

// MarkPublished settles the row only under the caller's lease.
func (s *OutboxStore) MarkPublished(ctx context.Context, ev relay.Event) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE outbox_events SET published_at = clock_timestamp(), lease_token = NULL, lease_until = NULL
		WHERE event_id = $1 AND lease_token = $2 AND published_at IS NULL`, ev.EventID, ev.LeaseToken)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return relay.ErrLeaseLost
	}
	return nil
}

// Retry keeps the row unpublished and makes it leasable again after delay.
func (s *OutboxStore) Retry(ctx context.Context, ev relay.Event, delay time.Duration, _ string) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE outbox_events SET lease_token = NULL, lease_until = clock_timestamp() + make_interval(secs => $3)
		WHERE event_id = $1 AND lease_token = $2 AND published_at IS NULL`, ev.EventID, ev.LeaseToken, delay.Seconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return relay.ErrLeaseLost
	}
	return nil
}
