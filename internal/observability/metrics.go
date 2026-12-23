// Package observability holds the process metrics (Prometheus client_golang)
// and optional tracing (OpenTelemetry) for every runtime role (P3-07).
//
// It is a cross-cutting leaf package: it imports no application, domain,
// infrastructure or transport package, so any layer may record into it.
// Labels are restricted to small, fixed vocabularies (route templates,
// methods, status codes, job types, outcome names); order, customer and rider
// IDs are never labels. The registry is private (not the global default) and
// is exposed only on the internal METRICS_ADDR listener, never on the public
// API port.
//
// Metric names and label sets follow Codex's spikes/observability readiness
// module (tomato_http_requests_total, tomato_http_request_duration_seconds,
// tomato_offer_outcomes_total, tomato_gps_ingestions_total,
// tomato_db_transaction_failures_total, tomato_worker_executions_total,
// tomato_redis_failures_total, tomato_sse_connections), extended for P3-07.
package observability

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const ns = "tomato"

// Latency buckets (seconds): request-scale and dispatch-scale.
var (
	reqBuckets      = []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}
	dispatchBuckets = []float64{.05, .1, .25, .5, 1, 2, 5, 10, 20, 30, 60, 120, 300}
)

// Registry is the process registry served on the metrics listener.
var Registry = prometheus.NewRegistry()

var (
	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "http_requests_total",
		Help: "HTTP requests by route template, method and status code."}, []string{"route", "method", "status"})
	httpLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: ns, Name: "http_request_duration_seconds",
		Help: "HTTP request latency by route template (SSE streams excluded).", Buckets: reqBuckets}, []string{"route", "method"})
	httpInflight = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "http_inflight_requests",
		Help: "HTTP requests currently being served (SSE streams included)."})

	dispatchAttempts = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "dispatch_attempts_total",
		Help: "DISPATCH_ORDER job runs by outcome."}, []string{"outcome"})
	readyToOffer = prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: ns, Name: "dispatch_ready_to_offer_seconds",
		Help: "Time from READY to the first reserved offer of each generation.", Buckets: dispatchBuckets})
	readyToAssignment = prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: ns, Name: "dispatch_ready_to_assignment_seconds",
		Help: "Time from READY to a newly confirmed assignment.", Buckets: dispatchBuckets})
	offerOutcomes = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "offer_outcomes_total",
		Help: "Rider offer responses by outcome (accepted, replayed, declined, or the error code)."}, []string{"outcome"})

	jobs = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "worker_executions_total",
		Help: "Durable job executions by type and result (done, deferred, retry, dead, settle_failed)."}, []string{"job_type", "result"})
	jobLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: ns, Name: "worker_job_duration_seconds",
		Help: "Durable job handler duration by type.", Buckets: reqBuckets}, []string{"job_type"})
	jobQueueLag = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: ns, Name: "dispatch_queue_lag_seconds",
		Help: "Delay between a job becoming due and a worker starting it.", Buckets: reqBuckets}, []string{"job_type"})

	dbErrors = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "db_transaction_failures_total",
		Help: "PostgreSQL statement errors by class (deadlock, serialization, lock_not_available, unique_violation, ...)."}, []string{"class"})

	redisOps = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "redis_commands_total",
		Help: "Redis commands by command name and result (ok, nil, error)."}, []string{"command", "result"})
	redisFailures = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "redis_failures_total",
		Help: "Redis command failures by command name."}, []string{"operation"})
	redisLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: ns, Name: "redis_command_duration_seconds",
		Help: "Redis command latency.", Buckets: reqBuckets}, []string{"command"})

	gpsIngestions = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "gps_ingestions_total",
		Help: "Rider location pings by result (good, poor, or the rejection code)."}, []string{"result"})
	riderPresence = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "presence_sweep_removed_total",
		Help: "Riders removed by the presence sweeper (geo_removed: heartbeat >= 60s; presence_expired)."}, []string{"kind"})

	sseConnections = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "sse_connections",
		Help: "Open tracking streams."})
	sseEvents = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "sse_events_total",
		Help: "Tracking stream events sent by type."}, []string{"type"})
	sseLag = prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: ns, Name: "sse_event_lag_seconds",
		Help: "Delay from an order status change (DB time) to its live SSE frame.", Buckets: reqBuckets})
	sseRejected = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "sse_rejected_total",
		Help: "Tracking streams refused by reason."}, []string{"reason"})

	etaComputations = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "eta_computations_total",
		Help: "ETA computations by method and rider location state."}, []string{"method", "location"})
	etaProvider = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "eta_provider_requests_total",
		Help: "Routing provider requests by provider and result (ok, cache_hit, error, timeout)."}, []string{"provider", "result"})
	snapshotLatency = prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: ns, Name: "tracking_snapshot_duration_seconds",
		Help: "Time to build one authorized tracking snapshot (order, plan, presence, ETA).", Buckets: reqBuckets})

	supportAnswers = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "support_answers_total",
		Help: "Support answers by mode (provider, deterministic_fallback, deterministic) and intent."}, []string{"mode", "intent"})
	supportFallbacks = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "support_fallbacks_total",
		Help: "Support provider fallbacks by reason."}, []string{"reason"})
	supportTools = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "support_tool_calls_total",
		Help: "Support tool executions by tool, caller and outcome."}, []string{"tool", "caller", "outcome"})
	supportLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: ns, Name: "support_answer_duration_seconds",
		Help: "Support answer latency by mode.", Buckets: reqBuckets}, []string{"mode"})

	payments = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "payment_webhooks_total",
		Help: "Payment webhook results by outcome or rejection code."}, []string{"outcome"})

	delayOrders = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "orders_delay",
		Help: "Active orders by primary delay reason and assessment at the last aggregation."}, []string{"reason", "assessment"})
	delayAggregatedAt = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "orders_delay_aggregated_timestamp_seconds",
		Help: "Unix time of the last successful delay aggregation."})
)

func init() {
	Registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		httpRequests, httpLatency, httpInflight, dispatchAttempts, readyToOffer, readyToAssignment, offerOutcomes,
		jobs, jobLatency, jobQueueLag, dbErrors, redisOps, redisFailures, redisLatency, gpsIngestions, riderPresence,
		sseConnections, sseEvents, sseLag, sseRejected, etaComputations, etaProvider, snapshotLatency,
		supportAnswers, supportFallbacks, supportTools, supportLatency, payments, delayOrders, delayAggregatedAt)
}

// Handler serves the registry in the Prometheus exposition format.
func Handler() http.Handler {
	return promhttp.HandlerFor(Registry, promhttp.HandlerOpts{Registry: Registry})
}

// HTTP records one finished request. stream=true skips the latency histogram
// (an SSE stream's duration is its lifetime, not a latency).
func HTTP(route, method string, status int, d time.Duration, stream bool) {
	if route == "" {
		route = "unmatched"
	}
	method = boundedMethod(method)
	httpRequests.WithLabelValues(route, method, strconv.Itoa(status)).Inc()
	if !stream {
		httpLatency.WithLabelValues(route, method).Observe(d.Seconds())
	}
}

// HTTPInflight adjusts the in-flight request gauge.
func HTTPInflight(delta float64) { httpInflight.Add(delta) }

// DispatchAttempt counts one DISPATCH_ORDER run: reserved, obsolete,
// not_dispatchable, no_candidate, error.
func DispatchAttempt(outcome string) { dispatchAttempts.WithLabelValues(outcome).Inc() }

// ReadyToOffer observes READY -> reserved offer.
func ReadyToOffer(d time.Duration) { observePositive(readyToOffer, d) }

// ReadyToAssignment observes READY -> newly confirmed assignment.
func ReadyToAssignment(d time.Duration) { observePositive(readyToAssignment, d) }

// OfferOutcome counts one rider response to an offer.
func OfferOutcome(outcome string) { offerOutcomes.WithLabelValues(outcome).Inc() }

// Job records one durable job execution.
func Job(jobType, result string, d, lag time.Duration) {
	jobs.WithLabelValues(jobType, result).Inc()
	jobLatency.WithLabelValues(jobType).Observe(d.Seconds())
	if lag >= 0 {
		jobQueueLag.WithLabelValues(jobType).Observe(lag.Seconds())
	}
}

// DBError counts one PostgreSQL error by class.
func DBError(class string) { dbErrors.WithLabelValues(class).Inc() }

// Redis records one Redis command.
func Redis(command, result string, d time.Duration) {
	redisOps.WithLabelValues(command, result).Inc()
	redisLatency.WithLabelValues(command).Observe(d.Seconds())
	if result == "error" {
		redisFailures.WithLabelValues(command).Inc()
	}
}

// GPSIngestion counts one location ping result.
func GPSIngestion(result string) { gpsIngestions.WithLabelValues(result).Inc() }

// PresenceSwept counts riders removed by one presence sweep.
func PresenceSwept(geoRemoved, expired int) {
	riderPresence.WithLabelValues("geo_removed").Add(float64(geoRemoved))
	riderPresence.WithLabelValues("presence_expired").Add(float64(expired))
}

// SSEConnection adjusts the open-stream gauge.
func SSEConnection(delta float64) { sseConnections.Add(delta) }

// SSEEvent counts one sent tracking event.
func SSEEvent(typ string) { sseEvents.WithLabelValues(typ).Inc() }

// SSELag observes a status change's delivery delay.
func SSELag(d time.Duration) { observePositive(sseLag, d) }

// SSERejected counts one refused stream.
func SSERejected(reason string) { sseRejected.WithLabelValues(reason).Inc() }

// ETA counts one ETA computation.
func ETA(method, location string) { etaComputations.WithLabelValues(method, location).Inc() }

// ETAProvider counts one routing-provider request.
func ETAProvider(provider, result string) { etaProvider.WithLabelValues(provider, result).Inc() }

// Snapshot observes one tracking snapshot build.
func Snapshot(d time.Duration) { snapshotLatency.Observe(d.Seconds()) }

// SupportAnswer records one support answer.
func SupportAnswer(mode, intent string, d time.Duration, fallbackReason string) {
	supportAnswers.WithLabelValues(mode, intent).Inc()
	supportLatency.WithLabelValues(mode).Observe(d.Seconds())
	if fallbackReason != "" {
		supportFallbacks.WithLabelValues(fallbackReason).Inc()
	}
}

// SupportTool counts one support tool execution.
func SupportTool(tool, caller, outcome string) {
	supportTools.WithLabelValues(tool, caller, outcome).Inc()
}

// PaymentWebhook counts one webhook result.
func PaymentWebhook(outcome string) { payments.WithLabelValues(outcome).Inc() }

// DelayCount is one (reason, assessment) bucket of the delay aggregation.
type DelayCount struct {
	Reason, Assessment string
	Orders             int
}

// SetDelayAggregation replaces the delay gauges with a fresh aggregation.
func SetDelayAggregation(counts []DelayCount, at time.Time) {
	delayOrders.Reset()
	for _, c := range counts {
		delayOrders.WithLabelValues(c.Reason, c.Assessment).Set(float64(c.Orders))
	}
	delayAggregatedAt.Set(float64(at.Unix()))
}

func observePositive(h prometheus.Observer, d time.Duration) {
	if d < 0 {
		d = 0
	}
	h.Observe(d.Seconds())
}

// boundedMethod keeps the method label to a fixed set: a client-chosen
// method must never create new series.
func boundedMethod(m string) string {
	switch m {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		return m
	}
	return "OTHER"
}
