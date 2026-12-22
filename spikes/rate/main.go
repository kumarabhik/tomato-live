package main

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"
)

func main() {
	u := os.Getenv("REDIS_URL")
	if u == "" {
		u = "redis://127.0.0.1:56389/1"
	}
	opt, err := redis.ParseURL(u)
	if err != nil {
		panic(err)
	}
	c := redis.NewClient(opt)
	defer c.Close()
	ctx := context.Background()
	lim := redis_rate.NewLimiter(c)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := lim.Allow(ctx, "codex-rate-spike", redis_rate.PerSecond(5))
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return
			}
			if r.Allowed > 0 {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	fmt.Printf("redis_rate=v10.0.1 concurrent_requests=20 allowed=%d\n", allowed)
}
