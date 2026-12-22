package dispatch

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/presence"
)

const now = int64(5_000_000_000)

func fresh(real bool) presence.Sample {
	return presence.Sample{Known: true, HeartbeatMS: now - 1000, GoodMS: now - 1000, RealPing: real}
}

func cand(dist float64, s presence.Sample, a Availability) Candidate {
	return Candidate{RiderID: uuid.New(), GeoM: dist, ExactM: dist, Sample: s, Avail: a}
}

func free() Availability { return Availability{Exists: true, Enabled: true, FreeSlots: 1} }

func TestRankNearestEligibleFirst(t *testing.T) {
	near := cand(100, fresh(true), Availability{Exists: true, Enabled: true, FreeSlots: 0}) // full
	mid := cand(300, fresh(true), free())
	far := cand(900, fresh(true), free())
	r := Rank([]Candidate{far, near, mid}, Policy{NowMS: now, ReuseAfter: 2 * time.Second})
	if len(r.Order) != 2 || r.Order[0].RiderID != mid.RiderID || r.Order[1].RiderID != far.RiderID {
		t.Fatalf("got %+v", r.Order)
	}
	if r.Counts[ReasonFull] != 1 {
		t.Fatalf("counts %+v", r.Counts)
	}
}

func TestRankPresenceReasons(t *testing.T) {
	unknown := cand(10, presence.Sample{}, free())
	offline := cand(20, presence.Sample{Known: true, HeartbeatMS: now - 61_000, GoodMS: now - 61_000}, free())
	stale := cand(30, presence.Sample{Known: true, HeartbeatMS: now - 1000, GoodMS: now - 56_000}, free())
	ok := cand(40, fresh(false), free())
	r := Rank([]Candidate{unknown, offline, stale, ok}, Policy{NowMS: now})
	if len(r.Order) != 1 || r.Order[0].RiderID != ok.RiderID {
		t.Fatalf("got %+v", r.Order)
	}
	if r.Counts[ReasonOffline] != 1 || r.Counts[ReasonUnknown] != 1 || r.Counts[ReasonStalePosition] != 1 {
		t.Fatalf("counts %+v", r.Counts)
	}
}

func TestRankCohortIsolationAndFallback(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	mine := Availability{Exists: true, Enabled: true, FreeSlots: 2, CohortID: &a}
	other := Availability{Exists: true, Enabled: true, FreeSlots: 2, CohortID: &b}
	ghost := cand(50, fresh(true), other)
	own := cand(500, fresh(false), mine)
	r := Rank([]Candidate{ghost, own}, Policy{OrderCohort: &a, NowMS: now})
	if len(r.Order) != 1 || r.Order[0].RiderID != own.RiderID || r.Counts[ReasonIneligible] != 1 {
		t.Fatalf("cohort isolation: %+v %+v", r.Order, r.Counts)
	}
	// Zero-rider cohort fallback: only genuinely pinging riders qualify.
	seedOnly := cand(10, fresh(false), other)
	genuine := cand(700, fresh(true), other)
	r = Rank([]Candidate{seedOnly, genuine}, Policy{OrderCohort: &a, Fallback: true, NowMS: now})
	if len(r.Order) != 1 || r.Order[0].RiderID != genuine.RiderID {
		t.Fatalf("fallback: %+v", r.Order)
	}
	// Normal-mode order (no cohort) never takes eval-cohort riders.
	r = Rank([]Candidate{own}, Policy{NowMS: now})
	if len(r.Order) != 0 {
		t.Fatal("normal-mode order must not take cohort riders")
	}
}

func TestRankUntriedPriorityAndShortReuse(t *testing.T) {
	triedNear := cand(100, fresh(true), Availability{Exists: true, Enabled: true, FreeSlots: 1, Tried: true, SinceTried: 5 * time.Second})
	untriedFar := cand(800, fresh(true), free())
	r := Rank([]Candidate{triedNear, untriedFar}, Policy{NowMS: now, ReuseAfter: 2 * time.Second})
	if len(r.Order) != 2 || r.Order[0].RiderID != untriedFar.RiderID || r.Order[1].RiderID != triedNear.RiderID {
		t.Fatalf("untried first, tried still available: %+v", r.Order)
	}
	// Sole candidate inside its reuse backoff: skipped with a short wait,
	// never an indefinite cooldown.
	cooling := cand(100, fresh(true), Availability{Exists: true, Enabled: true, FreeSlots: 1, Tried: true, SinceTried: 500 * time.Millisecond})
	r = Rank([]Candidate{cooling}, Policy{NowMS: now, ReuseAfter: 2 * time.Second})
	if len(r.Order) != 0 || r.Wait != 1500*time.Millisecond || r.Counts[ReasonCooldown] != 1 {
		t.Fatalf("cooldown: %+v", r)
	}
}

func TestRankExcludesRevokedAndDisabled(t *testing.T) {
	rev := cand(10, fresh(true), Availability{Exists: true, Enabled: true, FreeSlots: 1, Revoked: true})
	dis := cand(20, fresh(true), Availability{Exists: true, Enabled: false, FreeSlots: 1})
	gone := cand(30, fresh(true), Availability{})
	r := Rank([]Candidate{rev, dis, gone}, Policy{NowMS: now})
	if len(r.Order) != 0 || r.Counts[ReasonIneligible] != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestRankDeterministicTies(t *testing.T) {
	a := cand(100, fresh(true), free())
	b := cand(100, fresh(true), free())
	r1 := Rank([]Candidate{a, b}, Policy{NowMS: now})
	r2 := Rank([]Candidate{b, a}, Policy{NowMS: now})
	if r1.Order[0].RiderID != r2.Order[0].RiderID {
		t.Fatal("tie-break must be deterministic")
	}
}
