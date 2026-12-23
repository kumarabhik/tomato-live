package osrm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func tableServer(t *testing.T, status int, body string, delay time.Duration) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/table/v1/driving/77.594600,12.971600;") {
			t.Errorf("longitude must come first: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("annotations"); got != "duration,distance" {
			t.Errorf("annotations = %q", got)
		}
		if got := r.URL.Query().Get("radiuses"); got != "1000;1000;1000" {
			t.Errorf("radiuses = %q", got)
		}
		time.Sleep(delay)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTableParsesSquareMatrices(t *testing.T) {
	srv := tableServer(t, 200, `{"code":"Ok",
	  "durations":[[0,10.2,20],[11,0,9.9],[21,8,0]],
	  "distances":[[0,100.4,200],[110,0,99],[210,80,0]]}`, 0)
	c := &Client{BaseURL: srv.URL}
	dur, dist, err := c.Table(context.Background(), pts)
	if err != nil {
		t.Fatal(err)
	}
	if dur[0][1] != 11 || dur[1][2] != 10 || dist[0][1] != 101 || dist[2][1] != 80 {
		t.Fatalf("unexpected rounding: %v %v", dur, dist)
	}
}

func TestTableFailuresReturnErrors(t *testing.T) {
	cases := map[string]string{
		"null cell":   `{"code":"Ok","durations":[[0,null,1],[1,0,1],[1,1,0]],"distances":[[0,1,1],[1,0,1],[1,1,0]]}`,
		"short row":   `{"code":"Ok","durations":[[0,1],[1,0,1],[1,1,0]],"distances":[[0,1,1],[1,0,1],[1,1,0]]}`,
		"negative":    `{"code":"Ok","durations":[[0,-1,1],[1,0,1],[1,1,0]],"distances":[[0,1,1],[1,0,1],[1,1,0]]}`,
		"no distance": `{"code":"Ok","durations":[[0,1,1],[1,0,1],[1,1,0]]}`,
		"code":        `{"code":"NoSegment"}`,
		"garbage":     `not json`,
	}
	for name, body := range cases {
		srv := tableServer(t, 200, body, 0)
		if _, _, err := (&Client{BaseURL: srv.URL}).Table(context.Background(), pts); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	slow := tableServer(t, 200, `{"code":"Ok"}`, 200*time.Millisecond)
	_, _, err := (&Client{BaseURL: slow.URL, Timeout: 30 * time.Millisecond}).Table(context.Background(), pts)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected timeout, got %v", err)
	}
	if _, _, err := (&Client{BaseURL: "http://127.0.0.1:1"}).Table(context.Background(), pts); err == nil {
		t.Fatal("unreachable engine must fail")
	}
}

// TestTableAgainstRealEngine uses a self-hosted OSRM when TEST_OSRM_URL is set.
func TestTableAgainstRealEngine(t *testing.T) {
	base := os.Getenv("TEST_OSRM_URL")
	if base == "" {
		t.Skip("TEST_OSRM_URL not set: real OSRM engine not exercised")
	}
	dur, dist, err := (&Client{BaseURL: base, Timeout: 2 * time.Second}).Table(context.Background(), pts)
	if err != nil {
		t.Fatal(err)
	}
	if dur[0][1] <= 0 || dist[0][1] <= 0 || dur[1][1] != 0 {
		t.Fatalf("real engine table: %v %v", dur, dist)
	}
	t.Logf("real OSRM table (synthetic grid): durations %v distances %v", dur, dist)
}
