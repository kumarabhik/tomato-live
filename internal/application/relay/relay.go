// Package relay publishes committed outbox events (design §14; ROADMAP
// P2-03). Every order event and its outbox row are inserted in the same
// business transaction (insertEvent). The relay leases unpublished rows with
// SKIP LOCKED, publishes a notification, and marks the row published only
// while it still holds the lease.
//
// Delivery is at-least-once: a crash after publishing and before the mark
// republishes the same event_id after the lease expires. Notifications are
// hints. Consumers (the SSE gateway) never apply payloads; they re-read the
// canonical order and send only versions newer than they have sent, so
// duplicates and reordering have no visible effect. Redis Pub/Sub is not the
// durable authority: PostgreSQL order_events is.
package relay

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Event is one leased outbox row (payload not needed by subscribers).
type Event struct {
	EventID       uuid.UUID
	OrderID       *uuid.UUID
	EventSeq      *int64
	PublicVersion *int64
	Type          string
	Attempts      int
	LeaseToken    uuid.UUID
}

// ErrLeaseLost means another relay owns the row now.
var ErrLeaseLost = errors.New("outbox lease lost")

// Store is the PostgreSQL side.
type Store interface {
	Lease(ctx context.Context, limit int, lease time.Duration) ([]Event, error)
	MarkPublished(ctx context.Context, ev Event) error
	// Retry releases the lease so the row is retried after delay.
	Retry(ctx context.Context, ev Event, delay time.Duration, cause string) error
}

// Publisher sends one notification (Redis PUBLISH).
type Publisher interface {
	Publish(ctx context.Context, ev Event) error
}

// Logger is the minimal logging port.
type Logger interface {
	Warn(msg string, args ...any)
}

// Service relays outbox rows.
type Service struct {
	Store       Store
	Publisher   Publisher
	Log         Logger
	BatchSize   int           // default 100
	Concurrency int           // default 8
	Lease       time.Duration // default 10 s
}

// RetryDelay is the capped backoff after a failed publish.
func RetryDelay(attempts int) time.Duration {
	d := 200 * time.Millisecond
	for i := 1; i < attempts && d < 5*time.Second; i++ {
		d *= 2
	}
	return min(d, 5*time.Second)
}

// RunOnce relays one batch and returns how many rows it leased.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	batch, conc, lease := s.BatchSize, s.Concurrency, s.Lease
	if batch <= 0 {
		batch = 100
	}
	if conc <= 0 {
		conc = 8
	}
	if lease <= 0 {
		lease = 10 * time.Second
	}
	evs, err := s.Store.Lease(ctx, batch, lease)
	if err != nil {
		return 0, fmt.Errorf("lease outbox: %w", err)
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for _, ev := range evs {
		wg.Add(1)
		sem <- struct{}{}
		go func(ev Event) {
			defer wg.Done()
			defer func() { <-sem }()
			s.relay(ctx, ev)
		}(ev)
	}
	wg.Wait()
	return len(evs), nil
}

func (s *Service) relay(ctx context.Context, ev Event) {
	if err := s.Publisher.Publish(ctx, ev); err != nil {
		if rerr := s.Store.Retry(ctx, ev, RetryDelay(ev.Attempts), err.Error()); rerr != nil && !errors.Is(rerr, ErrLeaseLost) && s.Log != nil {
			s.Log.Warn("outbox retry not recorded", "event_id", ev.EventID, "err", rerr)
		}
		if s.Log != nil {
			s.Log.Warn("outbox publish failed; will retry", "event_id", ev.EventID, "attempts", ev.Attempts, "err", err)
		}
		return
	}
	if err := s.Store.MarkPublished(ctx, ev); err != nil && !errors.Is(err, ErrLeaseLost) && s.Log != nil {
		// Published but not marked: the row is republished after the lease
		// expires (at-least-once); consumers deduplicate by version.
		s.Log.Warn("outbox mark failed after publish", "event_id", ev.EventID, "err", err)
	}
}
