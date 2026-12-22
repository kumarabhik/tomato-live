package simulator_test

import (
	"testing"
	"time"

	"tomatolive/internal/simulator"
)

func TestMetricsPreserveWorkloadAccountingAndPhaseLatencies(t *testing.T) {
	m := simulator.NewMetrics(9)
	m.SetRequestedOrders(1)
	now := time.Now().UTC()
	m.RecordCreated("o", now)
	m.RecordPaid("o", now.Add(time.Second))
	m.RecordReady("o", now.Add(2*time.Second))
	m.RecordOffered("o", now.Add(3*time.Second))
	m.RecordOfferObserved("o", now.Add(3*time.Second))
	m.RecordAssigned("o", now.Add(4*time.Second))
	m.RecordPickedUp("o", now.Add(5*time.Second))
	m.RecordDelivered("o", now.Add(6*time.Second))
	m.FinishOrderArrival()
	m.Finish()
	s := string(must(m.JSON()))
	for _, want := range []string{"\"requested_orders\": 1", "\"paid_orders\": 1", "\"offered_orders\": 1", "\"picked_up_orders\": 1", "\"delivered_orders\": 1", "\"failed_operations\": 0", "ready_to_first_offer_latency_ms", "ready_to_first_assignment_latency_ms"} {
		if !contains(s, want) {
			t.Fatalf("metrics missing %q: %s", want, s)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
