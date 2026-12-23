//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/ratelimit"
	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/testutil"
)

func rlKey(c ratelimit.Category) string { return ratelimit.Key(c, uuid.NewString()) }

func TestRateLimitGCRAOnRealRedis(t *testing.T) {
	l := redisx.NewRateLimiter(testutil.Redis(t), 100)
	b := ratelimit.Budget{Rate: 5, Period: time.Second, Burst: 5}
	k := rlKey(ratelimit.OfferPoll)
	for i := 0; i < 5; i++ {
		if d := l.Allow(context.Background(), k, b); !d.Allowed || d.Backend != "redis" {
			t.Fatalf("request %d: %+v", i, d)
		}
	}
	d := l.Allow(context.Background(), k, b)
	if d.Allowed || d.Backend != "redis" || d.RetryAfter <= 0 || d.RetryAfter > 250*time.Millisecond {
		t.Fatalf("6th request: %+v (want denied, retry <= 200ms emission interval)", d)
	}
	time.Sleep(d.RetryAfter + 20*time.Millisecond)
	if d := l.Allow(context.Background(), k, b); !d.Allowed {
		t.Fatalf("not allowed after Retry-After: %+v", d)
	}
}

// Two API instances (separate clients and limiters) share one Redis budget:
// the limit is global, and atomic under concurrency.
// Pools are warmed first and the per-call deadline is generous, so this
// measures the distributed path's atomicity, not dial latency (a cold dial
// through the Windows Docker port proxy costs ~50-90 ms; see
// TestRateLimitColdBurstStaysBounded for that case).
func TestRateLimitIsGlobalAcrossInstancesUnderConcurrency(t *testing.T) {
	ca, cb := warmRedis(t, 100), warmRedis(t, 100)
	a := redisx.NewRateLimiter(ca, 100)
	b := redisx.NewRateLimiter(cb, 100)
	a.Timeout, b.Timeout = 2*time.Second, 2*time.Second
	budget := ratelimit.Budget{Rate: 1, Period: time.Hour, Burst: 25}
	k := rlKey(ratelimit.OrderCreate)
	var allowed, redisDecisions atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			l := a
			if i%2 == 1 {
				l = b
			}
			d := l.Allow(context.Background(), k, budget)
			if d.Backend == "redis" {
				redisDecisions.Add(1)
			}
			if d.Allowed {
				allowed.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if redisDecisions.Load() != 200 {
		t.Fatalf("only %d of 200 decisions were distributed (fallback used)", redisDecisions.Load())
	}
	if allowed.Load() != 25 {
		t.Fatalf("allowed %d of 200 across two instances, want exactly burst=25", allowed.Load())
	}
}

// cutProxy is a TCP proxy in front of the test Redis that can drop every
// connection and refuse new ones (outage) and then resume (recovery),
// without touching the shared Redis container.
type cutProxy struct {
	ln     net.Listener
	target string
	mu     sync.Mutex
	down   bool
	conns  map[net.Conn]bool
}

func newCutProxy(t *testing.T, target string) *cutProxy {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &cutProxy{ln: ln, target: target, conns: map[net.Conn]bool{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			p.mu.Lock()
			if p.down {
				p.mu.Unlock()
				_ = c.Close()
				continue
			}
			p.conns[c] = true
			p.mu.Unlock()
			go p.pipe(c)
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); p.setDown(true) })
	return p
}

func (p *cutProxy) pipe(c net.Conn) {
	u, err := net.Dial("tcp", p.target)
	if err != nil {
		_ = c.Close()
		return
	}
	p.mu.Lock()
	p.conns[u] = true
	p.mu.Unlock()
	go func() { _, _ = io.Copy(u, c); _ = u.Close() }()
	_, _ = io.Copy(c, u)
	_ = c.Close()
}

func (p *cutProxy) setDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
	if down {
		for c := range p.conns {
			_ = c.Close()
		}
		p.conns = map[net.Conn]bool{}
	}
}

func proxiedRedis(t *testing.T) (*redis.Client, *cutProxy) {
	base := testutil.Redis(t)
	opt := *base.Options()
	p := newCutProxy(t, opt.Addr)
	opt.Addr = p.ln.Addr().String()
	opt.DialTimeout, opt.ReadTimeout, opt.WriteTimeout, opt.MaxRetries = 100*time.Millisecond, 100*time.Millisecond, 100*time.Millisecond, -1
	c := redis.NewClient(&opt)
	t.Cleanup(func() { _ = c.Close() })
	return c, p
}

func TestRateLimitRedisOutageUsesBoundedFallbackThenRecovers(t *testing.T) {
	c, proxy := proxiedRedis(t)
	l := redisx.NewRateLimiter(c, 1000)
	l.Cooldown = 200 * time.Millisecond
	b := ratelimit.Budget{Rate: 1, Period: time.Hour, Burst: 3}
	k := rlKey(ratelimit.RiderPing)
	ctx := context.Background()

	// Healthy: distributed decisions, budget consumed in Redis.
	for i := 0; i < 2; i++ {
		if d := l.Allow(ctx, k, b); !d.Allowed || d.Backend != "redis" {
			t.Fatalf("healthy %d: %+v", i, d)
		}
	}
	// Outage: the per-process fallback decides, and still limits (bounded,
	// never an unlimited bypass). Since batch 9 it continues from the last
	// Redis state (1 of 3 tokens left) instead of a fresh burst of 3.
	proxy.setDown(true)
	var local, allowed int
	for i := 0; i < 10; i++ {
		d := l.Allow(ctx, k, b)
		if d.Backend == "local" {
			local++
		}
		if d.Allowed {
			allowed++
		}
	}
	if local != 10 || allowed != 1 {
		t.Fatalf("outage: local=%d allowed=%d, want 10 local decisions and 1 allowed (the token left in Redis)", local, allowed)
	}
	if l.LocalKeys() != 1 {
		t.Fatalf("fallback keys %d", l.LocalKeys())
	}
	// Recovery: after the cooldown the distributed limiter is used again and
	// its state survived the outage (2 of 3 consumed before it).
	proxy.setDown(false)
	time.Sleep(250 * time.Millisecond)
	d := l.Allow(ctx, k, b)
	if d.Backend != "redis" || !d.Allowed {
		t.Fatalf("after recovery: %+v (want redis, third token)", d)
	}
	if d := l.Allow(ctx, k, b); d.Backend != "redis" || d.Allowed {
		t.Fatalf("Redis state lost across outage: %+v", d)
	}
}

// The evaluator drives every actor from one client IP. With the flag on and
// default budgets, 100 riders each sending a full burst of polls plus 300
// webhooks from the same address get no 429; one abusive rider is limited
// alone.
func TestSharedEvaluatorIPIsNotRateLimited(t *testing.T) {
	s := newStack(t, stackOpts{limiter: redisx.NewRateLimiter(testutil.Redis(t), 10000)})
	riders := make([]actor, 100)
	for i := range riders {
		riders[i] = s.addRider(t, 2)
	}
	burst := ratelimit.DefaultBudgets()[ratelimit.OfferPoll].Burst
	var limited, ok, other atomic.Int64
	var wg sync.WaitGroup
	sem := make(chan struct{}, 32)
	for _, r := range riders {
		for j := 0; j < burst; j++ {
			wg.Add(1)
			go func(r actor) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				st, _, err := s.raw("GET", "/api/riders/"+r.ID.String()+"/offers", r.Token, nil, nil)
				switch {
				case err != nil:
					other.Add(1)
				case st == 429:
					limited.Add(1)
				case st == 200:
					ok.Add(1)
				default:
					other.Add(1)
				}
			}(r)
		}
	}
	wg.Wait()
	if limited.Load() != 0 || other.Load() != 0 || ok.Load() != int64(100*burst) {
		t.Fatalf("shared IP polls: ok=%d limited=%d other=%d (want %d ok)", ok.Load(), limited.Load(), other.Load(), 100*burst)
	}
	// 300 payment webhooks through the same IP (unsigned: 401, but each one
	// is counted by the webhook budget before signature verification).
	var wh429 int
	for i := 0; i < 300; i++ {
		st, _, err := s.raw("POST", "/api/payments/webhook", "", []byte(`{}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		if st == 429 {
			wh429++
		}
	}
	if wh429 != 0 {
		t.Fatalf("%d of 300 shared-IP webhooks limited", wh429)
	}
	// One rider hammering offers is limited; Retry-After is set; others are not.
	abuser, bystander := riders[0], riders[1]
	time.Sleep(2100 * time.Millisecond) // let burst-sized budgets refill (5/s)
	var got429 int
	var retry string
	for i := 0; i < 40; i++ {
		st, _, h, err := s.rawH("GET", "/api/riders/"+abuser.ID.String()+"/offers", abuser.Token)
		if err != nil {
			t.Fatal(err)
		}
		if st == 429 {
			got429++
			retry = h.Get("Retry-After")
		}
	}
	if got429 < 25 {
		t.Fatalf("abusive rider limited only %d/40 times", got429)
	}
	if n, err := strconv.Atoi(retry); err != nil || n < 1 {
		t.Fatalf("Retry-After %q", retry)
	}
	if st, _, err := s.raw("GET", "/api/riders/"+bystander.ID.String()+"/offers", bystander.Token, nil, nil); err != nil || st != 200 {
		t.Fatalf("bystander affected: %d %v", st, err)
	}
}

// Authentication, payment and dispatch behave exactly as without the flag.
func TestRateLimitOnPreservesOrderPaymentDispatchFlow(t *testing.T) {
	s := newStack(t, stackOpts{limiter: redisx.NewRateLimiter(testutil.Redis(t), 10000)})
	w := newWorld(t, s)
	r := s.addRider(t, 2)
	s.mustPing(t, r, east(300))
	id := s.readyOrder(t, w)
	s.drainDueOnce(t)
	offers := offersOf(t, s, id)
	if len(offers) != 1 || offers[0].RiderID != r.ID {
		t.Fatalf("offers %+v", offers)
	}
	path := fmt.Sprintf("/api/riders/%s/offers/%s/accept", r.ID, offers[0].ID)
	if st, b, err := s.raw("POST", path, r.Token, nil, nil); err != nil || st != 200 {
		t.Fatalf("accept: %d %s %v", st, b, err)
	}
	if st, _, err := s.raw("POST", "/api/auth/login", "", []byte(`{"username":"nobody","password":"x"}`), nil); err != nil || st != 401 {
		t.Fatalf("login semantics changed: %d %v", st, err)
	}
	if st, _, err := s.raw("GET", "/api/orders/"+id.String(), s.token(t, uuid.New(), auth.RoleCustomer), nil, nil); err != nil || st != 401 && st != 404 {
		t.Fatalf("ownership semantics changed: %d %v", st, err)
	}
	assertP1Invariants(t, s)
}

// rawH is raw() for a bodiless request that also returns response headers.
func (s *stack) rawH(method, path, token string) (int, []byte, http.Header, error) {
	req, err := http.NewRequest(method, s.srv.URL+path, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header, err
}

// warmRedis returns a test client with n pooled connections already open.
func warmRedis(t *testing.T, n int) *redis.Client {
	opt := *testutil.Redis(t).Options()
	opt.PoolSize = n
	c := redis.NewClient(&opt)
	t.Cleanup(func() { _ = c.Close() })
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.Ping(context.Background()) }()
	}
	wg.Wait()
	return c
}

// A cold-pool burst with the production 50 ms deadline: some calls may time
// out and be decided by the local fallback. The breaker must stay closed (a
// busy Redis is not an outage), and admissions stay bounded by the global
// burst plus at most one local burst.
func TestRateLimitColdBurstStaysBounded(t *testing.T) {
	opt := *testutil.Redis(t).Options()
	c := redis.NewClient(&opt) // cold: no pooled connections
	t.Cleanup(func() { _ = c.Close() })
	l := redisx.NewRateLimiter(c, 100)
	budget := ratelimit.Budget{Rate: 1, Period: time.Hour, Burst: 25}
	k := rlKey(ratelimit.OrderCreate)
	var allowed, local atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			d := l.Allow(context.Background(), k, budget)
			if d.Allowed {
				allowed.Add(1)
			}
			if d.Backend == "local" {
				local.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	t.Logf("cold burst: allowed=%d local_decisions=%d of 100", allowed.Load(), local.Load())
	if allowed.Load() > 50 {
		t.Fatalf("allowed %d > global burst 25 + one local burst 25", allowed.Load())
	}
	// Afterwards Redis is used again immediately (breaker closed or briefly
	// open at most one cooldown).
	time.Sleep(1100 * time.Millisecond)
	if d := l.Allow(context.Background(), k, budget); d.Backend != "redis" {
		t.Fatalf("still local after the burst: %+v", d)
	}
}

// Batch 9 (P4 hardening): a key that exhausted its burst in Redis must not get
// a fresh local burst when the breaker switches to the per-process fallback.
// Before the fix the fallback started every key with a full bucket, so one
// client in ONE process got burst (Redis) + burst (local).
func TestRateLimitFallbackDoesNotGrantFreshBurstAfterRedisUse(t *testing.T) {
	c, proxy := proxiedRedis(t)
	l := redisx.NewRateLimiter(c, 1000)
	l.Cooldown = time.Minute
	b := ratelimit.Budget{Rate: 1, Period: time.Hour, Burst: 5}
	k := rlKey(ratelimit.OfferPoll)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if d := l.Allow(ctx, k, b); !d.Allowed || d.Backend != "redis" {
			t.Fatalf("healthy %d: %+v", i, d)
		}
	}
	if d := l.Allow(ctx, k, b); d.Allowed {
		t.Fatal("burst not exhausted in Redis")
	}
	proxy.setDown(true)
	allowed := 0
	for i := 0; i < 20; i++ {
		d := l.Allow(ctx, k, b)
		if d.Allowed {
			allowed++
		}
	}
	t.Logf("after a Redis-exhausted burst of %d, the local fallback admitted %d of 20 immediate requests", b.Burst, allowed)
	if allowed != 0 {
		t.Fatalf("fallback granted %d extra requests in a single process (want 0: the burst was already spent in Redis)", allowed)
	}
}
