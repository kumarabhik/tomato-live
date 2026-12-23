package observability

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// TracingEnabled reports whether an OTLP endpoint is configured.
func TracingEnabled() bool {
	return os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" || os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != ""
}

// SetupTracing installs an OpenTelemetry tracer provider exporting over
// OTLP/HTTP when OTEL_EXPORTER_OTLP_ENDPOINT (or the traces-specific variant)
// is set; otherwise tracing stays the OpenTelemetry no-op and nothing leaves
// the process. Standard OTEL_* variables (headers, sampler) apply. The global
// propagator is left as the default no-op, so trace headers sent by public
// clients are ignored (they cannot force sampling or join our traces).
func SetupTracing(ctx context.Context, service string) (shutdown func(context.Context) error, err error) {
	if !TracingEnabled() {
		return func(context.Context) error { return nil }, nil
	}
	exp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	res := resource.NewSchemaless(attribute.String("service.name", service))
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp, sdktrace.WithBatchTimeout(2*time.Second)), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}

// TraceHTTP starts one server span per request. Health probes are not
// traced. Only bounded, non-personal attributes are recorded: method, route
// template (NameSpan) and status code. The raw path, query string, client
// address and user agent are deliberately NOT recorded (otelhttp records all
// of them; P3 batch 7 evidence), so ids, tokens or PII cannot reach the trace
// backend.
func TraceHTTP(h http.Handler) http.Handler {
	tracer := otel.Tracer("tomatolive/http")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/health/") {
			h.ServeHTTP(w, r)
			return
		}
		method := boundedMethod(r.Method)
		ctx, span := tracer.Start(r.Context(), method, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("http.request.method", method)))
		defer span.End()
		rec := &spanRecorder{ResponseWriter: w}
		h.ServeHTTP(rec, r.WithContext(ctx))
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		span.SetAttributes(attribute.Int("http.response.status_code", status))
		if status >= 500 {
			span.SetStatus(codes.Error, http.StatusText(status))
		}
	})
}

// spanRecorder captures the status while keeping Flush/Unwrap working for
// SSE (http.ResponseController).
type spanRecorder struct {
	http.ResponseWriter
	status int
}

func (s *spanRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *spanRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *spanRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *spanRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// NameSpan renames the current request span to its route template and
// records it as http.route.
func NameSpan(ctx context.Context, route string) {
	if route != "" {
		sp := trace.SpanFromContext(ctx)
		sp.SetName(route)
		sp.SetAttributes(attribute.String("http.route", route))
	}
}
