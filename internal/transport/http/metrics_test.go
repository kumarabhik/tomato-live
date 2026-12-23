package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"tomatolive/internal/observability"
)

// /metrics lives on a separate internal listener (cmd/tomato serveMetrics);
// the public API handler must never serve it.
func TestMetricsNotOnPublicHandler(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "tomato_http_requests_total") {
		t.Fatalf("public handler served metrics: %d", rec.Code)
	}
}

// Requests are labelled by route template, never by the raw path, so order
// and rider ids cannot become label values.
func TestHTTPMetricsUseRouteTemplates(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	id := uuid.New()
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/orders/"+uuid.NewString(), nil))
	}
	rec := httptest.NewRecorder()
	observability.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	if strings.Contains(body, id.String()[:8]) {
		t.Fatal("raw id leaked into metrics")
	}
	if !strings.Contains(body, `route="GET /api/orders/{id}"`) {
		t.Fatalf("route template label missing:\n%s", grepLines(body, "tomato_http_requests_total"))
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "tomato_http_requests_total") && strings.Count(line, "-") >= 4 {
			t.Fatalf("uuid-like label: %s", line)
		}
	}
}

func grepLines(s, prefix string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
