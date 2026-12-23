package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/ratelimit"
	appsurge "tomatolive/internal/application/surge"
	httpapi "tomatolive/internal/transport/http"
)

// recLimiter records keys and denies keys listed in deny.
type recLimiter struct {
	mu   sync.Mutex
	keys []string
	deny map[string]time.Duration
}

func (l *recLimiter) Allow(_ context.Context, key string, _ ratelimit.Budget) ratelimit.Decision {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.keys = append(l.keys, key)
	if d, ok := l.deny[key]; ok {
		return ratelimit.Decision{Allowed: false, RetryAfter: d, Backend: "redis"}
	}
	return ratelimit.Decision{Allowed: true, Backend: "redis"}
}

func withLimiter(l ratelimit.Limiter) func(*httpapi.Deps) {
	return func(d *httpapi.Deps) { d.RateLimiter, d.RateBudgets = l, ratelimit.DefaultBudgets() }
}

func TestRateLimitOffWiresNothing(t *testing.T) {
	h := newHarness(t, false, nil, nil) // FEATURE_RATE_LIMIT=false: no limiter
	rider := uuid.New()
	tok := h.token(t, rider, auth.RoleRider)
	for i := 0; i < 50; i++ {
		if rec := h.do("GET", "/api/riders/"+rider.String()+"/offers", tok, nil); rec.Code != http.StatusOK {
			t.Fatalf("poll %d: %d", i, rec.Code)
		}
	}
}

func TestRateLimitedResponseHasRetryAfterAndEnvelope(t *testing.T) {
	rider := uuid.New()
	l := &recLimiter{deny: map[string]time.Duration{ratelimit.Key(ratelimit.OfferPoll, rider.String()): 1500 * time.Millisecond}}
	h := newHarness(t, false, nil, nil, withLimiter(l))
	rec := h.do("GET", "/api/riders/"+rider.String()+"/offers", h.token(t, rider, auth.RoleRider), nil)
	assertEnvelope(t, rec, http.StatusTooManyRequests, "RATE_LIMITED")
	if got := rec.Header().Get("Retry-After"); got != "2" {
		t.Fatalf("Retry-After %q, want 2 (1.5 s rounded up)", got)
	}
	var body struct {
		Error struct {
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Error.Details["category"] != "offer_poll" || body.Error.Details["retry_after_seconds"] != float64(2) {
		t.Fatalf("details %v", body.Error.Details)
	}
	// Another rider's budget is independent.
	other := uuid.New()
	if rec := h.do("GET", "/api/riders/"+other.String()+"/offers", h.token(t, other, auth.RoleRider), nil); rec.Code != http.StatusOK {
		t.Fatalf("other rider limited: %d", rec.Code)
	}
}

func TestAuthenticatedBudgetsAreKeyedByActorNotSharedIP(t *testing.T) {
	l := &recLimiter{}
	h := newHarness(t, false, nil, nil, withLimiter(l))
	// Two riders from the same client address (httptest uses 192.0.2.1).
	a, b := uuid.New(), uuid.New()
	h.do("GET", "/api/riders/"+a.String()+"/offers", h.token(t, a, auth.RoleRider), nil)
	h.do("GET", "/api/riders/"+b.String()+"/offers", h.token(t, b, auth.RoleRider), nil)
	if len(l.keys) != 2 || l.keys[0] != "rl:offer_poll:actor:"+a.String() || l.keys[1] != "rl:offer_poll:actor:"+b.String() {
		t.Fatalf("keys %v", l.keys)
	}
	for _, k := range l.keys {
		if strings.Contains(k, "192.0.2.1") {
			t.Fatalf("authenticated key uses client IP: %s", k)
		}
	}
}

func TestUnauthenticatedRequestsDoNotConsumeActorBudgets(t *testing.T) {
	l := &recLimiter{}
	h := newHarness(t, false, nil, nil, withLimiter(l))
	rider := uuid.New()
	assertEnvelope(t, h.do("GET", "/api/riders/"+rider.String()+"/offers", "", nil), http.StatusUnauthorized, "UNAUTHENTICATED")
	other := uuid.New() // wrong rider: forbidden before the budget
	assertEnvelope(t, h.do("GET", "/api/riders/"+rider.String()+"/offers", h.token(t, other, auth.RoleRider), nil), http.StatusForbidden, "FORBIDDEN")
	if len(l.keys) != 0 {
		t.Fatalf("budget consumed before auth: %v", l.keys)
	}
}

func TestPreAuthRoutesAreIPBudgeted(t *testing.T) {
	l := &recLimiter{deny: map[string]time.Duration{ratelimit.Key(ratelimit.Login, "192.0.2.1"): time.Second}}
	h := newHarness(t, true, nil, nil, withLimiter(l))
	assertEnvelope(t, h.do("POST", "/api/auth/login", "", []byte(`{"username":"x","password":"y"}`)), http.StatusTooManyRequests, "RATE_LIMITED")
	h.do("POST", "/api/payments/webhook", "", []byte(`{}`))
	h.do("POST", "/api/eval/actors", "", []byte(`{}`))
	want := []string{"rl:login:ip:192.0.2.1", "rl:webhook:ip:192.0.2.1", "rl:eval_hook:ip:192.0.2.1"}
	if strings.Join(l.keys, ",") != strings.Join(want, ",") {
		t.Fatalf("keys %v want %v", l.keys, want)
	}
}

func TestForwardedHeadersCannotChangeTheIPKey(t *testing.T) {
	l := &recLimiter{}
	h := newHarness(t, false, nil, nil, withLimiter(l))
	req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{}`))
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	h.h.ServeHTTP(httptest.NewRecorder(), req)
	if len(l.keys) != 1 || l.keys[0] != "rl:login:ip:192.0.2.1" {
		t.Fatalf("keys %v", l.keys)
	}
}

func TestEveryBudgetedRouteUsesItsCategory(t *testing.T) {
	l := &recLimiter{}
	h := newHarness(t, true, nil, nil, withLimiter(l))
	rider, cust, adm := uuid.New(), uuid.New(), uuid.New()
	rt, ct, at := h.token(t, rider, auth.RoleRider), h.token(t, cust, auth.RoleCustomer), h.token(t, adm, auth.RoleAdmin)
	r, o, off := rider.String(), uuid.NewString(), uuid.NewString()
	calls := []struct{ method, path, tok string }{
		{"POST", "/api/orders", ct}, {"GET", "/api/orders/" + o, ct}, {"POST", "/api/orders/" + o + "/status", ct},
		{"GET", "/api/orders/" + o + "/track", ct}, {"POST", "/api/riders/" + r + "/location", rt},
		{"GET", "/api/riders/" + r + "/offers", rt}, {"POST", "/api/riders/" + r + "/session", rt},
		{"POST", "/api/riders/" + r + "/offers/" + off + "/accept", rt}, {"POST", "/api/riders/" + r + "/offers/" + off + "/decline", rt},
		{"POST", "/api/support/ask", ct}, {"GET", "/api/admin/surge", at},
	}
	for _, c := range calls {
		h.do(c.method, c.path, c.tok, []byte(`{}`))
	}
	var cats []string
	for _, k := range l.keys {
		cats = append(cats, strings.Split(k, ":")[1])
	}
	want := "order_create,order_read,order_status,track_connect,rider_location,offer_poll,rider_session,offer_action,offer_action,support,admin"
	if strings.Join(cats, ",") != want {
		t.Fatalf("categories %v\nwant %s", cats, want)
	}
	// Health, docs and the spec are never budgeted.
	n := len(l.keys)
	for _, p := range []string{"/health/live", "/health/ready", "/openapi.json", "/docs"} {
		h.do("GET", p, "", nil)
	}
	if len(l.keys) != n {
		t.Fatal("unbudgeted route consumed a budget")
	}
}

type fixedHeatmap struct{ h appsurge.Heatmap }

func (f fixedHeatmap) Heatmap(context.Context, time.Time) (appsurge.Heatmap, error) { return f.h, nil }

func TestAdminSurgeIsAdminOnlyAndReportsDisabled(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	assertEnvelope(t, h.do("GET", "/api/admin/surge", "", nil), http.StatusUnauthorized, "UNAUTHENTICATED")
	assertEnvelope(t, h.do("GET", "/api/admin/surge", h.token(t, uuid.New(), auth.RoleCustomer), nil), http.StatusForbidden, "FORBIDDEN")
	rec := h.do("GET", "/api/admin/surge", h.token(t, uuid.New(), auth.RoleAdmin), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":false`) || !strings.Contains(rec.Body.String(), `"zones":[]`) {
		t.Fatalf("disabled heatmap: %d %s", rec.Code, rec.Body.String())
	}
	h = newHarness(t, false, nil, nil, func(d *httpapi.Deps) {
		d.Surge = fixedHeatmap{appsurge.Heatmap{Enabled: true, AssignmentPolicy: "surge", Resolution: 8, Zones: []appsurge.ZoneView{{Cell: "88618c4c09fffff", Demand: 3}}}}
	})
	rec = h.do("GET", "/api/admin/surge", h.token(t, uuid.New(), auth.RoleAdmin), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"assignment_policy":"surge"`) || !strings.Contains(rec.Body.String(), `"demand":3`) {
		t.Fatalf("heatmap: %d %s", rec.Code, rec.Body.String())
	}
}
