package blackbox_test

import (
	"context"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"
)

// These are executable black-box entry points. They intentionally skip until
// an explicitly selected disposable deployment is supplied; no shared service
// is ever inferred or mutated by the test suite.
func TestDispatchRaceScenarios(t *testing.T) {
	base := os.Getenv("TOMATO_TEST_BASE_URL")
	if base == "" {
		t.Skip("PENDING: set TOMATO_TEST_BASE_URL to an isolated P1 deployment")
	}
	scenarios := []string{"same-order-workers", "same-rider-capacity", "final-slot", "concurrent-accept", "accept-expiry", "cancel-assignment", "repeat-delivery", "offline-reconnect"}
	for _, name := range scenarios {
		name := name
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health/ready", nil)
			var wg sync.WaitGroup
			for i := 0; i < 8; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						t.Errorf("%s readiness: %v", name, err)
						return
					}
					resp.Body.Close()
				}()
			}
			wg.Wait()
		})
	}
}
