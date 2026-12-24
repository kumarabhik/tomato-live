package promquery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSnapshotRunsOnlyFixedQueriesAndFiltersLabels(t *testing.T) {
	allowed := map[string]bool{}
	for _, q := range Queries {
		allowed[q.Expr] = true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" || !allowed[r.URL.Query().Get("query")] {
			t.Errorf("unexpected query %s %q", r.URL.Path, r.URL.Query().Get("query"))
		}
		// A label outside the allowlist (instance) must be dropped; NaN is null.
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[
			{"metric":{"outcome":"assigned","job_type":"DISPATCH_ORDER","instance":"worker:9090","result":"done","stage":"engine","job":"tomato-worker"},"value":[1,"2.5"]},
			{"metric":{},"value":[1,"NaN"]}]}}`))
	}))
	defer srv.Close()
	snap := (&Client{BaseURL: srv.URL}).Snapshot(context.Background())
	if !snap.Configured || !snap.Reachable || snap.ReadAt == nil || len(snap.Series) != 2*len(Queries) {
		t.Fatalf("snapshot: %+v", snap)
	}
	for _, s := range snap.Series {
		if _, ok := s.Labels["instance"]; ok {
			t.Fatalf("label outside the allowlist leaked: %+v", s)
		}
	}
	if snap.Series[1].Value != nil || snap.Series[0].Value == nil || *snap.Series[0].Value != 2.5 {
		t.Fatalf("values: %+v %+v", snap.Series[0], snap.Series[1])
	}
}

func TestSnapshotFailureIsReportedNotInvented(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"status":"error","error":"secret internal detail"}`))
	}))
	defer srv.Close()
	snap := (&Client{BaseURL: srv.URL}).Snapshot(context.Background())
	if snap.Reachable || len(snap.Series) != 0 || snap.Error != "query_failed" || strings.Contains(snap.Error, "secret") {
		t.Fatalf("failure: %+v", snap)
	}
	snap = (&Client{BaseURL: "http://127.0.0.1:1"}).Snapshot(context.Background())
	if snap.Reachable || snap.Error == "" || strings.Contains(snap.Error, "127.0.0.1") {
		t.Fatalf("unreachable: %+v", snap)
	}
}
