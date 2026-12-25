package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/eval"
	"tomatolive/internal/application/location"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/application/ratelimit"
	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/application/tracking"
)

// Pinger is a dependency health probe.
type Pinger interface {
	Ping(ctx context.Context) error
}

// PingFunc adapts a function to Pinger.
type PingFunc func(ctx context.Context) error

// Ping implements Pinger.
func (f PingFunc) Ping(ctx context.Context) error { return f(ctx) }

// Deps are the server's collaborators, wired in cmd (composition root).
type Deps struct {
	Log         *slog.Logger
	Auth        *auth.Service
	Eval        *eval.Service // nil unless EVAL_MODE=true
	Orders      *orders.Service
	Payments    *payments.Service
	Location    *location.Service
	Dispatch    *dispatch.Service
	CORSOrigins []string // exact-match allowlist; empty disables CORS
	EvalMode    bool
	// DemoPayments registers the owner-only mock payment route (ADR D43);
	// honoured only together with EvalMode.
	DemoPayments   bool
	Postgres       Pinger
	Redis          Pinger
	OpenAPI        []byte
	MaxBodyBytes   int64
	RequestTimeout time.Duration
	// Live tracking (P2-04); Tracking nil keeps the route at 501.
	Tracking *tracking.Service
	Bus      tracking.Bus // optional best-effort change signals
	Track    TrackConfig
	// Support (P2-07); nil keeps the route at 501.
	Support SupportAsker
	// RateLimiter (P4-01) is nil unless FEATURE_RATE_LIMIT=true; nil wires
	// no limiting at all. RateBudgets must then hold every category.
	RateLimiter ratelimit.Limiter
	RateBudgets map[ratelimit.Category]ratelimit.Budget
	// Surge (P4-02) serves the admin heatmap; nil keeps it disabled.
	Surge SurgeReader
	// Reads (frontend F2-02) serves the role-scoped read APIs; nil keeps
	// them at 501. Prom is the optional private-Prometheus adapter.
	Reads *readmodel.Service
	Prom  MetricsQuerier
	// Copilot (COPILOT-04) is the optional admin operations copilot; nil
	// (the default and always in EVAL_MODE) answers 404 on its route.
	Copilot CopilotAsker
}

// Server holds handler state.
type Server struct {
	log        *slog.Logger
	auth       Authenticator
	authSvc    *auth.Service
	eval       *eval.Service
	orders     *orders.Service
	payments   *payments.Service
	location   *location.Service
	dispatcher *dispatch.Service
	evalMode   bool
	pg         Pinger
	tracking   *tracking.Service
	bus        tracking.Bus
	trackCfg   TrackConfig
	streams    streamLimiter
	closing    chan struct{} // closed by CloseStreams (graceful shutdown)
	closeOnce  sync.Once
	support    SupportAsker
	redis      Pinger
	openapi    []byte
	mux        *http.ServeMux
	routes     []Route
	limiter    ratelimit.Limiter
	budgets    map[ratelimit.Category]ratelimit.Budget
	surge      SurgeReader
	reads      *readmodel.Service
	prom       MetricsQuerier
	copilot    CopilotAsker
}

// Route describes a registered route; used by the OpenAPI contract test.
type Route struct {
	Method      string
	Path        string // OpenAPI-style path, e.g. /api/orders/{id}
	Implemented bool
}

var (
	everyRole     = []auth.Role{auth.RoleCustomer, auth.RoleRestaurant, auth.RoleRider, auth.RoleAdmin}
	riderOnly     = []auth.Role{auth.RoleRider}
	riderAdmin    = []auth.Role{auth.RoleRider, auth.RoleAdmin}
	customerOnly  = []auth.Role{auth.RoleCustomer}
	customerAdmin = []auth.Role{auth.RoleCustomer, auth.RoleAdmin}
	adminOnly     = []auth.Role{auth.RoleAdmin}
)

// New builds the HTTP handler with all middleware applied.
func New(d Deps) (http.Handler, *Server) {
	s := &Server{log: d.Log, auth: d.Auth, authSvc: d.Auth, eval: d.Eval, evalMode: d.EvalMode,
		orders: d.Orders, payments: d.Payments, location: d.Location, dispatcher: d.Dispatch,
		pg: d.Postgres, redis: d.Redis, openapi: d.OpenAPI, mux: http.NewServeMux(),
		tracking: d.Tracking, bus: d.Bus, trackCfg: d.Track.withDefaults(), support: d.Support, closing: make(chan struct{}),
		limiter: d.RateLimiter, budgets: d.RateBudgets, surge: d.Surge, reads: d.Reads, prom: d.Prom}
	if !d.EvalMode {
		s.copilot = d.Copilot // never in EVAL_MODE, whatever the wiring
	}
	rl := s.rateLimited

	s.handle("GET", "/health/live", true, s.live)
	s.handle("GET", "/health/ready", true, s.ready)
	s.handle("GET", "/docs", true, s.docs)
	s.handle("GET", "/openapi.json", true, s.openapiJSON)
	// Optional customer tracker page (static, same origin; P2-09).
	s.handle("GET", "/track", true, s.trackerPage)
	s.handle("GET", "/track/{file}", true, s.trackerAsset)
	s.handle("POST", "/api/auth/login", true, rl(ratelimit.Login, s.login))
	if d.EvalMode && d.Eval != nil {
		// Registered only in EVAL_MODE; otherwise the path is an ordinary 404.
		s.handle("POST", "/api/eval/actors", true, rl(ratelimit.EvalHook, s.evalActors))
	}

	// Rate limits (FEATURE_RATE_LIMIT, P4-01) wrap handlers inside
	// requireAuth so actor budgets are keyed by the authenticated actor.
	s.handle("POST", "/api/orders", true, s.requireAuth(customerOnly, rl(ratelimit.OrderCreate, s.createOrder)))
	s.handle("GET", "/api/orders/{id}", true, s.requireAuth(everyRole, rl(ratelimit.OrderRead, s.withPathUUID("id", s.getOrder))))
	s.handle("POST", "/api/orders/{id}/status", true, s.requireAuth(everyRole, rl(ratelimit.OrderStatus, s.withPathUUID("id", s.postOrderStatus))))
	if d.Tracking != nil {
		s.handle("GET", "/api/orders/{id}/track", true, s.requireAuth(customerAdmin, rl(ratelimit.TrackConnect, s.withPathUUID("id", s.trackOrder))))
	} else {
		s.handle("GET", "/api/orders/{id}/track", false, s.requireAuth(customerAdmin, s.withPathUUID("id", s.notReady("P2-04"))))
	}
	s.handle("POST", "/api/riders/{id}/location", true, s.requireAuth(riderOnly, s.riderScoped(rl(ratelimit.RiderPing, s.riderLocation))))
	s.handle("GET", "/api/riders/{id}/offers", true, s.requireAuth(riderOnly, s.riderScoped(rl(ratelimit.OfferPoll, s.riderOffers))))
	s.handle("POST", "/api/riders/{id}/session", true, s.requireAuth(riderOnly, s.riderScoped(rl(ratelimit.RiderSession, s.riderSession))))
	s.handle("POST", "/api/riders/{id}/offers/{offerId}/accept", true, s.requireAuth(riderOnly, s.riderScoped(rl(ratelimit.OfferAction, s.withPathUUID("offerId", s.riderAcceptOffer)))))
	s.handle("POST", "/api/riders/{id}/offers/{offerId}/decline", true, s.requireAuth(riderOnly, s.riderScoped(rl(ratelimit.OfferAction, s.withPathUUID("offerId", s.riderDeclineOffer)))))
	s.handle("POST", "/api/payments/webhook", true, rl(ratelimit.Webhook, s.paymentWebhook)) // signature-authenticated, no JWT
	if d.DemoPayments && d.EvalMode && d.Payments != nil {
		// Public-demo mock payment (ADR D43): absent (404) unless enabled.
		s.handle("POST", "/api/demo/orders/{id}/pay", true, s.requireAuth(customerOnly, rl(ratelimit.OrderStatus, s.withPathUUID("id", s.demoPay))))
	}
	if d.Support != nil {
		s.handle("POST", "/api/support/ask", true, s.requireAuth(customerAdmin, rl(ratelimit.Support, s.supportAsk)))
	} else {
		s.handle("POST", "/api/support/ask", false, s.requireAuth(customerAdmin, s.notReady("P2-07")))
	}
	// Optional surge heatmap (P4-02), admin only. Always registered so the
	// contract is stable; it reports enabled=false when aggregation is off.
	s.handle("GET", "/api/admin/surge", true, s.requireAuth(adminOnly, rl(ratelimit.Admin, s.adminSurge)))
	// Optional operations copilot (COPILOT-04), admin only; 404 when off.
	s.handle("POST", "/api/admin/copilot/ask", true, s.requireAuth(adminOnly, rl(ratelimit.Admin, s.adminCopilotAsk)))

	// Role-scoped read APIs for the optional web workspaces (frontend F2-02,
	// ADR D40). Additive: no existing route, body or response changes.
	if d.Reads != nil {
		s.handle("GET", "/api/orders", true, s.requireAuth(everyRole, rl(ratelimit.OrderRead, s.listOrders)))
		s.handle("GET", "/api/riders/{id}/overview", true, s.requireAuth(riderOnly, s.riderScoped(rl(ratelimit.OfferPoll, s.riderOverview))))
		s.handle("GET", "/api/riders/{id}/route", true, s.requireAuth(riderAdmin, s.withPathUUID("id", rl(ratelimit.OrderRead, s.riderRoute))))
		s.handle("GET", "/api/admin/riders", true, s.requireAuth(adminOnly, rl(ratelimit.Admin, s.adminRiders)))
		s.handle("GET", "/api/admin/overview", true, s.requireAuth(adminOnly, rl(ratelimit.Admin, s.adminOverview)))
		s.handle("GET", "/api/admin/metrics", true, s.requireAuth(adminOnly, rl(ratelimit.Admin, s.adminMetrics)))
	} else {
		for _, rt := range []struct {
			path  string
			roles []auth.Role
		}{
			{"/api/orders", everyRole}, {"/api/riders/{id}/overview", riderOnly}, {"/api/riders/{id}/route", riderAdmin},
			{"/api/admin/riders", adminOnly}, {"/api/admin/overview", adminOnly}, {"/api/admin/metrics", adminOnly},
		} {
			s.handle("GET", rt.path, false, s.requireAuth(rt.roles, s.notReady("F2-02")))
		}
	}

	var h http.Handler = http.HandlerFunc(s.dispatch)
	h = withLimits(d.MaxBodyBytes, d.RequestTimeout, h)
	h = withLogging(d.Log, h)
	h = withMetrics(h)
	h = withRecover(d.Log, h)
	h = withCORS(d.CORSOrigins, h)
	h = withSecurityHeaders(h)
	h = withRequestID(h)
	return h, s
}

// Routes lists registered routes.
func (s *Server) Routes() []Route { return append([]Route(nil), s.routes...) }

func (s *Server) handle(method, path string, implemented bool, h http.HandlerFunc) {
	s.mux.HandleFunc(method+" "+path, h)
	s.routes = append(s.routes, Route{Method: method, Path: path, Implemented: implemented})
}

// dispatch routes the request; unmatched requests (404/405) get the standard
// envelope instead of the mux's plain-text bodies.
func (s *Server) dispatch(w http.ResponseWriter, r *http.Request) {
	h, pattern := s.mux.Handler(r)
	setRoute(r.Context(), pattern)
	if pattern != "" {
		s.mux.ServeHTTP(w, r)
		return
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if allow := rec.Header().Get("Allow"); allow != "" {
		w.Header().Set("Allow", allow)
	}
	if rec.Code == http.StatusMethodNotAllowed {
		writeEnvelope(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed for this path.", nil)
		return
	}
	writeEnvelope(w, r, http.StatusNotFound, "NOT_FOUND", "No such resource.", nil)
}

func (s *Server) notReady(ticket string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, s.log, apperr.New(apperr.KindNotImplemented, "FEATURE_NOT_READY",
			"This endpoint is part of the contract but is not implemented yet.").
			WithDetails(map[string]any{"roadmap_ticket": ticket}))
	}
}

func (s *Server) withPathUUID(name string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := pathUUID(r, name); err != nil {
			writeError(w, r, s.log, err)
			return
		}
		next(w, r)
	}
}

func (s *Server) riderScoped(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := sameRider(r); err != nil {
			writeError(w, r, s.log, err)
			return
		}
		next(w, r)
	}
}

func (s *Server) live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ready requires PostgreSQL; Redis degradation is reported but does not fail
// readiness (status/payment/accept paths remain DB-backed, design §14).
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	checks := map[string]string{"postgres": "ok", "redis": "ok"}
	status, code := "ready", http.StatusOK
	if err := s.pg.Ping(ctx); err != nil {
		checks["postgres"] = "unavailable"
		status, code = "not_ready", http.StatusServiceUnavailable
	}
	if err := s.redis.Ping(ctx); err != nil {
		checks["redis"] = "unavailable"
		if status == "ready" {
			status = "degraded"
		}
	}
	writeJSON(w, code, map[string]any{"status": status, "checks": checks})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	var req loginRequest
	if err := decodeStrict(body, &req); err != nil || req.Username == "" || req.Password == "" {
		writeError(w, r, s.log, apperr.Invalid("body", "username and password are required"))
		return
	}
	res, err := s.authSvc.Login(r.Context(), req.Username, req.Password)
	if errors.Is(err, auth.ErrBadCredentials) {
		writeError(w, r, s.log, apperr.New(apperr.KindUnauthenticated, "INVALID_CREDENTIALS", "Invalid username or password."))
		return
	}
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": res.Token, "token_type": "Bearer", "expires_at": res.ExpiresAt.UTC().Format(time.RFC3339),
		"actor_id": res.ActorID, "role": res.Role,
	})
}

func (s *Server) evalActors(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	req, err := eval.ParseRequest(body)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	// Provisioning must not be abandoned midway by a client disconnect; it
	// gets its own bounded context.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
	defer cancel()
	resp, err := s.eval.Provision(ctx, req)
	if errors.Is(err, eval.ErrSeedFailed) {
		s.log.ErrorContext(r.Context(), "eval provisioning failed", "request_id", RequestID(r.Context()), "err", err)
		writeError(w, r, s.log, apperr.New(apperr.KindUnavailable, "SEED_FAILED", "Actor provisioning failed; no actors were created. Retry."))
		return
	}
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}
