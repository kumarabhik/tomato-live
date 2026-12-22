package simulator

import (
	"encoding/json"
	"math"
	"sort"
	"sync"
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
	Seed                                                                                                                                                                                                   int64  `json:"seed"`
	BackendVersion                                                                                                                                                                                         string `json:"backend_version,omitempty"`
}

type orderMetrics struct {
	created, paid, ready, offered, assigned, pickedUp, delivered, cancelled time.Time
}

func NewMetrics(seed int64) *Metrics {
	return &Metrics{StartedAt: time.Now().UTC(), Endpoints: make(map[string]*EndpointStats), orderState: make(map[string]*orderMetrics), Seed: seed}
}
func (m *Metrics) Finish() { m.mu.Lock(); defer m.mu.Unlock(); m.FinishedAt = time.Now().UTC() }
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
	waiting := int64(0)
	for _, s := range m.orderState {
		if !s.cancelled.IsZero() || !s.delivered.IsZero() || !s.assigned.IsZero() {
			continue
		}
		if !s.ready.IsZero() {
			waiting++
		}
	}
	m.WaitingOrders = waiting
	out := map[string]any{"started_at": m.StartedAt, "finished_at": m.FinishedAt, "seed": m.Seed, "requested_orders": m.RequestedOrders, "orders_created": m.OrdersCreated, "paid_orders": m.PaidOrders, "orders_accepted": m.OrdersAccepted, "ready_orders": m.ReadyOrders, "offered_orders": m.OfferedOrders, "offers_observed": m.OffersObserved, "assignments": m.Assignments, "picked_up_orders": m.PickedUpOrders, "expired_offers": m.ExpiredOffers, "delivered_orders": m.DeliveredOrders, "cancelled_orders": m.CancelledOrders, "waiting_orders": m.WaitingOrders, "failed_operations": m.FailedOperations}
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
	return out
}
func percentileMap(values []time.Duration) map[string]float64 {
	return map[string]float64{"p50": float64(percentile(values, .50)) / float64(time.Millisecond), "p95": float64(percentile(values, .95)) / float64(time.Millisecond), "p99": float64(percentile(values, .99)) / float64(time.Millisecond)}
}
func (m *Metrics) JSON() ([]byte, error) { return json.MarshalIndent(m.Snapshot(), "", "  ") }
