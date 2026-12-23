package apperr

import (
	"errors"
	"sync"
	"testing"
)

// Shared sentinels must not be mutated by WithCause/WithDetails: concurrent
// requests used to race on (and leak causes through) the same *Error. The
// concurrent part fails under -race on the old in-place implementation; the
// assertions fail without -race.
func TestWithCauseAndDetailsNeverMutateSharedSentinel(t *testing.T) {
	sentinel := New(KindUnavailable, "LOCATION_UNAVAILABLE", "retry")
	a := sentinel.WithCause(errors.New("redis down"))
	b := sentinel.WithDetails(map[string]any{"field": "x"})
	if sentinel.Cause != nil || sentinel.Details != nil {
		t.Fatalf("sentinel mutated: cause=%v details=%v", sentinel.Cause, sentinel.Details)
	}
	if a == sentinel || b == sentinel || a.Cause == nil || b.Details == nil {
		t.Fatal("WithCause/WithDetails must return a modified copy")
	}
	if !errors.Is(a, sentinel) || !errors.Is(b, sentinel) {
		t.Fatal("copies must still match the sentinel with errors.Is")
	}
	if errors.Is(a, New(KindUnavailable, "OTHER", "retry")) {
		t.Fatal("a different code must not match")
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); _ = sentinel.WithCause(errors.New("x")).Error() }()
		go func() { defer wg.Done(); _ = sentinel.Error() }()
	}
	wg.Wait()
}
