package redisx

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/ratelimit"
)

var oneRPS = ratelimit.Budget{Rate: 1, Period: time.Second, Burst: 1}

// Adapted from Codex spikes/rate TestFallbackIsActorIsolatedAndBounded.
func TestFallbackIsActorIsolatedAndBounded(t *testing.T) {
	f := newFallback(2, time.Minute)
	now := time.Unix(1000, 0)
	if ok, _ := f.allow("actor:a", oneRPS, now); !ok {
		t.Fatal("first actor request denied")
	}
	if ok, retry := f.allow("actor:a", oneRPS, now); ok || retry <= 0 || retry > time.Second {
		t.Fatalf("second actor request: ok=%v retry=%v", ok, retry)
	}
	if ok, _ := f.allow("actor:b", oneRPS, now); !ok {
		t.Fatal("actor isolation failed")
	}
	if ok, _ := f.allow("actor:c", oneRPS, now); !ok {
		t.Fatal("new bounded key denied")
	}
	if f.len() > 2 {
		t.Fatalf("fallback grew beyond bound: %d", f.len())
	}
	// actor:a was least recently used and was evicted (documented tradeoff:
	// an evicted key restarts with a full bucket).
	if _, ok := f.items["actor:a"]; ok {
		t.Fatal("LRU entry was not evicted")
	}
}

// A reconfigured budget (RATE_LIMIT_BUDGETS change on restart of one of
// several processes, or a test) must take effect for keys already cached:
// the entry starts a fresh bucket at the new rate and burst.
func TestFallbackAppliesChangedBudgetToCachedKey(t *testing.T) {
	f := newFallback(10, time.Minute)
	now := time.Unix(1000, 0)
	if ok, _ := f.allow("k", oneRPS, now); !ok {
		t.Fatal("first request denied")
	}
	if ok, _ := f.allow("k", oneRPS, now); ok {
		t.Fatal("old budget (burst 1) not enforced")
	}
	wider := ratelimit.Budget{Rate: 1, Period: time.Second, Burst: 3}
	for i := 0; i < 3; i++ {
		if ok, _ := f.allow("k", wider, now); !ok {
			t.Fatalf("request %d under the new burst 3 denied (old bucket kept)", i)
		}
	}
	if ok, _ := f.allow("k", wider, now); ok {
		t.Fatal("new burst 3 not enforced")
	}
}

func TestFallbackRefillsAtBudgetRate(t *testing.T) {
	f := newFallback(10, time.Minute)
	b := ratelimit.Budget{Rate: 2, Period: time.Second, Burst: 3}
	now := time.Unix(1000, 0)
	for i := 0; i < 3; i++ {
		if ok, _ := f.allow("k", b, now); !ok {
			t.Fatalf("burst request %d denied", i)
		}
	}
	ok, retry := f.allow("k", b, now)
	if ok || retry != 500*time.Millisecond {
		t.Fatalf("over burst: ok=%v retry=%v (want denied, 500ms at 2/s)", ok, retry)
	}
	if ok, _ := f.allow("k", b, now.Add(500*time.Millisecond)); !ok {
		t.Fatal("token not refilled after 500ms")
	}
}

func TestFallbackSweepDropsOnlyIdleEntries(t *testing.T) {
	f := newFallback(10, time.Minute)
	t0 := time.Unix(1000, 0)
	f.allow("old", oneRPS, t0)
	f.allow("new", oneRPS, t0.Add(50*time.Second))
	if n := f.sweep(t0.Add(70 * time.Second)); n != 1 {
		t.Fatalf("swept %d, want 1", n)
	}
	if _, ok := f.items["new"]; !ok || f.len() != 1 {
		t.Fatalf("wrong entries after sweep: %d", f.len())
	}
}

func TestFallbackConcurrentNeverExceedsBurst(t *testing.T) {
	f := newFallback(100, time.Minute)
	b := ratelimit.Budget{Rate: 1, Period: time.Hour, Burst: 10}
	now := time.Unix(1000, 0)
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := f.allow("hot", b, now); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 10 {
		t.Fatalf("allowed %d of 200 concurrent requests, want exactly burst=10", allowed.Load())
	}
}

func deadRedis() *redis.Client {
	return redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 20 * time.Millisecond,
		ReadTimeout: 20 * time.Millisecond, WriteTimeout: 20 * time.Millisecond, MaxRetries: -1})
}

// Adapted from Codex spikes/rate TestAdapterFallsBackWhenRedisUnavailable.
func TestAdapterFallsBackWhenRedisUnavailable(t *testing.T) {
	c := deadRedis()
	defer c.Close()
	a := NewRateLimiter(c, 4)
	var seen []string
	a.Observe = func(backend, result string) { seen = append(seen, backend+"/"+result) }
	d := a.Allow(context.Background(), "rl:rider_location:actor:a", oneRPS)
	if d.Backend != "local" || !d.Allowed {
		t.Fatalf("fallback decision=%+v", d)
	}
	d = a.Allow(context.Background(), "rl:rider_location:actor:a", oneRPS)
	if d.Backend != "local" || d.Allowed || d.RetryAfter <= 0 {
		t.Fatalf("fallback must still limit: %+v", d)
	}
	if len(seen) != 2 || seen[0] != "local/allowed" || seen[1] != "local/limited" {
		t.Fatalf("observed %v", seen)
	}
}

func TestBreakerSkipsRedisDuringCooldown(t *testing.T) {
	c := deadRedis()
	defer c.Close()
	var dials atomic.Int64
	c.AddHook(dialCounter{&dials})
	a := NewRateLimiter(c, 16)
	a.Cooldown = time.Hour
	for i := 0; i < 20; i++ {
		a.Allow(context.Background(), "k", ratelimit.Budget{Rate: 100, Period: time.Second, Burst: 100})
	}
	if dials.Load() != 3 {
		t.Fatalf("redis attempted %d times, want 3 (threshold) then none during cooldown", dials.Load())
	}
	// After the cooldown the adapter tries Redis again.
	a.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	a.Allow(context.Background(), "k", oneRPS)
	if dials.Load() != 4 {
		t.Fatalf("redis not retried after cooldown: %d", dials.Load())
	}
}

func TestClientCancellationDoesNotTripBreaker(t *testing.T) {
	c := deadRedis()
	defer c.Close()
	a := NewRateLimiter(c, 16)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.Allow(ctx, "k", oneRPS)
	if a.downUntil.Load() != 0 {
		t.Fatal("a cancelled request marked Redis down")
	}
}

type dialCounter struct{ n *atomic.Int64 }

func (d dialCounter) DialHook(next redis.DialHook) redis.DialHook { return next }
func (d dialCounter) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "evalsha" {
			d.n.Add(1)
		}
		return next(ctx, cmd)
	}
}
func (d dialCounter) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func TestIsolatedFailuresDoNotOpenBreaker(t *testing.T) {
	a := NewRateLimiter(deadRedis(), 16)
	a.Cooldown = time.Hour
	// Two failures, then the breaker would need a third consecutive one.
	a.Allow(context.Background(), "k", oneRPS)
	a.Allow(context.Background(), "k", oneRPS)
	if a.downUntil.Load() != 0 {
		t.Fatal("breaker opened before the threshold")
	}
	a.failures.Store(0) // a success in between resets the count
	a.Allow(context.Background(), "k", oneRPS)
	if a.downUntil.Load() != 0 {
		t.Fatal("breaker opened on a non-consecutive failure")
	}
	a.Allow(context.Background(), "k", oneRPS)
	a.Allow(context.Background(), "k", oneRPS)
	if a.downUntil.Load() == 0 {
		t.Fatal("breaker did not open after 3 consecutive failures")
	}
}
