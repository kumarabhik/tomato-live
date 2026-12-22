package observability

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestPGErrorClass(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&pgconn.PgError{Code: "40P01"}, "deadlock"},
		{fmt.Errorf("tx: %w", &pgconn.PgError{Code: "40001"}), "serialization"},
		{&pgconn.PgError{Code: "55P03"}, "lock_not_available"},
		{&pgconn.PgError{Code: "23505"}, "unique_violation"},
		{&pgconn.PgError{Code: "42P01"}, "sqlstate_42"},
		{context.Canceled, "context_canceled"},
		{fmt.Errorf("q: %w", context.DeadlineExceeded), "context_deadline"},
		{errors.New("boom"), "other"},
	}
	for _, c := range cases {
		if got := PGErrorClass(c.err); got != c.want {
			t.Errorf("%v: got %s want %s", c.err, got, c.want)
		}
	}
}

// Client-chosen methods and unmatched paths must not create new series.
func TestHTTPLabelsAreBounded(t *testing.T) {
	before := testutil.CollectAndCount(httpRequests)
	for i := 0; i < 50; i++ {
		HTTP("", fmt.Sprintf("X%d", i), 404, time.Millisecond, false)
	}
	if got := testutil.CollectAndCount(httpRequests) - before; got != 1 {
		t.Fatalf("50 distinct methods on unmatched routes created %d series, want 1", got)
	}
	if v := testutil.ToFloat64(httpRequests.WithLabelValues("unmatched", "OTHER", "404")); v != 50 {
		t.Fatalf("unmatched/OTHER/404 = %v", v)
	}
}

func TestHandlerExposesTomatoMetrics(t *testing.T) {
	DispatchAttempt("reserved")
	SetDelayAggregation([]DelayCount{{Reason: "PREP_DELAY", Assessment: "LATE", Orders: 2}}, time.Unix(1700000000, 0))
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`tomato_dispatch_attempts_total{outcome="reserved"}`,
		`tomato_orders_delay{assessment="LATE",reason="PREP_DELAY"} 2`,
		"go_goroutines", "process_cpu_seconds_total",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	// A new aggregation replaces, not accumulates, the previous one.
	SetDelayAggregation(nil, time.Unix(1700000100, 0))
	if n := testutil.CollectAndCount(delayOrders); n != 0 {
		t.Fatalf("stale delay series after reset: %d", n)
	}
}
