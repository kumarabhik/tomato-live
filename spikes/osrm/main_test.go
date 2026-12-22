package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOSRMAdapterCoordinateUnitsAndFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "13.388860,52.517037;13.397634,52.529407") {
			t.Fatalf("coordinate order: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"code":"Ok","routes":[{"distance":1888,"duration":260.4}]}`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTP: &http.Client{}, FallbackMetersPerSecond: 5}
	got := c.Route(context.Background(), []Point{{13.388860, 52.517037}, {13.397634, 52.529407}})
	if got.Fallback || *got.DistanceMeters != 1888 || *got.DurationSeconds != 260.4 {
		t.Fatalf("%+v", got)
	}
}
func TestOSRMTimeoutFallsBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(100 * time.Millisecond) }))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTP: &http.Client{}, FallbackMetersPerSecond: 5}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	got := c.Route(ctx, []Point{{0, 0}, {.01, .01}})
	if !got.Fallback || got.DistanceMeters == nil || got.DurationSeconds == nil {
		t.Fatalf("%+v", got)
	}
}
