// Package recovery is the durable-work reconciler (ROADMAP P1-03 remainder,
// P1-18; design §7.2, §13). Normal operation never depends on it: every
// business mutation writes its job/wake atomically and the queues reclaim
// expired leases. It repairs what a bug, a manual intervention or a crash
// outside those guarantees could leave behind, and reports what operators
// must see (dead work, lag). Every repair is idempotent and revalidated under
// the owning row's lock, so concurrent reconcilers on several workers are
// safe.
package recovery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/jobresult"
)

// Store is the PostgreSQL side. Each Repair* method returns how many rows it
// repaired; each revalidates under the owning row lock before writing.
type Store interface {
	// RepairMissingDispatch enqueues a dispatch job for READY+PAID orders
	// without a live claim, a pending offer or an unfinished DISPATCH_ORDER
	// job for their current generation (missing or DEAD). At most maxPerGen
	// reconciler jobs are ever created per order generation, so a poison
	// order cannot loop forever.
	RepairMissingDispatch(ctx context.Context, maxPerGen, limit int) (int, error)
	// RepairMissingExpiry enqueues an expiry job at the deadline for PENDING
	// offers without an unfinished EXPIRE_OFFER job.
	RepairMissingExpiry(ctx context.Context, limit int) (int, error)
	// OverdueOffers lists PENDING offers whose DB deadline passed more than
	// grace ago (their expiry work is late).
	OverdueOffers(ctx context.Context, grace time.Duration, limit int) ([]uuid.UUID, error)
	// RepairMissingWakes inserts the wake event of a released claim that has
	// none (I10), using the same source key the release would have used.
	RepairMissingWakes(ctx context.Context, limit int) (int, error)
	// RepairMissingRefunds enqueues the refund job of a non-completed refund
	// that has no REFUND job row at all. DEAD refund jobs are reported, not
	// retried automatically (provider failure needs an operator).
	RepairMissingRefunds(ctx context.Context, limit int) (int, error)
	// Health counts backlog, lag, expired leases and dead work.
	Health(ctx context.Context, overdue time.Duration) (Health, error)
}

// Health is the queue picture reported on every pass.
type Health struct {
	JobsOverdue       int     // QUEUED dispatch_jobs due for longer than the overdue threshold
	OldestJobLagS     float64 // seconds the oldest due QUEUED job has waited
	JobLeasesExpired  int     // RUNNING jobs whose lease expired (worker crashed); the queue reclaims them
	JobsDead          int
	WakesOverdue      int
	WakeLeasesExpired int
	WakesDead         int
	ReadyWithoutWork  int // READY+PAID orders without claim/offer/unfinished job (should be 0 after repair)
	PendingOffersLate int // PENDING offers past their deadline by more than the overdue threshold
}

// Expirer runs the real expiry use case for one offer (dispatch.Service).
type Expirer interface {
	Expire(ctx context.Context, offerID uuid.UUID) error
}

// Logger is the minimal logging port.
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
}

// Report is one reconciliation pass.
type Report struct {
	DispatchJobsRequeued int
	ExpiryJobsRequeued   int
	OverdueOffersExpired int
	WakesRestored        int
	RefundJobsRequeued   int
	Before, After        Health
}

// Repaired reports whether the pass changed anything.
func (r Report) Repaired() bool {
	return r.DispatchJobsRequeued+r.ExpiryJobsRequeued+r.OverdueOffersExpired+r.WakesRestored+r.RefundJobsRequeued > 0
}

// Service runs reconciliation passes.
type Service struct {
	Store   Store
	Expirer Expirer
	Log     Logger
	// Limit bounds rows per repair per pass (default 200). OfferGrace is how
	// late an expiry must be before the reconciler expires it itself
	// (default 5 s). Overdue is the lag that counts as overdue (default 30 s).
	// MaxDispatchPerGen caps reconciler-created dispatch jobs per order
	// generation (default 3).
	Limit             int
	OfferGrace        time.Duration
	Overdue           time.Duration
	MaxDispatchPerGen int
}

func (s *Service) defaults() (limit int, grace, overdue time.Duration, perGen int) {
	limit, grace, overdue, perGen = s.Limit, s.OfferGrace, s.Overdue, s.MaxDispatchPerGen
	if limit <= 0 {
		limit = 200
	}
	if grace <= 0 {
		grace = 5 * time.Second
	}
	if overdue <= 0 {
		overdue = 30 * time.Second
	}
	if perGen <= 0 {
		perGen = 3
	}
	return
}

// RunOnce performs one pass. Repairs run in dependency order: expire late
// offers first (their release advances the generation and enqueues the next
// dispatch), then fill missing expiry jobs, missing dispatch jobs, missing
// wakes and refunds.
func (s *Service) RunOnce(ctx context.Context) (Report, error) {
	limit, grace, overdue, perGen := s.defaults()
	var rep Report
	var errs []error
	var err error
	if rep.Before, err = s.Store.Health(ctx, overdue); err != nil {
		return rep, fmt.Errorf("health: %w", err)
	}
	late, err := s.Store.OverdueOffers(ctx, grace, limit)
	if err != nil {
		errs = append(errs, fmt.Errorf("overdue offers: %w", err))
	}
	for _, id := range late {
		err := s.Expirer.Expire(ctx, id)
		var def *jobresult.DeferError
		switch {
		case err == nil:
			rep.OverdueOffersExpired++
		case errors.As(err, &def):
			// Not due by the DB clock after all (clock read raced): fine.
		default:
			errs = append(errs, fmt.Errorf("expire %s: %w", id, err))
		}
	}
	steps := []struct {
		name string
		dst  *int
		run  func() (int, error)
	}{
		{"expiry jobs", &rep.ExpiryJobsRequeued, func() (int, error) { return s.Store.RepairMissingExpiry(ctx, limit) }},
		{"dispatch jobs", &rep.DispatchJobsRequeued, func() (int, error) { return s.Store.RepairMissingDispatch(ctx, perGen, limit) }},
		{"wake events", &rep.WakesRestored, func() (int, error) { return s.Store.RepairMissingWakes(ctx, limit) }},
		{"refund jobs", &rep.RefundJobsRequeued, func() (int, error) { return s.Store.RepairMissingRefunds(ctx, limit) }},
	}
	for _, st := range steps {
		n, err := st.run()
		*st.dst = n
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", st.name, err))
		}
	}
	if rep.After, err = s.Store.Health(ctx, overdue); err != nil {
		errs = append(errs, fmt.Errorf("health: %w", err))
	}
	if s.Log != nil {
		h := rep.After
		args := []any{"dispatch_requeued", rep.DispatchJobsRequeued, "expiry_requeued", rep.ExpiryJobsRequeued,
			"offers_expired", rep.OverdueOffersExpired, "wakes_restored", rep.WakesRestored, "refunds_requeued", rep.RefundJobsRequeued,
			"jobs_overdue", h.JobsOverdue, "oldest_job_lag_s", h.OldestJobLagS, "job_leases_expired", h.JobLeasesExpired,
			"jobs_dead", h.JobsDead, "wakes_overdue", h.WakesOverdue, "wake_leases_expired", h.WakeLeasesExpired, "wakes_dead", h.WakesDead}
		switch {
		case rep.Repaired():
			s.Log.Warn("reconciler repaired durable work", args...)
		case h.JobsDead > 0 || h.WakesDead > 0 || h.JobsOverdue > 0:
			s.Log.Warn("reconciler: dead or overdue work needs attention", args...)
		}
	}
	return rep, errors.Join(errs...)
}
