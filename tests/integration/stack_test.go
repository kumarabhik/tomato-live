//go:build integration

// Package integration exercises the HTTP stack wired to real PostgreSQL and
// Redis, the same way cmd/tomato composes it.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"tomatolive/api"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/eval"
	"tomatolive/internal/application/location"
	"tomatolive/internal/application/opscopilot"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/application/ratelimit"
	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/application/recovery"
	"tomatolive/internal/application/relay"
	"tomatolive/internal/application/support"
	"tomatolive/internal/application/tracking"
	"tomatolive/internal/application/wake"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/infrastructure/jobs"
	"tomatolive/internal/infrastructure/postgres"
	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/observability"
	"tomatolive/internal/testutil"
	httpapi "tomatolive/internal/transport/http"
	"tomatolive/internal/worker"
)

var jwtKey = []byte("integration-test-jwt-key-0123456789abcdef")

// webhookSecret is a test-only secret (the eval secret is reserved for the
// isolated eval deployment).
var webhookSecret = []byte("integration-test-webhook-secret")

// testETA uses the deployed design defaults (no shortened timings).
var testETA = eta.Params{PrepEstimate: 900 * time.Second, DispatchAllowance: 120 * time.Second, PickupDwell: 60 * time.Second,
	DropoffDwell: 60 * time.Second, PromiseBuffer: 300 * time.Second, RoadFactor: 1.3, SpeedMPS: 5}

// testTrack shortens stream timers IN-PROCESS so SSE lifecycle tests run in
// seconds. They are not deployable settings (TrackConfig is not read from the
// environment; production uses the defaults: 15 s heartbeat, 5 s reconcile).
var testTrack = httpapi.TrackConfig{Heartbeat: 300 * time.Millisecond, Reconcile: 400 * time.Millisecond,
	MinLiveInterval: 50 * time.Millisecond, WriteTimeout: 2 * time.Second}

type stack struct {
	srv    *httptest.Server
	pool   *pgxpool.Pool
	rdb    *redis.Client
	tokens *auth.Tokens
	auth   *auth.Service

	orders   *orders.Service
	payments *payments.Service
	refunder *payments.Refunder
	queue    *jobs.Queue
	worker   *jobs.Worker
	dispatch *dispatch.Service
	location *location.Service
	loc      *redisx.Location
	dstore   *postgres.DispatchStore
	wake     *wake.Service
	wstore   *postgres.WakeStore
	recovery *recovery.Service
	tracking *tracking.Service
	tstore   *postgres.TrackingStore
	hub      *redisx.Hub
	relay    *relay.Service
	support  *support.Service
	reads    *readmodel.Service
	copilot  *opscopilot.Service
	api      *httpapi.Server
}

type stackOpts struct {
	evalMode bool
	// demoPayments registers the owner-only mock payment route (ADR D43);
	// the server honours it only together with evalMode.
	demoPayments bool
	presence     eval.Presence // override (failure injection); default real Redis
	// Auto-cancel delays; zero disables the policy (eval default).
	autoCancelUnpaid, autoCancelUnaccepted time.Duration
	provider                               payments.Provider // override (failure injection)
	cors                                   []string
	// offerTTL shortens the offer lifetime IN-PROCESS for expiry tests only.
	// Deployed configuration always uses the 30s contract (config rejects
	// anything else). Zero keeps 30s.
	offerTTL time.Duration
	// rdb overrides the Redis client (e.g. a dedicated DB for flush tests).
	rdb *redis.Client
	// track overrides stream bounds (zero fields use testTrack's values).
	track *httpapi.TrackConfig
	// router is an optional routing provider for ETA (e.g. real OSRM).
	router tracking.Router
	// supportProvider is an optional model provider (fake endpoint only).
	supportProvider support.Provider
	// supportTimeout overrides the support provider budget (default 5s; the
	// deployed default SUPPORT_TIMEOUT_MS is 8s).
	supportTimeout time.Duration
	// noHub leaves the Pub/Sub hub stopped (Redis-outage tests).
	noHub bool
	// limiter enables FEATURE_RATE_LIMIT behaviour with budgets (default
	// budgets when nil). nil limiter = flag off, as deployed by default.
	limiter ratelimit.Limiter
	budgets map[ratelimit.Category]ratelimit.Budget
	// surge enables the optional surge-aware dispatch ordering (P4-03).
	surge *dispatch.SurgePolicy
	// copilot wires the optional operations copilot (COPILOT-04) exactly as
	// cmd/tomato does with FEATURE_OPS_COPILOT=true; the server still
	// refuses it in eval mode.
	copilot bool
}

func newStack(t testing.TB, o stackOpts) *stack {
	t.Helper()
	pool, _ := testutil.FreshDB(t)
	rdb := o.rdb
	if rdb == nil {
		rdb = testutil.Redis(t)
	}
	tokens, err := auth.NewTokens(jwtKey, "tomato-live", "tomato-live-api")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	authSvc := &auth.Service{Tokens: tokens, Store: &postgres.ActorStore{Pool: pool}, TTL: time.Hour}
	var es *eval.Service
	if o.evalMode {
		pres := o.presence
		if pres == nil {
			pres = &redisx.Presence{Client: rdb}
		}
		es = &eval.Service{Store: &postgres.EvalStore{Pool: pool}, Presence: pres, Tokens: tokens, TokenTTL: time.Hour, Log: log}
	}
	orderSvc := &orders.Service{Store: &postgres.OrderStore{Pool: pool}, Log: log,
		Cfg: orders.Config{EvalMode: o.evalMode, ETA: testETA, AutoCancelUnpaidAfter: o.autoCancelUnpaid, DispatchAvailable: true}}
	payStore := &postgres.PaymentStore{Pool: pool}
	paySvc := &payments.Service{Store: payStore, Log: log, Cfg: payments.Config{Secret: webhookSecret,
		MaxAge: 300 * time.Second, FutureSkew: 30 * time.Second, AutoCancelUnacceptedAfter: o.autoCancelUnaccepted}}
	prov := o.provider
	if prov == nil {
		prov = &postgres.MockProvider{Pool: pool}
	}
	refunder := &payments.Refunder{Store: payStore, Provider: prov}
	queue := &jobs.Queue{Pool: pool}
	loc := &redisx.Location{Client: rdb}
	wstore := &postgres.WakeStore{Pool: pool}
	locSvc := &location.Service{Cache: loc, Sessions: &postgres.SessionStore{Pool: pool}, Tokens: tokens, TokenTTL: time.Hour,
		Hints: wstore, Log: log}
	dstore := &postgres.DispatchStore{Pool: pool}
	dispSvc := &dispatch.Service{Store: dstore, Locator: loc, OfferTTL: o.offerTTL, Surge: o.surge}
	wakeSvc := &wake.Service{Store: wstore, Locator: loc, Log: log}
	recSvc := &recovery.Service{Store: &postgres.RecoveryStore{Pool: pool}, Expirer: dispSvc, Log: log}
	wk := &jobs.Worker{Queue: queue, Handlers: worker.Handlers(orderSvc, refunder, dispSvc), Concurrency: 4, Lease: 30 * time.Second, Log: log,
		Backoff: func(int) time.Duration { return 0 }}
	tstore := &postgres.TrackingStore{Pool: pool}
	trackSvc := &tracking.Service{Orders: orderSvc, Store: tstore, Presence: loc, Router: o.router, ETA: testETA, Log: log, RecordPredictions: true}
	supTimeout := o.supportTimeout
	if supTimeout == 0 {
		supTimeout = 5 * time.Second
	}
	supSvc := &support.Service{Orders: orderSvc, Tracking: trackSvc, Store: tstore, Provider: o.supportProvider, Timeout: supTimeout,
		ETA: testETA, Log: log}
	hub := &redisx.Hub{Client: rdb}
	if !o.noHub {
		hctx, hcancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); hub.Run(hctx) }()
		t.Cleanup(func() { hcancel(); <-done })
	}
	relaySvc := &relay.Service{Store: &postgres.OutboxStore{Pool: pool}, Publisher: &redisx.Publisher{Client: rdb}, Log: log}
	// Read APIs (F2-02) wired exactly as cmd/tomato does; geometry only when
	// the optional router is a real OSRM client.
	readSvc := &readmodel.Service{Store: &postgres.ReadStore{Pool: pool}, Presence: loc, Log: log,
		Delay: delaySummaries{sup: supSvc, trk: trackSvc, store: tstore}, Features: map[string]any{"eval_mode": o.evalMode}}
	if g, ok := o.router.(readmodel.Router); ok {
		readSvc.Router = g
	}
	var cop httpapi.CopilotAsker
	var copSvc *opscopilot.Service
	if o.copilot {
		copSvc = &opscopilot.Service{Overview: readSvc, Process: observability.Summary, Provider: o.supportProvider, Timeout: supTimeout, Log: log}
		cop = copSvc
	}
	tc := testTrack
	if o.track != nil {
		tc = *o.track
	}
	h, apiSrv := httpapi.New(httpapi.Deps{
		Tracking: trackSvc, Bus: hub, Track: tc, Support: supportAdapter{supSvc},
		Log: log, Auth: authSvc, Eval: es, EvalMode: o.evalMode, DemoPayments: o.demoPayments,
		Orders: orderSvc, Payments: paySvc, Location: locSvc, Dispatch: dispSvc, CORSOrigins: o.cors,
		Postgres:       httpapi.PingFunc(pool.Ping),
		Redis:          httpapi.PingFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() }),
		OpenAPI:        api.OpenAPI,
		MaxBodyBytes:   1 << 20,
		RequestTimeout: 30 * time.Second,
		RateLimiter:    o.limiter,
		RateBudgets:    budgetsOr(o.budgets),
		Reads:          readSvc,
		Copilot:        cop,
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &stack{srv: srv, pool: pool, rdb: rdb, tokens: tokens, auth: authSvc,
		orders: orderSvc, payments: paySvc, refunder: refunder, queue: queue, worker: wk,
		dispatch: dispSvc, location: locSvc, loc: loc, dstore: dstore, wake: wakeSvc, wstore: wstore, recovery: recSvc,
		tracking: trackSvc, tstore: tstore, hub: hub, relay: relaySvc, support: supSvc, reads: readSvc, copilot: copSvc, api: apiSrv}
}

func budgetsOr(b map[ratelimit.Category]ratelimit.Budget) map[ratelimit.Category]ratelimit.Budget {
	if b != nil {
		return b
	}
	return ratelimit.DefaultBudgets()
}

// delaySummaries mirrors cmd/tomato's delayAdapter (no predictions, no
// model provider).
type delaySummaries struct {
	sup   *support.Service
	trk   *tracking.Service
	store *postgres.TrackingStore
}

func (d delaySummaries) Summary(ctx context.Context, limit int) (readmodel.DelayView, error) {
	trk := *d.trk
	trk.RecordPredictions = false
	sup := *d.sup
	sup.Tracking = &trk
	sup.Provider = nil
	sum, err := sup.DelaySummary(ctx, d.store, limit)
	if err != nil {
		return readmodel.DelayView{}, err
	}
	v := readmodel.DelayView{AsOf: sum.AsOf, Classified: sum.Orders, Failed: sum.Failed, Truncated: sum.Truncated,
		Limit: sum.Limit, ByAssess: sum.ByAssess}
	for _, c := range sum.Counts {
		v.Counts = append(v.Counts, readmodel.DelayCount{Reason: c.Reason, Assessment: c.Assessment, Orders: c.Orders})
	}
	return v, nil
}

// supportAdapter mirrors cmd/tomato's adapter.
type supportAdapter struct{ s *support.Service }

func (a supportAdapter) Ask(ctx context.Context, p orders.Principal, r httpapi.SupportRequest) (any, error) {
	return a.s.Ask(ctx, p, support.Request{OrderID: r.OrderID, Question: r.Question})
}

// relayAll drains the outbox once (publishes every due row).
func (s *stack) relayAll(t testing.TB) int {
	t.Helper()
	total := 0
	for {
		n, err := s.relay.RunOnce(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		total += n
		if n == 0 {
			return total
		}
	}
}

// drainDueOnce runs the worker until every job that was due when it started
// has been attempted at least once (deferred jobs get a later run_at and no
// longer count). Unlike drainJobs it terminates deterministically on a
// backlog that keeps re-deferring (0.5–2 s no-candidate retries), whatever
// the machine speed.
func (s *stack) drainDueOnce(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	var t0 time.Time
	if err := s.pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&t0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		var left int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM dispatch_jobs WHERE state IN ('QUEUED','RUNNING') AND run_at <= $1`, t0).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left == 0 {
			return
		}
		if _, err := s.worker.RunOnce(ctx); err != nil {
			t.Fatalf("worker: %v", err)
		}
	}
	t.Fatal("due jobs were not all attempted in 1000 rounds")
}

// drainWakes runs the wake consumer until no due wake event remains (bounded).
func (s *stack) drainWakes(t testing.TB) int {
	t.Helper()
	total := 0
	for i := 0; i < 50; i++ {
		n, err := s.wake.RunOnce(context.Background())
		if err != nil {
			t.Fatalf("wake: %v", err)
		}
		if n == 0 {
			return total
		}
		total += n
	}
	t.Fatal("wake consumer did not settle")
	return total
}

// drainJobs runs the worker until no due job remains (bounded).
func (s *stack) drainJobs(t *testing.T) int {
	t.Helper()
	total := 0
	for i := 0; i < 50; i++ {
		n, err := s.worker.RunOnce(context.Background())
		if err != nil {
			t.Fatalf("worker: %v", err)
		}
		if n == 0 {
			return total
		}
		total += n
	}
	t.Fatal("jobs did not drain in 50 rounds")
	return total
}

type resp struct {
	status int
	body   []byte
	header http.Header
}

func (s *stack) call(t *testing.T, method, path, token string, body any) resp {
	t.Helper()
	return s.callH(t, method, path, token, body, nil)
}

// callH is call with extra request headers.
func (s *stack) callH(t *testing.T, method, path, token string, body any, hdr map[string]string) resp {
	t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = bytes.NewReader([]byte(b))
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, s.srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, body: b, header: res.Header}
}

func errCode(t *testing.T, r resp) string {
	t.Helper()
	var e httpapi.ErrorBody
	if err := json.Unmarshal(r.body, &e); err != nil || e.Error.RequestID == "" {
		t.Fatalf("not an error envelope (%d): %s", r.status, r.body)
	}
	return e.Error.Code
}

func expect(t *testing.T, r resp, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("want %d got %d: %s", status, r.status, r.body)
	}
	if code != "" {
		if got := errCode(t, r); got != code {
			t.Fatalf("want code %s got %s", code, got)
		}
	}
}
