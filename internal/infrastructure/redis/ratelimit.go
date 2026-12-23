package redisx

// Rate limiter adapter (P4-01, ADR D35). Adapted from Codex's tested
// spikes/rate/adapter.go (codex/batch-02 lineage, integration/p1 @ 45c738b):
// the distributed path is the upstream go-redis/redis_rate/v10 GCRA limiter,
// unchanged; on a Redis error the decision comes from a bounded per-process
// golang.org/x/time/rate token bucket. Changes from the spike, each covered by
// tests in ratelimit_test.go and tests/integration/ratelimit_test.go:
//   - per-category budgets (the spike used one rate and ignored burst);
//   - O(1) LRU eviction plus idle-entry sweeping (the spike scanned the whole
//     map on every insert once full);
//   - a short per-call Redis deadline and a consecutive-failure breaker, so a
//     Redis outage costs a few bounded attempts per cooldown instead of a
//     dial timeout on every request, while one slow call on a healthy Redis
//     does not switch the process to the local limiter (P4 batch 8 finding:
//     a cold-pool dial burst timed out 53 of 100 calls and a single-failure
//     breaker sent the rest local);
//   - a request cancelled by its client never trips the breaker.
//
// The fallback is NOT a global limit: with N API instances a key may receive
// up to N times its budget while Redis is down. That limitation is explicit
// in docs/DECISIONS.md D35 and in the Backend="local" decision label.

import (
	"container/list"
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"
	"golang.org/x/time/rate"

	"tomatolive/internal/application/ratelimit"
)

// RateLimiter implements ratelimit.Limiter.
type RateLimiter struct {
	redis *redis_rate.Limiter
	local *fallback
	// Timeout bounds one Redis decision (default 50ms).
	Timeout time.Duration
	// Cooldown: after FailThreshold consecutive Redis failures, decide
	// locally for this long before trying Redis again (default 1s).
	Cooldown time.Duration
	// FailThreshold consecutive failures open the breaker (default 3). A
	// single slow call on a healthy but busy Redis (e.g. a cold-pool dial
	// burst) falls back for that request only and does not switch the whole
	// process to the local limiter.
	FailThreshold int
	// Observe, when set, receives the backend ("redis", "local") and result
	// ("allowed", "limited") of every decision (metrics port).
	Observe func(backend, result string)

	downUntil atomic.Int64 // unix nanos; 0 = Redis assumed healthy
	failures  atomic.Int64 // consecutive Redis failures
	now       func() time.Time
}

// NewRateLimiter builds the adapter. maxKeys bounds the local fallback.
func NewRateLimiter(client redis.UniversalClient, maxKeys int) *RateLimiter {
	return &RateLimiter{redis: redis_rate.NewLimiter(client), local: newFallback(maxKeys, 10*time.Minute), now: time.Now}
}

func (a *RateLimiter) timeout() time.Duration {
	if a.Timeout > 0 {
		return a.Timeout
	}
	return 50 * time.Millisecond
}

func (a *RateLimiter) threshold() int64 {
	if a.FailThreshold > 0 {
		return int64(a.FailThreshold)
	}
	return 3
}

func (a *RateLimiter) cooldown() time.Duration {
	if a.Cooldown > 0 {
		return a.Cooldown
	}
	return time.Second
}

// Allow implements ratelimit.Limiter.
func (a *RateLimiter) Allow(ctx context.Context, key string, b ratelimit.Budget) ratelimit.Decision {
	d := a.decide(ctx, key, b)
	if a.Observe != nil {
		res := "allowed"
		if !d.Allowed {
			res = "limited"
		}
		a.Observe(d.Backend, res)
	}
	return d
}

func (a *RateLimiter) decide(ctx context.Context, key string, b ratelimit.Budget) ratelimit.Decision {
	now := a.now()
	if until := a.downUntil.Load(); until == 0 || now.UnixNano() >= until {
		rctx, cancel := context.WithTimeout(ctx, a.timeout())
		r, err := a.redis.Allow(rctx, key, redis_rate.Limit{Rate: b.Rate, Burst: b.Burst, Period: b.Period})
		cancel()
		if err == nil {
			a.failures.Store(0)
			a.downUntil.Store(0)
			// Mirror the distributed state into the bounded local entry, so
			// a later switch to the fallback continues from it instead of a
			// fresh full burst (batch 9 fix: one process used to admit the
			// Redis burst plus a whole local burst).
			a.local.seed(key, b, r.Remaining, now)
			d := ratelimit.Decision{Allowed: r.Allowed > 0, Remaining: r.Remaining, Backend: "redis"}
			if !d.Allowed {
				d.RetryAfter = r.RetryAfter
			}
			return d
		}
		if ctx.Err() == nil && a.failures.Add(1) >= a.threshold() {
			// Consecutive genuine Redis failures (a client hanging up is
			// not one): open the breaker.
			a.failures.Store(0)
			a.downUntil.Store(now.Add(a.cooldown()).UnixNano())
		}
	}
	ok, retry := a.local.allow(key, b, now)
	return ratelimit.Decision{Allowed: ok, RetryAfter: retry, Remaining: -1, Backend: "local"}
}

// LocalKeys reports the fallback's current size (tests, diagnostics).
func (a *RateLimiter) LocalKeys() int { return a.local.len() }

// SweepLocal drops fallback entries idle longer than the idle TTL. Entries
// idle that long have refilled their bucket, so dropping them is lossless.
func (a *RateLimiter) SweepLocal() int { return a.local.sweep(a.now()) }

// RunSweeper sweeps the fallback every interval until ctx ends.
func (a *RateLimiter) RunSweeper(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.SweepLocal()
		}
	}
}

// fallback is the bounded local token-bucket map (Codex spike, extended).
type fallback struct {
	mu      sync.Mutex
	max     int
	idleTTL time.Duration
	lru     *list.List // front = most recently used
	items   map[string]*list.Element
}

type fbEntry struct {
	key     string
	budget  ratelimit.Budget
	lim     *rate.Limiter
	touched time.Time
	// seeded: the latest decision for this key came from Redis with
	// seedRemaining tokens left at seedAt; the local limiter is rebuilt from
	// it lazily on the next local decision.
	seeded        bool
	seedRemaining int
	seedAt        time.Time
}

// entry returns the key's entry, creating it (evicting the LRU tail when
// full) or resetting it when the budget changed. Caller holds f.mu.
func (f *fallback) entry(key string, b ratelimit.Budget) *fbEntry {
	if e, ok := f.items[key]; ok {
		ent := e.Value.(*fbEntry)
		if ent.budget != b { // budget reconfigured: start a fresh bucket
			ent.budget, ent.lim, ent.seeded = b, rate.NewLimiter(rate.Limit(b.PerSecond()), b.Burst), false
		}
		f.lru.MoveToFront(e)
		return ent
	}
	for len(f.items) >= f.max {
		// Evict the least recently used entry (O(1)).
		old := f.lru.Back()
		f.lru.Remove(old)
		delete(f.items, old.Value.(*fbEntry).key)
	}
	ent := &fbEntry{key: key, budget: b, lim: rate.NewLimiter(rate.Limit(b.PerSecond()), b.Burst)}
	f.items[key] = f.lru.PushFront(ent)
	return ent
}

// seed records a Redis decision's remaining tokens for key.
func (f *fallback) seed(key string, b ratelimit.Budget, remaining int, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ent := f.entry(key, b)
	if remaining < 0 {
		remaining = 0
	}
	if remaining > b.Burst {
		remaining = b.Burst
	}
	ent.seeded, ent.seedRemaining, ent.seedAt, ent.touched = true, remaining, now, now
}

func newFallback(maxKeys int, idleTTL time.Duration) *fallback {
	if maxKeys < 1 {
		maxKeys = 1
	}
	return &fallback{max: maxKeys, idleTTL: idleTTL, lru: list.New(), items: map[string]*list.Element{}}
}

func (f *fallback) len() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.items)
}

func (f *fallback) sweep(now time.Time) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for e := f.lru.Back(); e != nil; {
		ent := e.Value.(*fbEntry)
		if now.Sub(ent.touched) < f.idleTTL {
			break // the rest are more recent
		}
		prev := e.Prev()
		f.lru.Remove(e)
		delete(f.items, ent.key)
		n++
		e = prev
	}
	return n
}

func (f *fallback) allow(key string, b ratelimit.Budget, now time.Time) (bool, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ent := f.entry(key, b)
	if ent.seeded {
		// Continue from the last distributed state: drain the bucket to the
		// remaining tokens at seedAt; refill since then is applied by the
		// limiter itself when it is asked at now.
		ent.lim = rate.NewLimiter(rate.Limit(b.PerSecond()), b.Burst)
		if spent := b.Burst - ent.seedRemaining; spent > 0 {
			ent.lim.AllowN(ent.seedAt, spent)
		}
		ent.seeded = false
	}
	ent.touched = now
	// Codex spike logic: reserve one token; a reservation that would have to
	// wait is cancelled and reported as the retry delay.
	r := ent.lim.ReserveN(now, 1)
	if !r.OK() {
		return false, time.Second
	}
	if d := r.DelayFrom(now); d > 0 {
		r.CancelAt(now)
		return false, d
	}
	return true, 0
}
