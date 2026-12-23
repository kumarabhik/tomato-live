package simulator_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"tomatolive/internal/simulator"
)

// fakeBackend is a minimal in-memory stand-in for the public API, used only to
// test the simulator's own workload logic (not the backend).
type fakeBackend struct {
	mu       sync.Mutex
	orders   []string
	accepted map[string]time.Time // offer -> accept time
	declined map[string]int
	accepts  map[string]int
	status   map[string][]string // order -> statuses
}

func newFake() *fakeBackend {
	return &fakeBackend{accepted: map[string]time.Time{}, declined: map[string]int{}, accepts: map[string]int{}, status: map[string][]string{}}
}

func (f *fakeBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	w.Header().Set("Content-Type", "application/json")
	switch {
	case p == "/api/eval/actors":
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"riders":[{"id":"rider-1","token":"t","capacity":2}],"restaurants":[{"id":"rest-1","token":"t"}],"customers":[{"id":"cust-1","token":"t"}]}`))
	case p == "/api/orders":
		id := fmt.Sprintf("order-%d", len(f.orders)+1)
		f.orders = append(f.orders, id)
		w.WriteHeader(201)
		_, _ = fmt.Fprintf(w, `{"id":%q,"status":"PLACED","total":499.00}`, id)
	case p == "/api/payments/webhook":
		_, _ = w.Write([]byte(`{}`))
	case strings.HasSuffix(p, "/status"):
		var b struct{ Status string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		id := strings.Split(p, "/")[3]
		f.status[id] = append(f.status[id], b.Status)
		_, _ = w.Write([]byte(`{}`))
	case strings.HasSuffix(p, "/offers") && r.Method == http.MethodGet:
		var list []map[string]string
		for _, o := range f.orders {
			off := "offer-" + o
			if _, ok := f.accepted[off]; ok || f.declined[off] > 0 || len(f.status[o]) < 2 {
				continue // not READY yet, or already decided
			}
			list = append(list, map[string]string{"offer_id": off, "order_id": o})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"offers": list})
	case strings.HasSuffix(p, "/accept"):
		off := strings.Split(p, "/")[5]
		f.accepts[off]++
		if _, ok := f.accepted[off]; !ok {
			f.accepted[off] = time.Now()
		}
		_, _ = w.Write([]byte(`{}`))
	case strings.HasSuffix(p, "/decline"):
		off := strings.Split(p, "/")[5]
		f.declined[off]++
		_, _ = w.Write([]byte(`{"state":"DECLINED"}`))
	case strings.HasSuffix(p, "/location"):
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(404)
	}
}

func fastConfig(url string) simulator.Config {
	c := simulator.DefaultConfig()
	c.BaseURL, c.Riders, c.Restaurants, c.Customers, c.Orders, c.Capacity = url, 1, 1, 1, 2, 2
	c.Duration, c.LocationInterval, c.DeliveryDuration = 200*time.Millisecond, time.Second, 3*time.Second
	c.AcceptRate, c.DeclineRate, c.TimeoutRate, c.OfflineRate = 1, 0, 0, 0
	c.DrainTimeout = 15 * time.Second
	return c
}

func run(t *testing.T, c simulator.Config) *simulator.Metrics {
	t.Helper()
	m := simulator.NewMetrics(c.Seed)
	cl := simulator.NewClient(c.BaseURL, 5*time.Second, m)
	if err := simulator.NewRunner(c, cl, m).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	return m
}

// A capacity-2 rider keeps polling while delivering, decides each offer
// once, and the drain ends when every order is delivered.
func TestRiderAcceptsSecondOrderWhileDeliveringAndDecidesOnce(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f)
	defer srv.Close()
	start := time.Now()
	m := run(t, fastConfig(srv.URL))
	elapsed := time.Since(start)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.accepted) != 2 {
		t.Fatalf("accepted %v", f.accepted)
	}
	for off, n := range f.accepts {
		if n != 1 {
			t.Fatalf("offer %s accepted %d times", off, n)
		}
	}
	a, b := f.accepted["offer-order-1"], f.accepted["offer-order-2"]
	gap := b.Sub(a)
	if gap < 0 {
		gap = -gap
	}
	if gap >= 3*time.Second {
		t.Fatalf("second order accepted %v after the first: polling blocked during delivery", gap)
	}
	for _, o := range f.orders {
		if got := strings.Join(f.status[o], ","); got != "ACCEPTED,READY,PICKED_UP,DELIVERED" {
			t.Fatalf("order %s statuses %s", o, got)
		}
	}
	s := string(must(m.JSON()))
	for _, want := range []string{`"delivered_orders": 2`, `"assigned_not_delivered_orders": 0`, `"failed_operations": 0`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s in %s", want, s)
		}
	}
	if elapsed > 12*time.Second {
		t.Fatalf("drain did not end after delivery: %v", elapsed)
	}
}

func TestDeclineRateCallsDeclineEndpointOncePerOffer(t *testing.T) {
	f := newFake()
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := fastConfig(srv.URL)
	c.AcceptRate, c.DeclineRate, c.DrainTimeout = 0, 1, 3*time.Second
	m := run(t, c)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.accepted) != 0 || len(f.declined) != 2 {
		t.Fatalf("accepted %v declined %v", f.accepted, f.declined)
	}
	for off, n := range f.declined {
		if n != 1 {
			t.Fatalf("offer %s declined %d times", off, n)
		}
	}
	if s := string(must(m.JSON())); !strings.Contains(s, `"offers_declined_by_simulator": 2`) {
		t.Fatal(s)
	}
}

func TestFailureReasonsAndEndpointTemplates(t *testing.T) {
	if got := simulator.EndpointTemplate("/api/riders/0b5f2b9e-1c1a-4c43-9a51-0d2c0a1f3e77/offers/9d1f2b9e-1c1a-4c43-9a51-0d2c0a1f3e77/accept"); got != "/api/riders/{id}/offers/{id}/accept" {
		t.Fatal(got)
	}
	cases := []struct {
		err    error
		status int
		want   string
	}{
		{context.Canceled, 0, "client_canceled"},
		{context.DeadlineExceeded, 0, "client_timeout"},
		{errors.New("dial tcp: connect: connection refused"), 0, "connection_refused"},
		{errors.New("x"), 409, "http_409"},
		{errors.New("read: connection reset by peer"), 0, "connection_reset"},
		{errors.New("Only one usage of each socket address"), 0, "client_port_exhaustion"},
		{errors.New("something unexpected"), 0, "transport_other"},
	}
	for _, c := range cases {
		if got := simulator.FailureReason(c.err, c.status); got != c.want {
			t.Fatalf("%v/%d: got %s want %s", c.err, c.status, got, c.want)
		}
	}
	m := simulator.NewMetrics(1)
	m.RecordFailure("GET /x", "client_timeout", errors.New("timeout"))
	if s := string(must(m.JSON())); !strings.Contains(s, `"failed_operations": 1`) || !strings.Contains(s, `"client_timeout"`) {
		t.Fatal(s)
	}
}

// Requests the harness cancels after MarkShutdown are reported separately and
// are not failed operations; a cancellation before shutdown, and any other
// failure reason after it, still are.
func TestShutdownCancellationsAreReportedSeparately(t *testing.T) {
	m := simulator.NewMetrics(1)
	m.RecordFailure("GET /api/riders/{id}/offers", "client_canceled", context.Canceled)
	m.MarkShutdown()
	m.RecordFailure("GET /api/riders/{id}/offers", "client_canceled", context.Canceled)
	m.RecordFailure("POST /api/riders/{id}/offers/{id}/accept", "client_canceled", context.Canceled)
	m.RecordFailure("POST /api/orders", "client_timeout", context.DeadlineExceeded)
	s := string(must(m.JSON()))
	for _, want := range []string{`"failed_operations": 2`, `"total": 2`, `"POST /api/riders/{id}/offers/{id}/accept": 1`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s in %s", want, s)
		}
	}
}

// The HTTP client records each failure under its classified reason and the
// endpoint template (not a collapsed "failed" bucket): an HTTP error status
// and a client-side timeout land in different, named reasons.
func TestClientRecordsClassifiedFailureReasons(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/orders" {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"CONFLICT","message":"x"}}`))
			return
		}
		select { // offers: hang past the client timeout
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()
	m := simulator.NewMetrics(1)
	c := simulator.NewClient(srv.URL, 200*time.Millisecond, m)
	if _, err := c.CreateOrder(context.Background(), "tok", "idem-1", "r1", 10, 1, 1); err == nil {
		t.Fatal("409 must be an error")
	}
	rider := simulator.Actor{ID: "0b5f2b9e-1c1a-4c43-9a51-0d2c0a1f3e77", Token: "tok"}
	if _, err := c.Offers(context.Background(), rider); err == nil {
		t.Fatal("timeout must be an error")
	}
	var snap struct {
		Failed    int64 `json:"failed_operations"`
		Breakdown map[string]struct {
			Total      int64            `json:"total"`
			ByEndpoint map[string]int64 `json:"by_endpoint"`
		} `json:"failure_breakdown"`
	}
	if err := json.Unmarshal(must(m.JSON()), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Failed != 2 || len(snap.Breakdown) != 2 {
		t.Fatalf("want 2 failures under 2 reasons, got %+v", snap)
	}
	if snap.Breakdown["http_409"].ByEndpoint["POST /api/orders"] != 1 {
		t.Fatalf("409 not recorded as http_409 on POST /api/orders: %+v", snap.Breakdown)
	}
	if snap.Breakdown["client_timeout"].ByEndpoint["GET /api/riders/{id}/offers"] != 1 {
		t.Fatalf("timeout not recorded as client_timeout on the offers template: %+v", snap.Breakdown)
	}
}
