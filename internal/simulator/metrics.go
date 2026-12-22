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
	mu                                                                                                                     sync.Mutex
	StartedAt, FinishedAt                                                                                                  time.Time
	Endpoints                                                                                                              map[string]*EndpointStats `json:"endpoints"`
	OrdersCreated, OrdersAccepted, ReadyOrders, OffersObserved, Assignments, ExpiredOffers, DeliveredOrders, WaitingOrders int64
	DispatchLatency, AssignmentWait, SSELatency                                                                            []time.Duration
	Seed                                                                                                                   int64  `json:"seed"`
	BackendVersion                                                                                                         string `json:"backend_version,omitempty"`
}

func NewMetrics(seed int64) *Metrics {
	return &Metrics{StartedAt: time.Now().UTC(), Endpoints: make(map[string]*EndpointStats), Seed: seed}
}
func (m *Metrics) Finish() { m.mu.Lock(); defer m.mu.Unlock(); m.FinishedAt = time.Now().UTC() }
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
	out := map[string]any{"started_at": m.StartedAt, "finished_at": m.FinishedAt, "seed": m.Seed, "orders_created": m.OrdersCreated, "orders_accepted": m.OrdersAccepted, "ready_orders": m.ReadyOrders, "offers_observed": m.OffersObserved, "assignments": m.Assignments, "expired_offers": m.ExpiredOffers, "delivered_orders": m.DeliveredOrders, "waiting_orders": m.WaitingOrders}
	if !m.FinishedAt.IsZero() {
		out["duration_seconds"] = m.FinishedAt.Sub(m.StartedAt).Seconds()
	}
	ep := map[string]any{}
	for k, s := range m.Endpoints {
		ep[k] = map[string]any{"requests": s.Requests, "successes": s.Successes, "failures": s.Failures, "statuses": s.Statuses, "latency_ms": map[string]float64{"p50": float64(percentile(s.Latencies, .50)) / float64(time.Millisecond), "p95": float64(percentile(s.Latencies, .95)) / float64(time.Millisecond), "p99": float64(percentile(s.Latencies, .99)) / float64(time.Millisecond)}}
	}
	out["endpoints"] = ep
	return out
}
func (m *Metrics) JSON() ([]byte, error) { return json.MarshalIndent(m.Snapshot(), "", "  ") }
