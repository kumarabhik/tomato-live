//go:build integration

package integration

// COPILOT-04/05: the operations copilot over the real read model (real
// PostgreSQL and Redis) with the real Groq adapter talking to a local fake
// GroqCloud endpoint. No call leaves the host.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/opscopilot"
	groqx "tomatolive/internal/infrastructure/groq"
)

type copilotAnswer struct {
	Intent         string  `json:"intent"`
	Mode           string  `json:"mode"`
	Provider       *string `json:"provider"`
	FallbackReason *string `json:"fallback_reason"`
	Answer         string  `json:"answer"`
	Facts          []struct {
		Fact   string `json:"fact"`
		Value  any    `json:"value"`
		Source string `json:"source"`
	} `json:"facts"`
	Unknowns        []string `json:"unknowns"`
	Recommendations []string `json:"recommendations"`
	ToolCalls       []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
	} `json:"tool_calls"`
}

// opsFake scripts an operator-question model: round 1 asks for queue
// health, round 2 responds with QUEUE_HEALTH and no claims.
func opsFake() *groqFake {
	return &groqFake{behave: func(n int, req map[string]any, w http.ResponseWriter, r *http.Request) bool {
		msgs, _ := req["messages"].([]any)
		if len(msgs) <= 2 {
			writeCompletion(w, `[`+toolCall("c1", "get_queue_health", "{}")+`]`)
		} else {
			writeCompletion(w, `[`+toolCall("c2", "respond", `{"intent":"QUEUE_HEALTH","claims":[]}`)+`]`)
		}
		return true
	}}
}

func TestOpsCopilotOnRealStack(t *testing.T) {
	f := opsFake()
	srv := newLoopbackGroq(t, f)
	s := newStack(t, stackOpts{copilot: true, supportProvider: srv, supportTimeout: 8 * time.Second})
	w := newWorld(t, s)
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(150))
	ready := s.readyOrder(t, w) // READY; no dispatch has run in this test

	// Customer, rider and restaurant are refused before any read or call.
	for _, tok := range []string{w.Customer.Token, w.Rider.Token, w.Restaurant.Token} {
		expect(t, s.call(t, "POST", "/api/admin/copilot/ask", tok, map[string]any{"question": "Are workers experiencing failures?"}), 403, "FORBIDDEN")
	}
	expect(t, s.call(t, "POST", "/api/admin/copilot/ask", "", map[string]any{"question": "x"}), 401, "")
	if f.count() != 0 {
		t.Fatalf("non-admin reached the provider: %d", f.count())
	}
	// Arbitrary query fields are rejected, not forwarded.
	expect(t, s.call(t, "POST", "/api/admin/copilot/ask", w.Admin.Token, map[string]any{"question": "x", "sql": "select 1"}), 400, "")

	res := s.call(t, "POST", "/api/admin/copilot/ask", w.Admin.Token, map[string]any{"question": "Are workers experiencing failures?", "window": "15m"})
	if res.status != 200 {
		t.Fatalf("%d %s", res.status, res.body)
	}
	var a copilotAnswer
	_ = json.Unmarshal(res.body, &a)
	if a.Mode != "provider" || a.Intent != "QUEUE_HEALTH" || a.Provider == nil || *a.Provider != "groq" {
		t.Fatalf("provider mode: %s", res.body)
	}
	ran := map[string]bool{}
	for _, c := range a.ToolCalls {
		if c.OK {
			ran[c.Name] = true
		}
	}
	for _, x := range a.Facts {
		if !ran[x.Source] {
			t.Fatalf("fact %s cites unexecuted tool %s", x.Fact, x.Source)
		}
	}
	for _, rec := range a.Recommendations {
		if !strings.HasPrefix(rec, "Advisory: ") {
			t.Fatalf("recommendation not advisory: %q", rec)
		}
	}
	if strings.Contains(string(res.body), "SECRET-REASONING") {
		t.Fatal("model reasoning leaked")
	}

	// Dispatch question, deterministic fallback when the model misbehaves:
	// the READY order is counted from PostgreSQL.
	f.mu.Lock()
	f.behave = func(_ int, _ map[string]any, rw http.ResponseWriter, _ *http.Request) bool {
		rw.WriteHeader(500)
		return true
	}
	f.mu.Unlock()
	res = s.call(t, "POST", "/api/admin/copilot/ask", w.Admin.Token, map[string]any{"question": "Why are orders waiting?"})
	_ = json.Unmarshal(res.body, &a)
	if res.status != 200 || a.Mode != "deterministic_fallback" || a.FallbackReason == nil || a.Intent != "ORDERS_WAITING" {
		t.Fatalf("fallback: %d %s", res.status, res.body)
	}
	if v, ok := factValue(a, "ready_unassigned"); !ok || v != float64(1) {
		t.Fatalf("ready_unassigned from PostgreSQL: %v %s", v, res.body)
	}

	// Nothing an operator can't already see in the overview goes out: no
	// order or rider identifiers, no credentials, no coordinates.
	out := f.all()
	for _, banned := range []string{ready.String(), r.ID.String(), w.Admin.Token, string(jwtKey), groqTestKey, `"lat"`, `"lng"`} {
		if strings.Contains(out, banned) {
			t.Fatalf("outbound body contains %q", banned)
		}
	}
	if !strings.Contains(out, "operator_question") {
		t.Fatal("ops profile not used")
	}
}

// Cohort isolation, and evaluator mode never exposes the route.
func TestOpsCopilotCohortIsolationAndEvalMode(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true, copilot: true})
	adm := newWorld(t, s).Admin
	expect(t, s.call(t, "POST", "/api/admin/copilot/ask", adm.Token, map[string]any{"question": "Summarize dispatch health."}), 404, "NOT_FOUND")

	a := s.cohort(t, 2, pickup)
	b := s.cohort(t, 3, pickup)
	cohortA, cohortB := cohortOf(t, s, a.restaurant.ID), cohortOf(t, s, b.restaurant.ID)
	decodeOrder(t, s.callH(t, "POST", "/api/orders", a.customer.Token,
		`{"restaurant_id":"`+a.restaurant.ID.String()+`","total":99.00}`, map[string]string{"Idempotency-Key": uuid.NewString()}))

	admin := auth.Principal{ID: adm.ID, Role: auth.RoleAdmin}
	ask := func(c uuid.UUID, q string) copilotAnswer {
		ans, err := s.copilot.Ask(context.Background(), admin, opscopilot.Request{Question: q, Window: "1h", Cohort: &c})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(ans)
		var out copilotAnswer
		_ = json.Unmarshal(raw, &out)
		return out
	}
	qa, qb := ask(cohortA, "Summarize dispatch health."), ask(cohortB, "Summarize dispatch health.")
	va, _ := factValue(qa, "unpaid_placed")
	vb, _ := factValue(qb, "unpaid_placed")
	if va != float64(1) || vb != float64(0) {
		t.Fatalf("cohort isolation: A=%v B=%v", va, vb)
	}
	ra, _ := factValue(ask(cohortA, "Which regions have a rider shortage?"), "riders_total")
	rb, _ := factValue(ask(cohortB, "Which regions have a rider shortage?"), "riders_total")
	if ra != float64(2) || rb != float64(3) {
		t.Fatalf("rider cohort isolation: A=%v B=%v", ra, rb)
	}
	if _, err := s.copilot.Ask(context.Background(), auth.Principal{ID: a.customer.ID, Role: auth.RoleCustomer}, opscopilot.Request{Question: "x", Cohort: &cohortA}); err == nil {
		t.Fatal("customer principal must be refused by the service too")
	}
}

func factValue(a copilotAnswer, name string) (any, bool) {
	for _, f := range a.Facts {
		if f.Fact == name {
			return f.Value, true
		}
	}
	return nil, false
}

func newLoopbackGroq(t *testing.T, f *groqFake) *groqx.Provider {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	p, err := groqx.NewLoopbackForTest(groqx.Config{APIKey: groqTestKey, Timeout: 8 * time.Second}, srv.URL+"/openai/v1")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
