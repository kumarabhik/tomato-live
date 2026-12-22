package observability

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Spans carry only method, route template and status: never the raw path,
// query string, client address or user agent.
func TestTraceHTTPRecordsOnlyBoundedAttributes(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer otel.SetTracerProvider(prev)

	h := TraceHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		NameSpan(r.Context(), "GET /api/orders/{id}")
		if _, ok := w.(http.Flusher); !ok {
			t.Error("writer lost http.Flusher (SSE would break)")
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/orders/6f1c2b9e-1c1a-4c43-9a51-0d2c0a1f3e77?token=secret-value", nil)
	req.Header.Set("User-Agent", "private-agent")
	req.RemoteAddr = "203.0.113.9:4444"
	h.ServeHTTP(httptest.NewRecorder(), req)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health/live", nil))

	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1 (health not traced)", len(spans))
	}
	sp := spans[0]
	if sp.Name() != "GET /api/orders/{id}" {
		t.Fatalf("name %q", sp.Name())
	}
	got := map[string]string{}
	for _, a := range sp.Attributes() {
		got[string(a.Key)] = a.Value.Emit()
	}
	want := map[string]string{"http.request.method": "GET", "http.route": "GET /api/orders/{id}", "http.response.status_code": "404"}
	if len(got) != len(want) {
		t.Fatalf("attributes %v, want exactly %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %q, want %q", k, got[k], v)
		}
	}
	for _, v := range got {
		for _, leak := range []string{"secret-value", "6f1c2b9e", "203.0.113.9", "private-agent"} {
			if strings.Contains(v, leak) {
				t.Fatalf("leaked %s", leak)
			}
		}
	}
}
