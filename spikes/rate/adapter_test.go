package main

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestFallbackIsActorIsolatedAndBounded(t *testing.T) {
	f := newFallback(1, 1, 2)
	if ok, _ := f.allow("actor:a"); !ok {
		t.Fatal("first actor request denied")
	}
	if ok, _ := f.allow("actor:a"); ok {
		t.Fatal("second actor request allowed")
	}
	if ok, _ := f.allow("actor:b"); !ok {
		t.Fatal("actor isolation failed")
	}
	if ok, _ := f.allow("actor:c"); !ok {
		t.Fatal("new bounded key denied")
	}
	if len(f.items) > 2 {
		t.Fatalf("fallback grew beyond bound: %d", len(f.items))
	}
}

func TestAdapterFallsBackWhenRedisUnavailable(t *testing.T) {
	c := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 20 * time.Millisecond, ReadTimeout: 20 * time.Millisecond, WriteTimeout: 20 * time.Millisecond})
	a := NewAdapter(c, 1, 1, 4)
	d := a.Allow(context.Background(), "gps", "actor-a")
	if d.Backend != "local-fallback" || !d.Allowed {
		t.Fatalf("fallback decision=%+v", d)
	}
}
