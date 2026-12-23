package surge

import (
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
)

// ScoreParams bound the optional surge-aware reordering (P4-03, ADR D36).
// Every term is expressed in equivalent metres of pickup distance so the
// trade-offs are explicit, and all of them are bounded. Values are initial
// guesses, not calibrated.
type ScoreParams struct {
	// WindowM: only candidates within WindowM of the nearest eligible rider
	// may be reordered, so a rider is never preferred over one more than
	// WindowM closer. Everyone outside the window keeps nearest order behind.
	WindowM float64
	// LoadPenaltyM per already-occupied slot (existing workload).
	LoadPenaltyM float64
	// ZonePenaltyM per unit of the rider's zone smoothed ratio above 1, when
	// the rider sits in a different (busier) zone than the pickup; capped at
	// ZoneRatioCap units. Pulling supply out of a starved zone costs.
	ZonePenaltyM float64
	ZoneRatioCap float64
	// IdleBonusM at IdleCap idle time or more (linear below): fairness, so
	// long-idle riders win near-ties.
	IdleBonusM float64
	IdleCap    time.Duration
	// AgeGuard: the non-distance terms fade linearly to zero as the order
	// waits; at AgeGuard the policy is exactly nearest (starvation guard:
	// an old order is never held back for balance).
	AgeGuard time.Duration
}

// DefaultScoreParams are the initial values (ADR D36).
func DefaultScoreParams() ScoreParams {
	return ScoreParams{WindowM: 1500, LoadPenaltyM: 400, ZonePenaltyM: 300, ZoneRatioCap: 3,
		IdleBonusM: 300, IdleCap: 10 * time.Minute, AgeGuard: 90 * time.Second}
}

// Option is one eligible candidate, in baseline (nearest) order.
type Option struct {
	RiderID   uuid.UUID
	ExactM    float64
	Tried     bool // previously offered this order (stays behind untried)
	Capacity  int
	FreeSlots int
	// Idle is the time since the rider's latest reservation; Never = no
	// reservation ever (treated as fully idle).
	Idle  time.Duration
	Never bool
	// RiderZoneSmoothed is the smoothed ratio of the rider's zone (0 when
	// unknown); SameZone is true when the rider and pickup share a zone.
	RiderZoneSmoothed float64
	SameZone          bool
}

// Scored is one reranked option.
type Scored struct {
	Option
	BaselineRank int // 1-based position in nearest order
	Score        float64
	Adjustment   float64 // Score - ExactM (bounded)
}

// adjustment is the bounded non-distance part before the age guard.
func adjustment(o Option, p ScoreParams) float64 {
	busy := o.Capacity - o.FreeSlots
	if busy < 0 {
		busy = 0
	}
	a := p.LoadPenaltyM * float64(busy)
	if !o.SameZone && o.RiderZoneSmoothed > 1 {
		a += p.ZonePenaltyM * math.Min(o.RiderZoneSmoothed-1, p.ZoneRatioCap)
	}
	idle := 1.0
	if !o.Never && p.IdleCap > 0 {
		idle = math.Min(float64(o.Idle)/float64(p.IdleCap), 1)
		if idle < 0 {
			idle = 0
		}
	}
	a -= p.IdleBonusM * idle
	return a
}

// guard is the weight of the non-distance terms for an order waiting age.
func guard(age time.Duration, p ScoreParams) float64 {
	if p.AgeGuard <= 0 {
		return 0
	}
	g := 1 - float64(age)/float64(p.AgeGuard)
	return math.Max(0, math.Min(1, g))
}

// Rerank orders options for one order. Input must be the baseline order
// (untried nearest first, then tried). The untried/tried partition is kept;
// inside each partition only options within WindowM of that partition's
// nearest are rescored, the rest follow in baseline order. Ties break on
// distance then rider id, so the result is deterministic.
func Rerank(opts []Option, orderAge time.Duration, p ScoreParams) []Scored {
	out := make([]Scored, len(opts))
	for i, o := range opts {
		out[i] = Scored{Option: o, BaselineRank: i + 1, Score: o.ExactM}
	}
	g := guard(orderAge, p)
	part := func(s []Scored) {
		if len(s) == 0 {
			return
		}
		nearest := s[0].ExactM
		for _, x := range s {
			nearest = math.Min(nearest, x.ExactM)
		}
		n := 0 // window members are a prefix of the distance-sorted baseline
		for n < len(s) && s[n].ExactM <= nearest+p.WindowM {
			adj := g * adjustment(s[n].Option, p)
			s[n].Adjustment, s[n].Score = adj, s[n].ExactM+adj
			n++
		}
		w := s[:n]
		sort.SliceStable(w, func(i, j int) bool {
			if w[i].Score != w[j].Score {
				return w[i].Score < w[j].Score
			}
			if w[i].ExactM != w[j].ExactM {
				return w[i].ExactM < w[j].ExactM
			}
			return w[i].RiderID.String() < w[j].RiderID.String()
		})
	}
	split := len(out)
	for i, x := range out {
		if x.Tried {
			split = i
			break
		}
	}
	part(out[:split])
	part(out[split:])
	return out
}
