package simulator

import (
	"encoding/json"
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type EndpointStats struct {
	Requests, Successes, Failures int64
	Statuses                      map[int]int64
	Latencies                     []time.Duration
}
type Metrics struct {
	mu                                                                                                                                                                                                     sync.Mutex
	StartedAt, FinishedAt                                                                                                                                                                                  time.Time
	Endpoints                                                                                                                                                                                              map[string]*EndpointStats `json:"endpoints"`
	RequestedOrders, OrdersCreated, PaidOrders, OrdersAccepted, ReadyOrders, OfferedOrders, OffersObserved, Assignments, PickedUpOrders, DeliveredOrders, CancelledOrders, WaitingOrders, FailedOperations int64
	ExpiredOffers                                                                                                                                                                                          int64
	DispatchLatency, AssignmentWait, SSELatency                                                                                                                                                            []time.Duration
	OrderArrivalStarted, OrderArrivalFinished, AllEligibleDeliveredAt                                                                                                                                      time.Time
	ReadyToOffer, ReadyToAssignment                                                                                                                                                                        []time.Duration
	orderState                                                                                                                                                                                             map[string]*orderMetrics
	failures                                                                                                                                                                                               map[string]map[string]int64
	failureSamples                                                                                                                                                                                         map[string]string
	config                                                                                                                                                                                                 any
	inflight                                                                                                                                                                                               atomic.Int64
	shuttingDown                                                                                                                                                                                           bool
	canceledAtShutdown                                                                                                                                                                                     map[string]int64
	inflightAtShutdown                                                                                                                                                                                     int64
	declinedOffers, ignoredOffers, acceptConflicts                                                                                                                                                         int64
	Seed                                                                                                                                                                                                   int64  `json:"seed"`
	BackendVersion                                                                                                                                                                                         string `json:"backend_version,omitempty"`
}

type orderMetrics struct {
	created, paid, ready, offered, assigned, pickedUp, delivered, cancelled time.Time
}

func NewMetrics(seed int64) *Metrics {
	return &Metrics{StartedAt: time.Now().UTC(), Endpoints: make(map[string]*EndpointStats), orderState: make(map[string]*orderMetrics), Seed: seed,
		failures: map[string]map[string]int64{}, failureSamples: map[string]string{}}
}
func (m *Metrics) Finish() { m.mu.Lock(); defer m.mu.Unlock(); m.FinishedAt = time.Now().UTC() }

// MarkShutdown records how many requests were still in flight when the run
// cancels its workers. Requests the harness itself cancels after this point
// are reported separately as requests_canceled_at_shutdown (by endpoint), not
// as failed operations: they are not a backend failure, but an accept or
// status update among them is ambiguous and is therefore listed.
func (m *Metrics) MarkShutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shuttingDown {
		return
	}
	m.shuttingDown = true
	m.inflightAtShutdown = m.inflight.Load()
}

// RecordOfferDecision counts simulated rider decisions on distinct offers.
func (m *Metrics) RecordOfferDecision(kind string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch kind {
	case "declined":
		m.declinedOffers++
	case "ignored":
		m.ignoredOffers++
	case "accept_conflict":
		m.acceptConflicts++
	}
}
func (m *Metrics) SetRequestedOrders(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.RequestedOrders = int64(n)
	m.OrderArrivalStarted = time.Now().UTC()
}
func (m *Metrics) FinishOrderArrival() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.OrderArrivalFinished = time.Now().UTC()
}
func (m *Metrics) RecordOperationFailure() { m.mu.Lock(); defer m.mu.Unlock(); m.FailedOperations++ }

// RecordFailure counts one failed operation with its endpoint and reason.
// The first error text per reason is kept as a sample (no tokens: request
// headers are never part of Go's error strings).
func (m *Metrics) RecordFailure(endpoint, reason string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shuttingDown && reason == "client_canceled" {
		if m.canceledAtShutdown == nil {
			m.canceledAtShutdown = map[string]int64{}
		}
		m.canceledAtShutdown[endpoint]++
		return
	}
	m.FailedOperations++
	if m.failures[reason] == nil {
		m.failures[reason] = map[string]int64{}
	}
	m.failures[reason][endpoint]++
	if _, ok := m.failureSamples[reason]; !ok && err != nil {
		msg := uuidSegment.ReplaceAllString(err.Error(), "{id}")
		if len(msg) > 300 {
			msg = msg[:300]
		}
		m.failureSamples[reason] = msg
	}
}

// SetConfig records the run configuration (no secrets) for reproducibility.
func (m *Metrics) SetConfig(c any) { m.mu.Lock(); defer m.mu.Unlock(); m.config = c }
func (m *Metrics) state(id string) *orderMetrics {
	s := m.orderState[id]
	if s == nil {
		s = &orderMetrics{}
		m.orderState[id] = s
	}
	return s
}
func (m *Metrics) RecordCreated(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(id)
	s.created = at
	m.OrdersCreated++
}
func (m *Metrics) RecordPaid(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state(id).paid = at
	m.PaidOrders++
}
func (m *Metrics) RecordAccepted(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state(id)
	m.OrdersAccepted++
}
func (m *Metrics) RecordReady(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state(id).ready = at
	m.ReadyOrders++
}
func (m *Metrics) RecordOffered(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(id)
	if s.offered.IsZero() {
		s.offered = at
		m.OfferedOrders++
		if !s.ready.IsZero() {
			m.ReadyToOffer = append(m.ReadyToOffer, at.Sub(s.ready))
		}
	}
}
func (m *Metrics) RecordAssigned(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(id)
	if s.assigned.IsZero() {
		s.assigned = at
		m.Assignments++
		if !s.ready.IsZero() {
			m.ReadyToAssignment = append(m.ReadyToAssignment, at.Sub(s.ready))
		}
	}
}
func (m *Metrics) RecordPickedUp(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(id)
	if s.pickedUp.IsZero() {
		s.pickedUp = at
		m.PickedUpOrders++
	}
}
func (m *Metrics) RecordDelivered(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(id)
	if s.delivered.IsZero() {
		s.delivered = at
		m.DeliveredOrders++
		if m.AllEligibleDeliveredAt.IsZero() && m.OrdersCreated > 0 && m.DeliveredOrders+m.CancelledOrders >= m.OrdersCreated {
			m.AllEligibleDeliveredAt = at
		}
	}
}
func (m *Metrics) RecordCancelled(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state(id)
	if s.cancelled.IsZero() {
		s.cancelled = at
		m.CancelledOrders++
	}
}
func (m *Metrics) RecordOfferObserved(id string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.OffersObserved++
	m.state(id)
}
func (m *Metrics) Record(endpoint string, status int, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.Endpoints[endpoint]
	if s == nil {
		s = &EndpointStats{Statuses: map[int]int64{}}
		m.Endpoints[endpoint] = s
	}
	s.Requests++
	s.Statuses[status]++
	s.Latencies = append(s.Latencies, d)
	if status >= 200 && status < 300 {
		s.Successes++
	} else {
		s.Failures++
	}
}
func percentile(values []time.Duration, p float64) time.Duration {
	if len(values) == 0 {
		return 0
	}
	v := append([]time.Duration(nil), values...)
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	i := int(math.Ceil(float64(len(v))*p)) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(v) {
		i = len(v) - 1
	}
	return v[i]
}
func (m *Metrics) Snapshot() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	waiting, inProgress := int64(0), int64(0)
	for _, s := range m.orderState {
		if !s.assigned.IsZero() && s.delivered.IsZero() && s.cancelled.IsZero() {
			inProgress++
		}
		if !s.cancelled.IsZero() || !s.delivered.IsZero() || !s.assigned.IsZero() {
			continue
		}
		if !s.ready.IsZero() {
			waiting++
		}
	}
	m.WaitingOrders = waiting
	out := map[string]any{"started_at": m.StartedAt, "finished_at": m.FinishedAt, "seed": m.Seed, "requested_orders": m.RequestedOrders, "orders_created": m.OrdersCreated, "paid_orders": m.PaidOrders, "orders_accepted": m.OrdersAccepted, "ready_orders": m.ReadyOrders, "offered_orders": m.OfferedOrders, "offers_observed": m.OffersObserved, "assignments": m.Assignments, "picked_up_orders": m.PickedUpOrders, "expired_offers": m.ExpiredOffers, "delivered_orders": m.DeliveredOrders, "cancelled_orders": m.CancelledOrders, "waiting_orders": m.WaitingOrders, "failed_operations": m.FailedOperations,
		"assigned_not_delivered_orders": inProgress, "offers_declined_by_simulator": m.declinedOffers, "offers_ignored_by_simulator": m.ignoredOffers,
		"accept_conflicts": m.acceptConflicts, "requests_inflight_at_shutdown": m.inflightAtShutdown,
		"requests_canceled_at_shutdown": canceledAtShutdown(m.canceledAtShutdown)}
	if !m.FinishedAt.IsZero() {
		out["duration_seconds"] = m.FinishedAt.Sub(m.StartedAt).Seconds()
	}
	if !m.OrderArrivalStarted.IsZero() {
		out["order_arrival_window_seconds"] = m.OrderArrivalFinished.Sub(m.OrderArrivalStarted).Seconds()
	}
	if !m.AllEligibleDeliveredAt.IsZero() {
		out["all_eligible_delivered_at"] = m.AllEligibleDeliveredAt
		out["time_until_all_eligible_delivered_seconds"] = m.AllEligibleDeliveredAt.Sub(m.StartedAt).Seconds()
	}
	out["ready_to_first_offer_latency_ms"] = percentileMap(m.ReadyToOffer)
	out["ready_to_first_assignment_latency_ms"] = percentileMap(m.ReadyToAssignment)
	ep := map[string]any{}
	for k, s := range m.Endpoints {
		ep[k] = map[string]any{"requests": s.Requests, "successes": s.Successes, "failures": s.Failures, "statuses": s.Statuses, "latency_ms": map[string]float64{"p50": float64(percentile(s.Latencies, .50)) / float64(time.Millisecond), "p95": float64(percentile(s.Latencies, .95)) / float64(time.Millisecond), "p99": float64(percentile(s.Latencies, .99)) / float64(time.Millisecond)}}
	}
	out["endpoints"] = ep
	fb := map[string]any{}
	for reason, byEndpoint := range m.failures {
		total := int64(0)
		for _, n := range byEndpoint {
			total += n
		}
		fb[reason] = map[string]any{"total": total, "by_endpoint": byEndpoint, "sample": m.failureSamples[reason]}
	}
	out["failure_breakdown"] = fb
	if m.config != nil {
		out["config"] = m.config
	}
	return out
}
func percentileMap(values []time.Duration) map[string]float64 {
	return map[string]float64{"p50": float64(percentile(values, .50)) / float64(time.Millisecond), "p95": float64(percentile(values, .95)) / float64(time.Millisecond), "p99": float64(percentile(values, .99)) / float64(time.Millisecond)}
}
func (m *Metrics) JSON() ([]byte, error) { return json.MarshalIndent(m.Snapshot(), "", "  ") }

func canceledAtShutdown(by map[string]int64) map[string]any {
	total := int64(0)
	cp := map[string]int64{}
	for k, v := range by {
		cp[k] = v
		total += v
	}
	return map[string]any{"total": total, "by_endpoint": cp}
}
