// Package dispatch is the asynchronous assignment use case (design §7, D03,
// D04, D07, D10; ROADMAP P1-08..P1-10). It runs only from durable jobs, never
// inside an HTTP request. Candidate discovery reads Redis outside any
// transaction; each reservation attempt is one short PostgreSQL transaction
// under the universal lock order, and PostgreSQL constraints are the final
// safety barrier.
package dispatch

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/location"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/presence"
	"tomatolive/internal/infrastructure/jobs"
)

// OfferTTL is the contract offer lifetime (design §1, D04). Deployments
// always use it; only in-process tests may shorten Service.OfferTTL.
const OfferTTL = 30 * time.Second

// Nearby is a GEO hit.
type Nearby struct {
	RiderID uuid.UUID
	DistM   float64
}

// Locator is the Redis side of candidate discovery.
type Locator interface {
	Nearby(ctx context.Context, scope string, p geo.Point, radiusKm float64, limit int) ([]Nearby, error)
	Samples(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error)
}

// OrderContext is the unlocked dispatch snapshot of an order (a hint; the
// reservation transaction revalidates everything under locks).
type OrderContext struct {
	Status          string
	PaymentStatus   string
	Generation      int64
	Pickup          geo.Point
	CohortID        *uuid.UUID
	CohortHasRiders bool
	HasLiveClaim    bool
}

// Dispatchable reports whether the snapshot still needs an offer for gen.
func (o OrderContext) Dispatchable(gen int64) bool {
	return o.Status == "READY" && o.PaymentStatus == "PAID" && o.Generation == gen && !o.HasLiveClaim
}

// ReserveInput is one reservation attempt.
type ReserveInput struct {
	OrderID    uuid.UUID
	Generation int64
	RiderID    uuid.UUID
	Fallback   bool // zero-rider cohort fallback: rider cohort is not required to match
	TTL        time.Duration
	Evidence   map[string]any // audit payload for the offer_created event
}

// Outcome of a reservation attempt.
type Outcome int

const (
	Reserved    Outcome = iota
	Obsolete            // order no longer needs this generation's offer: ack
	Unavailable         // this rider cannot take it now: try the next candidate
)

// ReserveResult reports the attempt.
type ReserveResult struct {
	Outcome   Outcome
	Reason    dom.Reason // for Unavailable
	OfferID   uuid.UUID
	SlotNo    int
	ExpiresAt time.Time
}

// ExpireOutcome of an expiry attempt.
type ExpireOutcome int

const (
	Expired      ExpireOutcome = iota
	NotDue                     // the deadline has not passed by the DB clock
	AlreadyFinal               // accepted, declined, cancelled or already expired
)

// ExpireResult reports the attempt.
type ExpireResult struct {
	Outcome ExpireOutcome
	Wait    time.Duration
}

// OfferRef is one pending offer visible to its rider.
type OfferRef struct {
	OfferID uuid.UUID
	OrderID uuid.UUID
}

// Store is the PostgreSQL side.
type Store interface {
	DispatchContext(ctx context.Context, orderID uuid.UUID) (OrderContext, error)
	Availability(ctx context.Context, orderID uuid.UUID, riders []uuid.UUID) (map[uuid.UUID]dom.Availability, error)
	Reserve(ctx context.Context, in ReserveInput) (ReserveResult, error)
	Expire(ctx context.Context, offerID uuid.UUID) (ExpireResult, error)
	PendingOffers(ctx context.Context, riderID uuid.UUID) ([]OfferRef, error)
}

// ErrOrderNotFound is returned by Store.DispatchContext for unknown orders.
var ErrOrderNotFound = errors.New("order not found")

// Service runs dispatch and expiry jobs.
type Service struct {
	Store   Store
	Locator Locator
	// RadiiKm is the search ladder (default 2, 5, 10 km; design §6.1).
	RadiiKm []float64
	// OfferTTL defaults to the 30s contract value.
	OfferTTL time.Duration
	// ReuseAfter is the short backoff before re-offering an order to a rider
	// who let a previous offer for it end (default 2s, D10).
	ReuseAfter time.Duration
	// RetryMin/RetryMax bound the jittered no-candidate retry (0.5–2s).
	RetryMin, RetryMax time.Duration
	// InitialLimit/MaxLimit bound GEO hits fetched per radius step.
	InitialLimit, MaxLimit int
}

func (s *Service) ttl() time.Duration {
	if s.OfferTTL > 0 {
		return s.OfferTTL
	}
	return OfferTTL
}

func (s *Service) radii() []float64 {
	if len(s.RadiiKm) > 0 {
		return s.RadiiKm
	}
	return []float64{2, 5, 10}
}

func (s *Service) reuseAfter() time.Duration {
	if s.ReuseAfter > 0 {
		return s.ReuseAfter
	}
	return 2 * time.Second
}

func (s *Service) retryDelay(wait time.Duration) time.Duration {
	lo, hi := s.RetryMin, s.RetryMax
	if lo <= 0 {
		lo = 500 * time.Millisecond
	}
	if hi < lo {
		hi = 2 * time.Second
	}
	d := lo + time.Duration(rand.Int64N(int64(hi-lo)+1))
	if wait > 0 && wait < d {
		d = wait
	}
	return d
}

func (s *Service) limits() (int, int) {
	a, b := s.InitialLimit, s.MaxLimit
	if a <= 0 {
		a = 64
	}
	if b < a {
		b = 1024
	}
	return a, b
}

// search returns ranked eligible candidates for the first radius step that
// has any, with evidence counts from the scanned hits. GEO hits are sorted, so
// the nearest eligible rider within radius r is the nearest eligible overall.
// When every fetched hit is ineligible and the fetch was truncated, the limit
// grows before the radius does, so free riders are never hidden behind top-N.
func (s *Service) search(ctx context.Context, oc OrderContext, orderID uuid.UUID, scope string, pol dom.Policy) (dom.Ranked, float64, error) {
	var last dom.Ranked
	initial, max := s.limits()
	for _, r := range s.radii() {
		for limit := initial; ; limit *= 4 {
			hits, err := s.Locator.Nearby(ctx, scope, oc.Pickup, r, limit)
			if err != nil {
				return last, r, err
			}
			ranked, err := s.enrich(ctx, orderID, hits, oc.Pickup, pol)
			if err != nil {
				return last, r, err
			}
			last = ranked
			if len(ranked.Order) > 0 {
				return ranked, r, nil
			}
			if len(hits) < limit || limit >= max {
				break
			}
		}
	}
	return last, s.radii()[len(s.radii())-1], nil
}

func (s *Service) enrich(ctx context.Context, orderID uuid.UUID, hits []Nearby, pickup geo.Point, pol dom.Policy) (dom.Ranked, error) {
	if len(hits) == 0 {
		return dom.Rank(nil, pol), nil
	}
	ids := make([]uuid.UUID, len(hits))
	for i, h := range hits {
		ids[i] = h.RiderID
	}
	samples, now, err := s.Locator.Samples(ctx, ids)
	if err != nil {
		return dom.Ranked{}, err
	}
	avail, err := s.Store.Availability(ctx, orderID, ids)
	if err != nil {
		return dom.Ranked{}, err
	}
	cands := make([]dom.Candidate, len(hits))
	for i, h := range hits {
		smp := samples[h.RiderID]
		exact := h.DistM
		if smp.Known && smp.GoodMS > 0 {
			exact = geo.HaversineMeters(geo.Point{Lat: smp.Lat, Lng: smp.Lng}, pickup)
		}
		cands[i] = dom.Candidate{RiderID: h.RiderID, GeoM: h.DistM, ExactM: exact, Sample: smp, Avail: avail[h.RiderID]}
	}
	pol.NowMS = now
	return dom.Rank(cands, pol), nil
}

func countsMap(c map[dom.Reason]int) map[string]int {
	out := map[string]int{}
	for _, k := range []dom.Reason{dom.ReasonOffline, dom.ReasonUnknown, dom.ReasonStalePosition, dom.ReasonFull, dom.ReasonIneligible, dom.ReasonCooldown, dom.ReasonContended} {
		out[string(k)] = c[k]
	}
	return out
}

func countsString(c map[dom.Reason]int) string {
	keys := make([]string, 0, len(c))
	for k, v := range c {
		if v > 0 {
			keys = append(keys, fmt.Sprintf("%s=%d", k, v))
		}
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}

// Dispatch handles a DISPATCH_ORDER job for (orderID, generation). It returns
// nil when an offer was reserved or the job is obsolete, a *jobs.DeferError
// for normal backlog (no eligible rider yet), or an error for dependency
// failures (bounded exponential backoff by the worker).
func (s *Service) Dispatch(ctx context.Context, orderID uuid.UUID, generation int64) error {
	oc, err := s.Store.DispatchContext(ctx, orderID)
	if errors.Is(err, ErrOrderNotFound) {
		return &jobs.PermanentError{Err: err}
	}
	if err != nil {
		return err
	}
	if !oc.Dispatchable(generation) {
		return nil // obsolete generation, already claimed, or no longer READY: idempotent no-op
	}
	pol := dom.Policy{OrderCohort: oc.CohortID, ReuseAfter: s.reuseAfter()}
	scope := location.ScopeFor(oc.CohortID)
	if oc.CohortID != nil && !oc.CohortHasRiders {
		pol.Fallback, scope = true, location.GlobalScope
	}
	ranked, radius, err := s.search(ctx, oc, orderID, scope, pol)
	if err != nil {
		return fmt.Errorf("candidate search: %w", err)
	}
	counts := ranked.Counts
	for i, c := range ranked.Order {
		// Recheck freshness immediately before the short transaction.
		smp, now, err := s.Locator.Samples(ctx, []uuid.UUID{c.RiderID})
		if err != nil {
			return fmt.Errorf("presence recheck: %w", err)
		}
		if ok, why := presence.Dispatchable(smp[c.RiderID], now); !ok {
			counts[dom.PresenceReason(why)]++
			continue
		}
		res, err := s.Store.Reserve(ctx, ReserveInput{
			OrderID: orderID, Generation: generation, RiderID: c.RiderID, Fallback: pol.Fallback, TTL: s.ttl(),
			Evidence: map[string]any{
				"rider_id": c.RiderID.String(), "generation": generation, "rank": i + 1,
				"distance_m": int64(c.ExactM + 0.5), "radius_km": radius, "scope": scope,
				"fallback": pol.Fallback, "tried_before": c.Avail.Tried, "skipped": countsMap(counts),
			},
		})
		if err != nil {
			return fmt.Errorf("reserve: %w", err)
		}
		switch res.Outcome {
		case Reserved, Obsolete:
			return nil
		default:
			counts[res.Reason]++
		}
	}
	return &jobs.DeferError{Delay: s.retryDelay(ranked.Wait), Reason: "NO_CANDIDATE " + countsString(counts)}
}

// Expire handles an EXPIRE_OFFER job. An early run defers until the DB
// deadline; at or after it, the exact pending offer and claim are released,
// the generation advances and the next dispatch job is enqueued atomically.
func (s *Service) Expire(ctx context.Context, offerID uuid.UUID) error {
	res, err := s.Store.Expire(ctx, offerID)
	if err != nil {
		return err
	}
	if res.Outcome == NotDue {
		w := res.Wait
		if w < 10*time.Millisecond {
			w = 10 * time.Millisecond
		}
		return &jobs.DeferError{Delay: w, Reason: "OFFER_NOT_DUE"}
	}
	return nil
}

// Offers lists the rider's live pending offers.
func (s *Service) Offers(ctx context.Context, riderID uuid.UUID) ([]OfferRef, error) {
	return s.Store.PendingOffers(ctx, riderID)
}
