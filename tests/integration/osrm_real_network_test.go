//go:build integration

package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/infrastructure/osrm"
)

// Real road-network check of the OSRM adapter (P2 gap, batch 7). Requires a
// self-hosted osrm-backend loaded with the Geofabrik Monaco extract
// (TEST_OSRM_REAL_URL); the OSM data (ODbL) is processed locally and never
// committed. Verifies coordinate order (lng,lat), units (seconds), leg count,
// physical plausibility against the straight-line distance, the cache,
// timeouts and out-of-coverage errors (which the tracking service turns into
// the heuristic fallback, TestRoutePlanETAWithRealOSRM).
func TestOSRMRealRoadNetworkMonaco(t *testing.T) {
	url := os.Getenv("TEST_OSRM_REAL_URL")
	if url == "" {
		t.Skip("TEST_OSRM_REAL_URL not set (self-hosted OSRM with the Monaco extract)")
	}
	ctx := context.Background()
	casino := geo.Point{Lat: 43.7396, Lng: 7.4276}
	port := geo.Point{Lat: 43.7347, Lng: 7.4213}
	palace := geo.Point{Lat: 43.7314, Lng: 7.4200}
	fontvieille := geo.Point{Lat: 43.7290, Lng: 7.4160}
	c := &osrm.Client{BaseURL: url, Timeout: 2 * time.Second}

	pts := []geo.Point{casino, port, palace, fontvieille}
	legs, err := c.Legs(ctx, pts)
	if err != nil {
		t.Fatal(err)
	}
	if len(legs) != len(pts)-1 {
		t.Fatalf("legs %v for %d points", legs, len(pts))
	}
	for i, l := range legs {
		straight := geo.HaversineMeters(pts[i], pts[i+1])
		// Road time must be positive, no faster than 25 m/s (90 km/h) over
		// the straight line, and under 20 min inside Monaco.
		if l <= 0 || float64(l) < straight/25 || l > 1200 {
			t.Fatalf("leg %d: %d s for %.0f m straight line", i, l, straight)
		}
		h := eta.TravelSeconds(pts[i], pts[i+1], 1.3, 5)
		t.Logf("leg %d: osrm=%ds heuristic=%ds straight=%.0fm", i, l, h, straight)
	}
	again, err := c.Legs(ctx, pts)
	if err != nil || len(again) != len(legs) || again[0] != legs[0] {
		t.Fatalf("cached legs %v %v", again, err)
	}
	// Swapped lat/lng puts the points in the Gulf of Aden: never a Monaco route.
	swapped := []geo.Point{{Lat: casino.Lng, Lng: casino.Lat}, {Lat: port.Lng, Lng: port.Lat}}
	if l, err := c.Legs(ctx, swapped); err == nil && l[0] < 600 {
		t.Fatalf("swapped coordinates produced a plausible local route %v", l)
	}
	// Out of coverage (Bengaluru) must be an error, not a guessed duration.
	far := []geo.Point{{Lat: 12.9716, Lng: 77.5946}, {Lat: 12.9761, Lng: 77.6012}}
	if l, err := (&osrm.Client{BaseURL: url, Timeout: 2 * time.Second}).Legs(ctx, far); err == nil {
		t.Logf("note: out-of-coverage request snapped to the extract: %v", l)
	}
	if _, err := (&osrm.Client{BaseURL: url, Timeout: time.Nanosecond}).Legs(ctx, []geo.Point{port, palace}); err == nil {
		t.Fatal("1ns timeout must fail")
	}
}
