// Package ratelimit is the optional request rate-limit policy (P4-01, design
// §13.1, ADR D35). It holds only policy: categories, per-category budgets,
// key construction and the Limiter port. The distributed implementation is
// the upstream go-redis/redis_rate GCRA limiter with a bounded local
// golang.org/x/time/rate fallback (infrastructure/redis), adapted from
// Codex's spikes/rate. FEATURE_RATE_LIMIT=false (the default) wires no limiter
// at all, so baseline behaviour is byte-for-byte unchanged.
package ratelimit

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Category is an independent budget. A request consumes exactly one.
type Category string

// Authenticated categories are keyed by actor id (never by client IP, so the
// evaluator's many actors behind one shared IP do not share a budget).
// Pre-authentication categories are keyed by client IP with generous budgets.
const (
	OrderCreate  Category = "order_create"
	OrderRead    Category = "order_read"
	OrderStatus  Category = "order_status"
	RiderPing    Category = "rider_location"
	OfferPoll    Category = "offer_poll"
	OfferAction  Category = "offer_action"
	RiderSession Category = "rider_session"
	TrackConnect Category = "track_connect"
	Support      Category = "support"
	Admin        Category = "admin"

	// Pre-authentication (client IP).
	Login    Category = "login"
	EvalHook Category = "eval_hook"
	Webhook  Category = "webhook"
)

// Budget is a GCRA limit: Rate events per Period with Burst capacity
// (redis_rate.Limit semantics).
type Budget struct {
	Rate   int
	Period time.Duration
	Burst  int
}

// PerSecond returns the sustained rate in events per second.
func (b Budget) PerSecond() float64 { return float64(b.Rate) / b.Period.Seconds() }

func (b Budget) String() string { return fmt.Sprintf("%d/%s:%d", b.Rate, b.Period, b.Burst) }

func (b Budget) valid() bool {
	return b.Rate >= 1 && b.Period >= time.Second && b.Period <= time.Hour && b.Burst >= 1 && b.Burst <= 100000
}

// Decision is one limiter answer.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration // > 0 only when denied
	Remaining  int           // -1 when the backend does not report it
	// Backend is "redis" (distributed GCRA) or "local" (bounded per-process
	// fallback used while Redis is unavailable; NOT a global limit).
	Backend string
}

// Limiter decides one request against a budget. Implementations never fail
// open silently: on a backend outage they decide with a bounded local
// fallback and report Backend="local".
type Limiter interface {
	Allow(ctx context.Context, key string, b Budget) Decision
}

// Scope says how a category is keyed.
type Scope string

const (
	ScopeActor Scope = "actor"
	ScopeIP    Scope = "ip"
)

// ScopeOf returns how c is keyed.
func ScopeOf(c Category) Scope {
	switch c {
	case Login, EvalHook, Webhook:
		return ScopeIP
	}
	return ScopeActor
}

// Key builds the limiter key. Category and scope are part of the key, so
// budgets can never be shared accidentally (Codex spike rule).
func Key(c Category, id string) string {
	return "rl:" + string(c) + ":" + string(ScopeOf(c)) + ":" + id
}

// DefaultBudgets are deliberately generous for the evaluator contract
// (EVAL_COMPATIBILITY A20: 1 s offer polls and 5 s pings; 300 orders in
// 120 s; one shared evaluator IP for the hook and webhooks). The design's
// suggested starting values (§13.1: ping 1/s burst 5, poll 5/s burst 10) are
// kept or doubled.
func DefaultBudgets() map[Category]Budget {
	s := time.Second
	return map[Category]Budget{
		OrderCreate:  {Rate: 5, Period: s, Burst: 20},
		OrderRead:    {Rate: 20, Period: s, Burst: 40},
		OrderStatus:  {Rate: 20, Period: s, Burst: 60},
		RiderPing:    {Rate: 2, Period: s, Burst: 10},
		OfferPoll:    {Rate: 5, Period: s, Burst: 10},
		OfferAction:  {Rate: 5, Period: s, Burst: 10},
		RiderSession: {Rate: 1, Period: s, Burst: 5},
		TrackConnect: {Rate: 2, Period: s, Burst: 10},
		Support:      {Rate: 1, Period: s, Burst: 5},
		Admin:        {Rate: 20, Period: s, Burst: 40},
		Login:        {Rate: 10, Period: s, Burst: 30},
		EvalHook:     {Rate: 5, Period: s, Burst: 10},
		Webhook:      {Rate: 200, Period: s, Burst: 400},
	}
}

// Categories lists every known category in a stable order.
func Categories() []Category {
	b := DefaultBudgets()
	out := make([]Category, 0, len(b))
	for c := range b {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ParseBudgets applies overrides "category=rate/period:burst,..." (e.g.
// "offer_poll=10/1s:20,login=5/1s:10") to the defaults. Unknown categories
// and invalid budgets are errors, so a typo cannot silently disable a limit.
func ParseBudgets(spec string) (map[Category]Budget, error) {
	out := DefaultBudgets()
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return out, nil
	}
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, val, ok := strings.Cut(item, "=")
		c := Category(strings.TrimSpace(name))
		if _, known := out[c]; !ok || !known {
			return nil, fmt.Errorf("unknown rate-limit category %q", name)
		}
		rateStr, rest, ok1 := strings.Cut(strings.TrimSpace(val), "/")
		perStr, burstStr, ok2 := strings.Cut(rest, ":")
		rate, err1 := strconv.Atoi(rateStr)
		per, err2 := time.ParseDuration(perStr)
		burst, err3 := strconv.Atoi(burstStr)
		b := Budget{Rate: rate, Period: per, Burst: burst}
		if !ok1 || !ok2 || err1 != nil || err2 != nil || err3 != nil || !b.valid() {
			return nil, fmt.Errorf("invalid budget for %s: want rate/period:burst with rate>=1, 1s<=period<=1h, 1<=burst<=100000", c)
		}
		out[c] = b
	}
	return out, nil
}

// RetryAfterSeconds is the Retry-After header value: whole seconds, rounded
// up, at least 1 (RFC 9110 §10.2.3 delay-seconds).
func RetryAfterSeconds(d time.Duration) int {
	s := int((d + time.Second - 1) / time.Second)
	if s < 1 {
		s = 1
	}
	return s
}
