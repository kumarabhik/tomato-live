package auth

import (
	"os"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// TestBcryptContentionProbe (batch 9, P4 hardening evaluation) measures how
// a burst of concurrent bcrypt comparisons delays an unrelated short task
// (stand-in for the rate limiter's 50 ms-deadline Redis call), with
// unbounded concurrency versus a semaphore. Opt-in: BCRYPT_PROBE=1.
func TestBcryptContentionProbe(t *testing.T) {
	if os.Getenv("BCRYPT_PROBE") == "" {
		t.Skip("BCRYPT_PROBE not set (measurement, not a regression test)")
	}
	prev := runtime.GOMAXPROCS(2) // the API container's CPU limit
	defer runtime.GOMAXPROCS(prev)
	hash, _ := bcrypt.GenerateFromPassword([]byte("pw"), bcryptCost)
	run := func(limit int) (p50, p99, max, total time.Duration) {
		var sem chan struct{}
		if limit > 0 {
			sem = make(chan struct{}, limit)
		}
		stop := make(chan struct{})
		var lat []time.Duration
		var mu sync.Mutex
		var probe sync.WaitGroup
		probe.Add(1)
		go func() { // 1 ms task every 5 ms; records its wake-up delay
			defer probe.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				want := time.Now().Add(5 * time.Millisecond)
				time.Sleep(5 * time.Millisecond)
				d := time.Since(want)
				mu.Lock()
				lat = append(lat, d)
				mu.Unlock()
			}
		}()
		start := time.Now()
		var wg sync.WaitGroup
		for i := 0; i < 60; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if sem != nil {
					sem <- struct{}{}
					defer func() { <-sem }()
				}
				_ = bcrypt.CompareHashAndPassword(hash, []byte("wrong"))
			}()
		}
		wg.Wait()
		total = time.Since(start)
		close(stop)
		probe.Wait()
		sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
		return lat[len(lat)/2], lat[len(lat)*99/100], lat[len(lat)-1], total
	}
	for _, limit := range []int{0, 2, 1} {
		p50, p99, max, total := run(limit)
		name := "unbounded"
		if limit > 0 {
			name = "semaphore=" + string(rune('0'+limit))
		}
		t.Logf("60 concurrent failed logins (cost %d, GOMAXPROCS=2), %s: burst took %s; probe wake-up delay p50 %s p99 %s max %s",
			bcryptCost, name, total.Round(time.Millisecond), p50.Round(time.Microsecond), p99.Round(time.Microsecond), max.Round(time.Microsecond))
	}
}
