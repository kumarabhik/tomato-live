// Package wake is the durable capacity wake-event consumer (design §8.1,
// ROADMAP P1-16). Every capacity release commits one wake event atomically
// with the release; a fresh reconnect of a rider with a free slot commits a
// coalesced RECONNECT hint. This service leases those events and, for each,
// schedules the oldest eligible waiting order within the freed rider's radius
// and cohort by moving its existing dispatch job's run_at to now.
//
// A wake is a hint, never a reservation: the dispatch job still chooses the
// nearest eligible rider under locks. There is no shared counter. A wake is
// never dropped while relevant work is unfinished (QUEUED or RUNNING, locked
// or not); it is retried with capped backoff instead. The jittered
// no-candidate retry of dispatch jobs (≤ 2 s) remains the polling backstop.
package wake

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/presence"
)

// Event is one leased wake event.
type Event struct {
	ID         uuid.UUID
	RiderID    uuid.UUID
	Scope      string
	Reason     string // release reason or RECONNECT
	Attempts   int    // including this lease
	LeaseToken uuid.UUID
}

// Rider is the freed rider's current durable state.
type Rider struct {
	Exists    bool
	Eligible  bool // actor enabled, service enabled, cohort READY (or none)
	CohortID  *uuid.UUID
	FreeSlots int // capacity minus live claims (a hint; reservation revalidates)
}

// Final outcomes recorded on the event.
const (
	StateConsumed       = "CONSUMED"
	StateNoEligibleWork = "NO_ELIGIBLE_WORK"
	StateObsolete       = "OBSOLETE"
	StateDead           = "DEAD"
)

// ScheduleResult reports what the queue transaction did.
type ScheduleResult struct {
	Scheduled  bool      // a QUEUED job was locked and made due; event CONSUMED
	JobID      uuid.UUID // the scheduled job
	Unfinished int       // candidate jobs still QUEUED/RUNNING (only when !Scheduled)
	Requeued   bool      // event put back to QUEUED for retry (only when !Scheduled)
}

// ErrLeaseLost means another consumer owns the event now.
var ErrLeaseLost = errors.New("wake lease lost")

// Store is the PostgreSQL side.
type Store interface {
	// Lease claims due QUEUED events and RUNNING events whose lease expired.
	Lease(ctx context.Context, limit int, lease time.Duration) ([]Event, error)
	Rider(ctx context.Context, riderID uuid.UUID) (Rider, error)
	// Candidates returns unfinished current-generation DISPATCH_ORDER job ids
	// of READY+PAID orders without a live claim, in the rider's cohort, whose
	// pickup is within radiusM of p, oldest READY first. Orders the rider was
	// revoked from are excluded.
	Candidates(ctx context.Context, riderID uuid.UUID, cohort *uuid.UUID, p geo.Point, radiusM float64, limit int) ([]uuid.UUID, error)
	// Schedule runs the queue transaction: under the event lease, lock one
	// QUEUED candidate job with SKIP LOCKED (preferring one not yet due), set
	// run_at = least(run_at, now) and mark the event CONSUMED. If none can be
	// locked, count candidates still QUEUED/RUNNING; if any, requeue the event
	// after retryIn (or, when final, mark it OBSOLETE RETRY_CAP), otherwise
	// mark it NO_ELIGIBLE_WORK. All in one transaction, so a job changing
	// state between the two checks cannot drop the wake.
	Schedule(ctx context.Context, ev Event, jobIDs []uuid.UUID, retryIn time.Duration, final bool) (ScheduleResult, error)
	// Finish records a final state (OBSOLETE, NO_ELIGIBLE_WORK, DEAD) under
	// the lease.
	Finish(ctx context.Context, ev Event, state, reason string, lastErr error) error
	// Retry requeues the event after delay under the lease.
	Retry(ctx context.Context, ev Event, delay time.Duration, reason string, lastErr error) error
}

// Locator reads rider presence (Redis).
type Locator interface {
	Samples(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error)
}

// Logger is the minimal logging port.
type Logger interface {
	Warn(msg string, args ...any)
}

// Service consumes wake events.
type Service struct {
	Store   Store
	Locator Locator
	Log     Logger
	// RadiusKm is the outermost dispatch search radius (default 10 km).
	RadiusKm float64
	// MaxAttempts bounds retries: errors then become DEAD, waiting for
	// unfinished work or for unknown presence becomes OBSOLETE (RETRY_CAP);
	// polling still covers liveness. Default 25.
	MaxAttempts int
	// Lease is the event lease (default 30 s); BatchSize the events leased
	// per poll (default 16); Concurrency the events processed at once
	// (default 4).
	Lease       time.Duration
	BatchSize   int
	Concurrency int
	// CandidateLimit bounds the candidate snapshot (default 64).
	CandidateLimit int
}

func (s *Service) maxAttempts() int {
	if s.MaxAttempts > 0 {
		return s.MaxAttempts
	}
	return 25
}

// RetryDelay is the capped backoff for an event on its n-th attempt:
// 100 ms doubling, capped at 2 s so a wake never sleeps longer than the
// healthy no-candidate polling bound.
func RetryDelay(attempt int) time.Duration {
	d := 100 * time.Millisecond
	for i := 1; i < attempt && d < 2*time.Second; i++ {
		d *= 2
	}
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

// RunOnce leases one batch and processes it with bounded concurrency. It
// returns the number of events processed.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	lease, batch, conc := s.Lease, s.BatchSize, s.Concurrency
	if lease <= 0 {
		lease = 30 * time.Second
	}
	if batch <= 0 {
		batch = 16
	}
	if conc <= 0 {
		conc = 4
	}
	evs, err := s.Store.Lease(ctx, batch, lease)
	if err != nil {
		return 0, fmt.Errorf("lease wake events: %w", err)
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for _, ev := range evs {
		wg.Add(1)
		sem <- struct{}{}
		go func(ev Event) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.Process(ctx, ev); err != nil && s.Log != nil && !errors.Is(err, ErrLeaseLost) {
				s.Log.Warn("wake event processing failed", "wake_id", ev.ID, "err", err)
			}
		}(ev)
	}
	wg.Wait()
	return len(evs), nil
}

// Process handles one leased event. Business errors never drop the event:
// it is retried, and after MaxAttempts recorded DEAD for the reconciler.
func (s *Service) Process(ctx context.Context, ev Event) error {
	err := s.process(ctx, ev)
	if err == nil || errors.Is(err, ErrLeaseLost) {
		return err
	}
	if ev.Attempts >= s.maxAttempts() {
		if ferr := s.Store.Finish(ctx, ev, StateDead, "ERROR_RETRY_CAP", err); ferr != nil {
			return errors.Join(err, ferr)
		}
		return err
	}
	if rerr := s.Store.Retry(ctx, ev, RetryDelay(ev.Attempts), "ERROR", err); rerr != nil {
		return errors.Join(err, rerr)
	}
	return err
}

func (s *Service) process(ctx context.Context, ev Event) error {
	r, err := s.Store.Rider(ctx, ev.RiderID)
	if err != nil {
		return fmt.Errorf("read rider: %w", err)
	}
	switch {
	case !r.Exists || !r.Eligible:
		return s.Store.Finish(ctx, ev, StateObsolete, "RIDER_INELIGIBLE", nil)
	case r.FreeSlots <= 0:
		// The slot was refilled already (e.g. by polling); nothing to wake.
		return s.Store.Finish(ctx, ev, StateObsolete, "RIDER_FULL", nil)
	}
	smp, now, err := s.Locator.Samples(ctx, []uuid.UUID{ev.RiderID})
	if err != nil {
		return fmt.Errorf("read presence: %w", err) // Redis down: retried, never dropped
	}
	sample := smp[ev.RiderID]
	if ok, why := presence.Dispatchable(sample, now); !ok {
		if why == presence.ReasonUnknown && ev.Attempts < s.maxAttempts() {
			// Missing evidence is not offline: wait boundedly for presence
			// recovery (a fresh ping also emits its own RECONNECT hint).
			return s.Store.Retry(ctx, ev, RetryDelay(ev.Attempts), "RIDER_UNKNOWN", nil)
		}
		// Known offline / stale fix, or unknown past the cap: a later
		// reconnect hint or the polling backstop covers this rider.
		return s.Store.Finish(ctx, ev, StateObsolete, "RIDER_NOT_DISPATCHABLE_"+string(why), nil)
	}
	radius := s.RadiusKm
	if radius <= 0 {
		radius = 10
	}
	limit := s.CandidateLimit
	if limit <= 0 {
		limit = 64
	}
	p := geo.Point{Lat: sample.Lat, Lng: sample.Lng}
	jobs, err := s.Store.Candidates(ctx, ev.RiderID, r.CohortID, p, radius*1000, limit)
	if err != nil {
		return fmt.Errorf("candidates: %w", err)
	}
	if len(jobs) == 0 {
		return s.Store.Finish(ctx, ev, StateNoEligibleWork, "NO_WAITING_ORDER_IN_RADIUS", nil)
	}
	_, err = s.Store.Schedule(ctx, ev, jobs, RetryDelay(ev.Attempts), ev.Attempts >= s.maxAttempts())
	return err
}
