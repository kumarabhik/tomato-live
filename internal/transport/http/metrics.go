package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/observability"
)

type routeKey struct{}

// routeBox carries the matched route template from the router back to the
// outer middlewares (logging, metrics); handlers below may copy the request.
type routeBox struct{ route string }

// withMetrics counts every request by route template, method and status
// (never by raw path) and observes latency for non-streaming routes.
func withMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		box := &routeBox{}
		r = r.WithContext(context.WithValue(r.Context(), routeKey{}, box))
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		observability.HTTPInflight(1)
		defer func() {
			observability.HTTPInflight(-1)
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			observability.HTTP(box.route, r.Method, status, time.Since(start), strings.HasSuffix(box.route, "/track"))
		}()
		next.ServeHTTP(rec, r)
	})
}

// setRoute records the matched route template for the outer middlewares and
// renames the trace span (no-op when tracing is off).
func setRoute(ctx context.Context, route string) {
	if b, ok := ctx.Value(routeKey{}).(*routeBox); ok {
		b.route = route
	}
	observability.NameSpan(ctx, route)
}

func routeOf(r *http.Request) string {
	if b, ok := r.Context().Value(routeKey{}).(*routeBox); ok && b.route != "" {
		return b.route
	}
	return r.Pattern
}

// errorCode returns the stable apperr code of err, or "INTERNAL".
func errorCode(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return "INTERNAL"
}
