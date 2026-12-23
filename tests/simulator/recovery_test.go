package simulator_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"tomatolive/internal/simulator"
)

func TestStatusWithRecoveryReconcilesAmbiguousWrite(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			posts.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(simulator.Order{ID: "order-1", Status: "DELIVERED"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	m := simulator.NewMetrics(1)
	r := simulator.NewRunner(simulator.Config{TransientRetries: 3, RetryBackoff: time.Millisecond}, simulator.NewClient(srv.URL, time.Second, m), m)
	if err := r.StatusWithRecovery(context.Background(), "order-1", "DELIVERED", "token"); err != nil {
		t.Fatal(err)
	}
	if got := posts.Load(); got != 1 {
		t.Fatalf("reconciliation should avoid duplicate status writes, got %d POSTs", got)
	}
}

func TestStatusWithRecoveryDoesNotRetryPermanentError(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		w.WriteHeader(http.StatusConflict)
	}))
	defer srv.Close()
	m := simulator.NewMetrics(1)
	r := simulator.NewRunner(simulator.Config{TransientRetries: 5, RetryBackoff: time.Millisecond}, simulator.NewClient(srv.URL, time.Second, m), m)
	if err := r.StatusWithRecovery(context.Background(), "order-1", "DELIVERED", "token"); err == nil {
		t.Fatal("permanent conflict must remain an error")
	}
	if got := posts.Load(); got != 1 {
		t.Fatalf("permanent error was retried %d times", got)
	}
}
