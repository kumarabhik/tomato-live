package osrm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tomatolive/internal/domain/geo"
)

var pts = []geo.Point{{Lat: 12.9716, Lng: 77.5946}, {Lat: 12.9750, Lng: 77.6000}, {Lat: 12.9700, Lng: 77.6050}}

func fake(t *testing.T, status int, body string, delay time.Duration, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !strings.HasPrefix(r.URL.Path, "/route/v1/driving/77.594600,12.971600;") {
			t.Errorf("longitude must come first: %s", r.URL.Path)
		}
		// Every point carries a bounded snap radius so out-of-extract
		// coordinates fail instead of snapping to an arbitrary road.
		if got := r.URL.Query().Get("radiuses"); got != "1000;1000;1000" && got != "1000;1000" {
			t.Errorf("radiuses = %q, want one 1000 m radius per point", got)
		}
		time.Sleep(delay)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLegsParsesAndCaches(t *testing.T) {
	var hits atomic.Int32
	srv := fake(t, 200, `{"code":"Ok","routes":[{"legs":[{"duration":165.3},{"duration":185.6}]}]}`, 0, &hits)
	c := &Client{BaseURL: srv.URL}
	legs, err := c.Legs(context.Background(), pts)
	if err != nil || len(legs) != 2 || legs[0] != 166 || legs[1] != 186 {
		t.Fatalf("legs %v err %v", legs, err)
	}
	if _, err := c.Legs(context.Background(), pts); err != nil || hits.Load() != 1 {
		t.Fatalf("second call must hit the cache: hits=%d err=%v", hits.Load(), err)
	}
}

func TestLegsFailuresReturnErrors(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		delay  time.Duration
	}{
		"no route":        {400, `{"code":"NoRoute"}`, 0},
		"null duration":   {200, `{"code":"Ok","routes":[{"legs":[{"duration":null},{"duration":1}]}]}`, 0},
		"wrong leg count": {200, `{"code":"Ok","routes":[{"legs":[{"duration":1}]}]}`, 0},
		"malformed":       {200, `not json`, 0},
		"timeout":         {200, `{"code":"Ok","routes":[{"legs":[{"duration":1},{"duration":1}]}]}`, 200 * time.Millisecond},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var hits atomic.Int32
			srv := fake(t, tc.status, tc.body, tc.delay, &hits)
			c := &Client{BaseURL: srv.URL, Timeout: 50 * time.Millisecond}
			if legs, err := c.Legs(context.Background(), pts); err == nil {
				t.Fatalf("want error, got %v", legs)
			}
		})
	}
	c := &Client{BaseURL: "http://127.0.0.1:1", Timeout: 100 * time.Millisecond}
	if _, err := c.Legs(context.Background(), pts); err == nil {
		t.Fatal("unreachable engine must error")
	}
}

// TestLegsAgainstRealEngine runs against a self-hosted upstream OSRM engine
// when TEST_OSRM_URL is set (see deploy/osrm/README.md). It is skipped, and
// reported as skipped, otherwise.
func TestLegsAgainstRealEngine(t *testing.T) {
	base := os.Getenv("TEST_OSRM_URL")
	if base == "" {
		t.Skip("TEST_OSRM_URL not set: real OSRM engine not exercised")
	}
	c := &Client{BaseURL: base, Timeout: 2 * time.Second}
	legs, err := c.Legs(context.Background(), pts)
	if err != nil {
		t.Fatal(err)
	}
	if len(legs) != 2 || legs[0] <= 0 || legs[1] <= 0 {
		t.Fatalf("real engine legs: %v", legs)
	}
	t.Logf("real OSRM legs (synthetic grid): %v s", legs)
}
