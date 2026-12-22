package main

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type Instrumentation struct {
	Registry         *prometheus.Registry
	HTTPRequests     *prometheus.CounterVec
	HTTPLatency      *prometheus.HistogramVec
	QueueLag         *prometheus.HistogramVec
	OfferOutcomes    *prometheus.CounterVec
	GPSIngestions    *prometheus.CounterVec
	DBFailures       *prometheus.CounterVec
	WorkerExecutions *prometheus.CounterVec
	RedisFailures    *prometheus.CounterVec
	SSEConnections   prometheus.Gauge
}

func NewInstrumentation() *Instrumentation {
	r := prometheus.NewRegistry()
	i := &Instrumentation{Registry: r,
		HTTPRequests:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "tomato_http_requests_total"}, []string{"route", "method", "status"}),
		HTTPLatency:      prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "tomato_http_request_duration_seconds"}, []string{"route", "method"}),
		QueueLag:         prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "tomato_dispatch_queue_lag_seconds"}, []string{"job_type"}),
		OfferOutcomes:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "tomato_offer_outcomes_total"}, []string{"outcome"}),
		GPSIngestions:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "tomato_gps_ingestions_total"}, []string{"result"}),
		DBFailures:       prometheus.NewCounterVec(prometheus.CounterOpts{Name: "tomato_db_transaction_failures_total"}, []string{"operation"}),
		WorkerExecutions: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "tomato_worker_executions_total"}, []string{"job_type", "result"}),
		RedisFailures:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "tomato_redis_failures_total"}, []string{"operation"}),
		SSEConnections:   prometheus.NewGauge(prometheus.GaugeOpts{Name: "tomato_sse_connections"}),
	}
	r.MustRegister(i.HTTPRequests, i.HTTPLatency, i.QueueLag, i.OfferOutcomes, i.GPSIngestions, i.DBFailures, i.WorkerExecutions, i.RedisFailures, i.SSEConnections)
	return i
}
func (i *Instrumentation) ObserveHTTP(route, method, status string, d time.Duration) {
	i.HTTPRequests.WithLabelValues(route, method, status).Inc()
	i.HTTPLatency.WithLabelValues(route, method).Observe(d.Seconds())
}
func (i *Instrumentation) ObserveQueue(job string, d time.Duration) {
	i.QueueLag.WithLabelValues(job).Observe(d.Seconds())
}
