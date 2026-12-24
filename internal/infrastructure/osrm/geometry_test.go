package osrm

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestGeometryParsesLine(t *testing.T) {
	var hits atomic.Int32
	srv := fake(t, 200, `{"code":"Ok","routes":[{"distance":1500.5,"duration":300,"geometry":{"type":"LineString","coordinates":[[77.5946,12.9716],[77.6,12.975],[77.605,12.97]]}}]}`, 0, &hits)
	g, err := (&Client{BaseURL: srv.URL}).Geometry(context.Background(), pts)
	if err != nil || len(g.Coordinates) != 3 || g.DistanceM != 1500.5 || g.DurationS != 300 || g.Coordinates[0][0] != 77.5946 {
		t.Fatalf("geometry %+v %v", g, err)
	}
}

func TestGeometryFailuresAreErrors(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		delay  time.Duration
	}{
		"no segment":     {400, `{"code":"NoSegment"}`, 0},
		"not ok":         {200, `{"code":"NoRoute","routes":[]}`, 0},
		"one point":      {200, `{"code":"Ok","routes":[{"distance":1,"duration":1,"geometry":{"type":"LineString","coordinates":[[1,1]]}}]}`, 0},
		"bad type":       {200, `{"code":"Ok","routes":[{"distance":1,"duration":1,"geometry":{"type":"Point","coordinates":[[1,1],[2,2]]}}]}`, 0},
		"bad coord":      {200, `{"code":"Ok","routes":[{"distance":1,"duration":1,"geometry":{"type":"LineString","coordinates":[[1,1],[200,2]]}}]}`, 0},
		"no distance":    {200, `{"code":"Ok","routes":[{"duration":1,"geometry":{"type":"LineString","coordinates":[[1,1],[2,2]]}}]}`, 0},
		"not json":       {200, `<html>`, 0},
		"slow (timeout)": {200, `{"code":"Ok"}`, 300 * time.Millisecond},
	}
	for name, c := range cases {
		var hits atomic.Int32
		srv := fake(t, c.status, c.body, c.delay, &hits)
		if _, err := (&Client{BaseURL: srv.URL, Timeout: 50 * time.Millisecond}).Geometry(context.Background(), pts); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := (&Client{BaseURL: "http://127.0.0.1:1"}).Geometry(context.Background(), pts[:1]); err == nil {
		t.Error("a single point must be refused")
	}
}
