package main

import (
	"context"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"
)

type Decision struct {
	Allowed    bool
	RetryAfter time.Duration
	Backend    string
}

// Adapter keeps the distributed GCRA policy and a bounded local fallback
// separate. Callers choose an explicit namespace such as actor, evaluator IP,
// gps, or api; keys are never shared accidentally between budgets.
type Adapter struct {
	redis     *redis_rate.Limiter
	local     *fallback
	perSecond int
	burst     int
}

func NewAdapter(client redis.UniversalClient, perSecond, burst, maxKeys int) *Adapter {
	return &Adapter{redis: redis_rate.NewLimiter(client), local: newFallback(perSecond, burst, maxKeys), perSecond: perSecond, burst: burst}
}
func (a *Adapter) Allow(ctx context.Context, namespace, identity string) Decision {
	key := namespace + ":" + identity
	r, err := a.redis.Allow(ctx, key, redis_rate.PerSecond(a.perSecond))
	if err == nil {
		return Decision{Allowed: r.Allowed > 0, RetryAfter: r.RetryAfter, Backend: "redis-gcra"}
	}
	ok, retry := a.local.allow(key)
	return Decision{Allowed: ok, RetryAfter: retry, Backend: "local-fallback"}
}

type fallback struct {
	mu         sync.Mutex
	limit      rate.Limit
	burst, max int
	items      map[string]*rate.Limiter
	touched    map[string]time.Time
}

func newFallback(perSecond, burst, maxKeys int) *fallback {
	return &fallback{limit: rate.Limit(perSecond), burst: burst, max: maxKeys, items: map[string]*rate.Limiter{}, touched: map[string]time.Time{}}
}
func (f *fallback) allow(key string) (bool, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	l := f.items[key]
	if l == nil {
		if len(f.items) >= f.max {
			var oldest string
			var at time.Time
			for k, t := range f.touched {
				if oldest == "" || t.Before(at) {
					oldest, at = k, t
				}
			}
			delete(f.items, oldest)
			delete(f.touched, oldest)
		}
		l = rate.NewLimiter(f.limit, f.burst)
		f.items[key] = l
	}
	f.touched[key] = now
	r := l.Reserve()
	if !r.OK() {
		return false, time.Second
	}
	if r.Delay() > 0 {
		r.CancelAt(now)
		return false, r.Delay()
	}
	return true, 0
}
