package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/api"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/eval"
	"tomatolive/internal/application/location"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/application/tracking"
	httpapi "tomatolive/internal/transport/http"
)

var key = []byte("0123456789abcdef0123456789abcdef-http-test")

type memActors struct {
	mu sync.Mutex
	m  map[uuid.UUID]auth.ActorRecord
}

func (s *memActors) put(id uuid.UUID, r auth.Role) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[id] = auth.ActorRecord{ID: id, Role: r, Enabled: true, TokenVersion: 1}
}
func (s *memActors) GetActor(_ context.Context, id uuid.UUID) (auth.ActorRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.m[id]
	if !ok {
		return auth.ActorRecord{}, auth.ErrNotFound
	}
	return a, nil
}
func (s *memActors) FindByUsername(context.Context, string) (auth.ActorRecord, error) {
	return auth.ActorRecord{}, auth.ErrNotFound
}
func (s *memActors) UpsertAdmin(context.Context, uuid.UUID, string, string) (uuid.UUID, error) {
	return uuid.Nil, errors.New("unused")
}

// fakeEval records calls and lets tests inject failures. It also registers
// created actors in the auth store so returned tokens authenticate.
type fakeEval struct {
	actors      *memActors
	seedErr     error
	discarded   []uuid.UUID
	removed     int
	readyMarked int
}

func (f *fakeEval) CreateCohort(_ context.Context, c eval.Cohort) error {
	for _, r := range c.Riders {
		f.actors.put(r.ID, auth.RoleRider)
	}
	for _, r := range c.Restaurants {
		f.actors.put(r.ID, auth.RoleRestaurant)
	}
	for _, r := range c.Customers {
		f.actors.put(r.ID, auth.RoleCustomer)
	}
	return nil
}
func (f *fakeEval) MarkReady(context.Context, uuid.UUID) error { f.readyMarked++; return nil }
func (f *fakeEval) Discard(_ context.Context, id uuid.UUID) error {
	f.discarded = append(f.discarded, id)
	return nil
}
func (f *fakeEval) SeedRiders(context.Context, string, []eval.RiderSeed) error { return f.seedErr }
func (f *fakeEval) RemoveRiders(_ context.Context, _ string, ids []uuid.UUID) error {
	f.removed += len(ids)
	return nil
}

type harness struct {
	h      http.Handler
	srv    *httpapi.Server
	tokens *auth.Tokens
	actors *memActors
	fe     *fakeEval
}

// emptyOffers is a dispatch.Store with no offers (only PendingOffers,
// Accept and Decline are reachable from HTTP).
type emptyOffers struct{ dispatch.Store }

func (emptyOffers) PendingOffers(context.Context, uuid.UUID) ([]dispatch.OfferRef, error) {
	return nil, nil
}

func (emptyOffers) Accept(context.Context, uuid.UUID, uuid.UUID) (dispatch.AcceptResult, error) {
	return dispatch.AcceptResult{}, dispatch.ErrOfferNotFound
}

func (emptyOffers) Decline(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "", dispatch.ErrOfferNotFound
}

func newHarness(t *testing.T, evalMode bool, pgErr, redisErr error, opts ...func(*httpapi.Deps)) *harness {
	t.Helper()
	tk, err := auth.NewTokens(key, "tomato-live", "tomato-live-api")
	if err != nil {
		t.Fatal(err)
	}
	actors := &memActors{m: map[uuid.UUID]auth.ActorRecord{}}
	fe := &fakeEval{actors: actors}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var es *eval.Service
	if evalMode {
		es = &eval.Service{Store: fe, Presence: fe, Tokens: tk, TokenTTL: time.Hour, Log: log}
	}
	deps := httpapi.Deps{
		Log: log, Auth: &auth.Service{Tokens: tk, Store: actors, TTL: time.Hour}, Eval: es, EvalMode: evalMode, DemoPayments: evalMode,
		Postgres: httpapi.PingFunc(func(context.Context) error { return pgErr }),
		Redis:    httpapi.PingFunc(func(context.Context) error { return redisErr }),
		OpenAPI:  api.OpenAPI, MaxBodyBytes: 4096, RequestTimeout: 5 * time.Second,
		// No stores: unit tests only exercise validation that precedes
		// persistence (header/signature checks). Persistence is covered by
		// the integration suite against real PostgreSQL.
		Orders:      &orders.Service{Cfg: orders.Config{EvalMode: evalMode}},
		Payments:    &payments.Service{Cfg: payments.Config{Secret: []byte("unit-test-webhook-secret"), MaxAge: 300 * time.Second, FutureSkew: 30 * time.Second}},
		CORSOrigins: []string{"https://ui.example.com"},
		// Offers read an empty in-memory store; location tests here only
		// exercise validation that precedes Redis.
		Dispatch: &dispatch.Service{Store: emptyOffers{}},
		Location: &location.Service{},
		// Tracking reads a fake store that knows no orders (404 for all);
		// stream behaviour is covered against real PostgreSQL/Redis.
		Tracking: &tracking.Service{Orders: oneOrder{}, Store: noStore{}, Presence: noPresence{}},
		Support:  echoSupport{},
		// Read APIs without a store: unit tests cover authorization and
		// query validation, which precede persistence; reads themselves are
		// covered against real PostgreSQL/Redis in tests/integration.
		Reads: &readmodel.Service{},
	}
	for _, o := range opts {
		o(&deps)
	}
	h, s := httpapi.New(deps)
	return &harness{h: h, srv: s, tokens: tk, actors: actors, fe: fe}
}

func (h *harness) token(t *testing.T, id uuid.UUID, r auth.Role) string {
	t.Helper()
	h.actors.put(id, r)
	s, _, err := h.tokens.Issue(id, r, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (h *harness) do(method, path, token string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

// assertEnvelope checks the exact error envelope and returns the code.
func assertEnvelope(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("want status %d got %d body %s", status, rec.Code, rec.Body.String())
	}
	var raw map[string]map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw) != 1 {
		t.Fatalf("not an envelope: %s", rec.Body.String())
	}
	e := raw["error"]
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != "code,details,message,request_id" {
		t.Fatalf("envelope keys %v", keys)
	}
	var got, rid string
	_ = json.Unmarshal(e["code"], &got)
	_ = json.Unmarshal(e["request_id"], &rid)
	if got != code {
		t.Fatalf("want code %s got %s", code, got)
	}
	if _, err := uuid.Parse(rid); err != nil || rec.Header().Get("X-Request-ID") != rid {
		t.Fatalf("request_id %q must be a UUID matching X-Request-ID %q", rid, rec.Header().Get("X-Request-ID"))
	}
	if string(e["details"])[0] != '{' {
		t.Fatalf("details must be an object: %s", e["details"])
	}
}

func TestErrorEnvelopeAndAuthPolicy(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	riderA, riderB := uuid.New(), uuid.New()
	tokA := h.token(t, riderA, auth.RoleRider)
	cust := h.token(t, uuid.New(), auth.RoleCustomer)
	rest := h.token(t, uuid.New(), auth.RoleRestaurant)
	order := uuid.NewString()

	assertEnvelope(t, h.do("GET", "/no/such/path", "", nil), 404, "NOT_FOUND")
	assertEnvelope(t, h.do("DELETE", "/api/orders", cust, nil), 405, "METHOD_NOT_ALLOWED")
	assertEnvelope(t, h.do("POST", "/api/orders", "", nil), 401, "UNAUTHENTICATED")
	assertEnvelope(t, h.do("POST", "/api/orders", "not-a-jwt", nil), 401, "UNAUTHENTICATED")

	// Token for an actor the store does not know (e.g. deleted) is rejected.
	ghost, _, _ := h.tokens.Issue(uuid.New(), auth.RoleCustomer, 1, time.Hour)
	assertEnvelope(t, h.do("POST", "/api/orders", ghost, nil), 401, "UNAUTHENTICATED")

	// Query-string tokens are not accepted.
	assertEnvelope(t, h.do("GET", "/api/orders/"+order+"/track?token="+cust, "", nil), 401, "UNAUTHENTICATED")

	// Role policy.
	assertEnvelope(t, h.do("POST", "/api/orders", tokA, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("POST", "/api/orders", rest, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("GET", "/api/riders/"+riderA.String()+"/offers", cust, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("GET", "/api/orders/"+order+"/track", rest, nil), 403, "FORBIDDEN")

	// Ownership: rider A may not act as rider B.
	assertEnvelope(t, h.do("GET", "/api/riders/"+riderB.String()+"/offers", tokA, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("POST", "/api/riders/"+riderB.String()+"/location", tokA, []byte(`{"lat":1,"lng":1}`)), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("POST", "/api/riders/"+riderB.String()+"/offers/"+uuid.NewString()+"/accept", tokA, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("POST", "/api/riders/"+riderB.String()+"/offers/"+uuid.NewString()+"/decline", tokA, nil), 403, "FORBIDDEN")
	assertEnvelope(t, h.do("POST", "/api/riders/"+riderA.String()+"/offers/"+uuid.NewString()+"/accept", cust, nil), 403, "FORBIDDEN")

	// Path validation.
	assertEnvelope(t, h.do("GET", "/api/orders/not-a-uuid", cust, nil), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("POST", "/api/riders/"+riderA.String()+"/offers/xyz/accept", tokA, nil), 400, "INVALID_REQUEST")

	// Tracking (P2-04) authorizes the order before any stream starts: an
	// order the caller cannot see is the same 404 as a missing one.
	custID := uuid.New()
	custTok := h.token(t, custID, auth.RoleCustomer)
	assertEnvelope(t, h.do("GET", "/api/orders/"+order+"/track", custTok, nil), 404, "NOT_FOUND")
	// Accept (P1-11) and decline (P1-12): an offer the rider does not own is 404.
	assertEnvelope(t, h.do("POST", "/api/riders/"+riderA.String()+"/offers/"+uuid.NewString()+"/accept", tokA, nil), 404, "OFFER_NOT_FOUND")
	assertEnvelope(t, h.do("POST", "/api/riders/"+riderA.String()+"/offers/"+uuid.NewString()+"/decline", tokA, nil), 404, "OFFER_NOT_FOUND")
	// Offers (P1-09) answer the exact contract shape, empty when none.
	rec := h.do("GET", "/api/riders/"+riderA.String()+"/offers", tokA, nil)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"offers":[]}` {
		t.Fatalf("offers exact empty shape: %d %s", rec.Code, rec.Body.String())
	}
	// Location (P1-05) validates strictly before touching Redis.
	for _, b := range []string{`{"lat":1}`, `{"lng":1}`, `{"lat":"1","lng":1}`, `{"lat":91,"lng":1}`, `{"lat":1,"lng":181}`,
		`{"lat":85.06,"lng":1}`, `[]`, `{"lat":1,"lng":1,"seq":-1}`, `{"lat":1,"lng":1,"seq":1.5}`, `{"lat":1,"lng":1,"accuracy":-3}`,
		`{"lat":1,"lng":1,"seq":2,"sequence":3}`, `{"lat":1,"lng":1}{"x":1}`, `{"lat":null,"lng":1}`} {
		r := h.do("POST", "/api/riders/"+riderA.String()+"/location", tokA, []byte(b))
		if r.Code != 400 {
			t.Fatalf("location body %s: want 400 got %d %s", b, r.Code, r.Body.String())
		}
	}
	// Implemented routes validate before touching storage.
	assertEnvelope(t, h.do("POST", "/api/orders", cust, []byte(`{}`)), 400, "IDEMPOTENCY_KEY_REQUIRED")
	assertEnvelope(t, h.do("POST", "/api/payments/webhook", "", []byte(`{}`)), 401, "INVALID_SIGNATURE")

	// Body limit (MaxBodyBytes=4096 in harness).
	big := bytes.Repeat([]byte("a"), 5000)
	assertEnvelope(t, h.do("POST", "/api/auth/login", "", []byte(`{"username":"`+string(big)+`","password":"x"}`)), 413, "PAYLOAD_TOO_LARGE")
	assertEnvelope(t, h.do("POST", "/api/auth/login", "", []byte(`{"username":"nobody","password":"wrong"}`)), 401, "INVALID_CREDENTIALS")
	assertEnvelope(t, h.do("POST", "/api/auth/login", "", []byte(`{"username":"x"}`)), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("POST", "/api/auth/login", "", []byte(`{"username":"x","password":"y","role":"admin"}`)), 400, "INVALID_REQUEST")
}

func TestEvalHookDisabledIsPlain404(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	body := []byte(`{"riders":1,"restaurants":1,"customers":1,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}`)
	rec := h.do("POST", "/api/eval/actors", "", body)
	assertEnvelope(t, rec, 404, "NOT_FOUND")
	// Indistinguishable from an unknown route (no hint that the hook exists).
	other := h.do("POST", "/api/eval/actorz", "", body)
	if other.Code != rec.Code || rec.Header().Get("Allow") != "" {
		t.Fatal("disabled hook must look like any unknown path")
	}
	if h.fe.readyMarked != 0 {
		t.Fatal("no provisioning may happen when disabled")
	}
}

func TestEvalHookExactShape(t *testing.T) {
	h := newHarness(t, true, nil, nil)
	// No Authorization header or any other hidden header is required.
	rec := h.do("POST", "/api/eval/actors", "", []byte(`{"riders":3,"restaurants":2,"customers":4,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string][]map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 3 || len(raw["riders"]) != 3 || len(raw["restaurants"]) != 2 || len(raw["customers"]) != 4 {
		t.Fatalf("unexpected top-level shape: %s", rec.Body.String())
	}
	check := func(group string, wantKeys string, role auth.Role) {
		for _, item := range raw[group] {
			keys := make([]string, 0, len(item))
			for k := range item {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if strings.Join(keys, ",") != wantKeys {
				t.Fatalf("%s item keys %v want %s", group, keys, wantKeys)
			}
			var id, tok string
			_ = json.Unmarshal(item["id"], &id)
			_ = json.Unmarshal(item["token"], &tok)
			sub, claims, err := h.tokens.Verify(tok)
			if err != nil || sub.String() != id || claims.Role != role {
				t.Fatalf("%s token invalid or wrong role: %v %v", group, err, claims.Role)
			}
			if claims.Role == auth.RoleAdmin {
				t.Fatal("hook must never mint admin tokens")
			}
		}
	}
	check("riders", "capacity,id,token", auth.RoleRider)
	check("restaurants", "id,token", auth.RoleRestaurant)
	check("customers", "id,token", auth.RoleCustomer)
	if string(raw["riders"][0]["capacity"]) != "2" {
		t.Fatalf("capacity %s", raw["riders"][0]["capacity"])
	}
	// Returned tokens work on protected routes for their own role.
	var riderID, riderTok string
	_ = json.Unmarshal(raw["riders"][0]["id"], &riderID)
	_ = json.Unmarshal(raw["riders"][0]["token"], &riderTok)
	if rec := h.do("GET", "/api/riders/"+riderID+"/offers", riderTok, nil); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"offers":[]}` {
		t.Fatalf("eval rider token on own offers: %d %s", rec.Code, rec.Body.String())
	}

	// Validation errors use the envelope.
	assertEnvelope(t, h.do("POST", "/api/eval/actors", "", []byte(`{"riders":1,"near":{"lat":1,"lng":1}}`)), 400, "INVALID_REQUEST")
	assertEnvelope(t, h.do("POST", "/api/eval/actors", "", []byte(`{"near":{"lat":91,"lng":1}}`)), 422, "INVALID_LOCATION")
}

func TestEvalHookSeedFailureReportsNothing(t *testing.T) {
	h := newHarness(t, true, nil, nil)
	h.fe.seedErr = errors.New("redis down")
	rec := h.do("POST", "/api/eval/actors", "", []byte(`{"riders":5,"restaurants":1,"customers":1,"near":{"lat":1,"lng":1},"rider_capacity":2}`))
	assertEnvelope(t, rec, 503, "SEED_FAILED")
	if strings.Contains(rec.Body.String(), "token") {
		t.Fatal("no tokens may be returned on failure")
	}
	if len(h.fe.discarded) != 1 || h.fe.removed != 5 || h.fe.readyMarked != 0 {
		t.Fatalf("cleanup not performed: discarded=%d removed=%d ready=%d", len(h.fe.discarded), h.fe.removed, h.fe.readyMarked)
	}
}

func TestHealth(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	if rec := h.do("GET", "/health/live", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("live: %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.do("GET", "/health/ready", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ready"`) {
		t.Fatalf("ready: %d %s", rec.Code, rec.Body.String())
	}
	h = newHarness(t, false, nil, errors.New("redis down"))
	if rec := h.do("GET", "/health/ready", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"degraded"`) {
		t.Fatalf("redis down should be degraded 200: %d %s", rec.Code, rec.Body.String())
	}
	h = newHarness(t, false, errors.New("pg down"), nil)
	if rec := h.do("GET", "/health/ready", "", nil); rec.Code != 503 || !strings.Contains(rec.Body.String(), `"not_ready"`) {
		t.Fatalf("pg down should be 503: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDocsAndSpecServed(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	rec := h.do("GET", "/docs", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/openapi.json") || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("docs: %d", rec.Code)
	}
	rec = h.do("GET", "/openapi.json", "", nil)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), api.OpenAPI) {
		t.Fatal("openapi.json must serve the embedded spec")
	}
}

func TestCORSAllowlist(t *testing.T) {
	h := newHarness(t, false, nil, nil)
	pre := func(origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("OPTIONS", "/api/orders", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type,idempotency-key")
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, req)
		return rec
	}
	ok := pre("https://ui.example.com")
	if ok.Code != 204 || ok.Header().Get("Access-Control-Allow-Origin") != "https://ui.example.com" ||
		!strings.Contains(ok.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key") ||
		ok.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("allowed preflight: %d %v", ok.Code, ok.Header())
	}
	bad := pre("https://evil.example.com")
	if bad.Header().Get("Access-Control-Allow-Origin") != "" || bad.Code == 204 {
		t.Fatalf("disallowed origin must get no CORS grant: %d %v", bad.Code, bad.Header())
	}
	// Simple request from an allowed origin carries the grant; others do not.
	req := httptest.NewRequest("GET", "/health/live", nil)
	req.Header.Set("Origin", "https://ui.example.com")
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://ui.example.com" || !strings.Contains(strings.Join(rec.Header().Values("Vary"), ","), "Origin") {
		t.Fatalf("simple request: %v", rec.Header())
	}
	req = httptest.NewRequest("GET", "/health/live", nil)
	req.Header.Set("Origin", "null")
	rec = httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("null origin must not be granted")
	}
}

// echoSupport is a stand-in asker (support behaviour is tested in
// application/support and the integration suite).
type echoSupport struct{}

func (echoSupport) Ask(_ context.Context, _ orders.Principal, r httpapi.SupportRequest) (any, error) {
	return map[string]any{"question_runes": len([]rune(r.Question)), "has_order": r.OrderID != nil}, nil
}
