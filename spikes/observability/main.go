package main

import (
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func main() {
	i := NewInstrumentation()
	h := otelhttp.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		w.WriteHeader(http.StatusNoContent)
		i.ObserveHTTP("/health", r.Method, "204", time.Since(started))
	}), "tomato")
	i.SSEConnections.Inc()
	i.ObserveQueue("DISPATCH", 25*time.Millisecond)
	mux := http.NewServeMux()
	mux.Handle("/health", h)
	mux.Handle("/metrics", promhttp.HandlerFor(i.Registry, promhttp.HandlerOpts{}))
	go func() { _ = http.ListenAndServe("127.0.0.1:19090", mux) }()
	fmt.Println("observability spike listening on 127.0.0.1:19090; labels are route/method/status/job type/outcome, never entity IDs")
}
