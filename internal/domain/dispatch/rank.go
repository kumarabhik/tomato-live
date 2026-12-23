// Package dispatch holds the pure baseline candidate policy (design §6.1,
// §7.3, D07, D10): nearest eligible rider at the snapshot, untried riders
// first, previously expired/declined riders after a short reuse backoff, and
// never an indefinite cooldown for a sole candidate. It has no I/O.
package dispatch

import (
	"sort"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/presence"
)

// Reason classifies why a GEO hit was not offered (P1-10 dispatch evidence).
type Reason string

const (
	ReasonOffline       Reason = "OFFLINE"        // heartbeat known and >= 60s old
	ReasonUnknown       Reason = "UNKNOWN"        // no Redis presence record (never treated as offline)
	ReasonStalePosition Reason = "STALE_POSITION" // online but no trustworthy fix < 55s
	ReasonFull          Reason = "FULL"           // no free physical slot
	ReasonIneligible    Reason = "INELIGIBLE"     // disabled, other cohort, revoked for this order, not genuine (fallback)
	ReasonCooldown      Reason = "COOLDOWN"       // tried for this order moments ago
	ReasonContended     Reason = "CONTENDED"      // lost a lock/constraint race in the reservation transaction
	// Optional batching only (FEATURE_BATCHING, P5): the rider's current
	// route cannot absorb the order within its bounds, or the rider's route
	// changed between planning and the reservation transaction.
	ReasonRouteInfeasible Reason = "ROUTE_INFEASIBLE"
	ReasonRouteChanged    Reason = "ROUTE_CHANGED"
)

// PresenceReason maps a presence rejection to its dispatch evidence bucket.
func PresenceReason(why presence.Reason) Reason {
	switch why {
	case presence.ReasonStalePosition:
		return ReasonStalePosition
	case presence.ReasonUnknown:
		return ReasonUnknown
	default:
		return ReasonOffline
	}
}

// Availability is the bulk SQL view of one rider for one order.
type Availability struct {
	Exists     bool
	Enabled    bool // actor enabled, rider service_enabled, cohort READY
	CohortID   *uuid.UUID
	FreeSlots  int
	Revoked    bool // an OFFLINE_REVOKED claim exists for this order+rider
	Tried      bool // an earlier (ended) offer for this order went to this rider
	SinceTried time.Duration
}

// Candidate is one GEO hit enriched with presence and availability.
type Candidate struct {
	RiderID uuid.UUID
	GeoM    float64 // Redis GEO distance
	ExactM  float64 // haversine from the latest good fix to pickup
	Sample  presence.Sample
	Avail   Availability
}

// Policy parameterises ranking.
type Policy struct {
	OrderCohort *uuid.UUID
	// Fallback: the order's eval cohort has zero riders, so only genuinely
	// pinging fresh riders from anywhere may be considered.
	Fallback   bool
	ReuseAfter time.Duration
	NowMS      int64 // Redis clock for presence classification
}

// Ranked is the outcome of Rank.
type Ranked struct {
	Order  []Candidate // eligible, best first
	Counts map[Reason]int
	// Wait is the shortest remaining cooldown among skipped riders (0 if none),
	// used to schedule the retry when only cooling riders exist.
	Wait time.Duration
}

func sameCohort(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Rank filters and orders candidates. Ordering: untried before tried; then
// exact distance, GEO distance, rider id (deterministic ties).
func Rank(cands []Candidate, p Policy) Ranked {
	r := Ranked{Counts: map[Reason]int{}}
	var untried, tried []Candidate
	for _, c := range cands {
		if ok, why := presence.Dispatchable(c.Sample, p.NowMS); !ok {
			r.Counts[PresenceReason(why)]++
			continue
		}
		a := c.Avail
		switch {
		case !a.Exists || !a.Enabled || a.Revoked:
			r.Counts[ReasonIneligible]++
			continue
		case p.Fallback && !c.Sample.RealPing:
			r.Counts[ReasonIneligible]++
			continue
		case !p.Fallback && !sameCohort(a.CohortID, p.OrderCohort):
			r.Counts[ReasonIneligible]++
			continue
		case a.FreeSlots <= 0:
			r.Counts[ReasonFull]++
			continue
		}
		if a.Tried {
			if a.SinceTried < p.ReuseAfter {
				r.Counts[ReasonCooldown]++
				if w := p.ReuseAfter - a.SinceTried; r.Wait == 0 || w < r.Wait {
					r.Wait = w
				}
				continue
			}
			tried = append(tried, c)
			continue
		}
		untried = append(untried, c)
	}
	less := func(s []Candidate) func(i, j int) bool {
		return func(i, j int) bool {
			if s[i].ExactM != s[j].ExactM {
				return s[i].ExactM < s[j].ExactM
			}
			if s[i].GeoM != s[j].GeoM {
				return s[i].GeoM < s[j].GeoM
			}
			return s[i].RiderID.String() < s[j].RiderID.String()
		}
	}
	sort.SliceStable(untried, less(untried))
	sort.SliceStable(tried, less(tried))
	r.Order = append(untried, tried...)
	return r
}
