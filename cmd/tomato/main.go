// Command tomato is the single binary for every runtime role (design §2):
//
//	tomato api              HTTP API
//	tomato worker           durable job worker (refunds, guarded timers; P1 dispatch)
//	tomato migrate          apply versioned SQL migrations and exit
//	tomato provision-admin  create/reset an admin (password from ADMIN_PASSWORD)
//	tomato healthcheck      probe the local API liveness endpoint (container use)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"tomatolive/internal/application/opscopilot"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"tomatolive/api"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/batching"
	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/eval"
	"tomatolive/internal/application/location"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/application/ratelimit"
	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/application/recovery"
	"tomatolive/internal/application/relay"
	"tomatolive/internal/application/support"
	appsurge "tomatolive/internal/application/surge"
	"tomatolive/internal/application/tracking"
	"tomatolive/internal/application/wake"
	"tomatolive/internal/config"
	"tomatolive/internal/domain/batch"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/surge"
	anthropicx "tomatolive/internal/infrastructure/anthropic"
	groqx "tomatolive/internal/infrastructure/groq"
	"tomatolive/internal/infrastructure/jobs"
	"tomatolive/internal/infrastructure/osrm"
	"tomatolive/internal/infrastructure/postgres"
	"tomatolive/internal/infrastructure/promquery"
	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/infrastructure/vroom"
	"tomatolive/internal/observability"
	httpapi "tomatolive/internal/transport/http"
	"tomatolive/internal/worker"
	"tomatolive/migrations"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: tomato <api|worker|migrate|provision-admin|healthcheck>")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "api":
		err = runAPI()
	case "worker":
		err = runWorker()
	case "migrate":
		err = runMigrate()
	case "provision-admin":
		err = runProvisionAdmin(os.Args[2:])
	case "healthcheck":
		err = runHealthcheck()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	_ = l.UnmarshalText([]byte(level))
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}

func runMigrate() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL: required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := postgres.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	applied, err := postgres.Migrate(ctx, pool, migrations.FS)
	if err != nil {
		return err
	}
	fmt.Printf("migrations applied: %v\n", applied)
	return nil
}

func runProvisionAdmin(args []string) error {
	username := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--username" && i+1 < len(args) {
			username = args[i+1]
			i++
		}
	}
	password := os.Getenv("ADMIN_PASSWORD")
	if username == "" || password == "" {
		return errors.New("usage: ADMIN_PASSWORD=... tomato provision-admin --username <name> (password is read from the environment, never argv)")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL: required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	svc := &auth.Service{Store: &postgres.ActorStore{Pool: pool}}
	id, err := svc.ProvisionAdmin(ctx, username, password)
	if err != nil {
		return err
	}
	fmt.Printf("admin provisioned: id=%s username=%s\n", id, username)
	return nil
}

func runHealthcheck() error {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/health/live")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("liveness status %d", resp.StatusCode)
	}
	return nil
}

// app holds the use cases built from validated config (composition root).
type app struct {
	orders   *orders.Service
	payments *payments.Service
	refunder *payments.Refunder
	location *location.Service
	dispatch *dispatch.Service
	locCache *redisx.Location
	wake     *wake.Service
	recovery *recovery.Service
	tracking *tracking.Service
	relay    *relay.Service
	support  *support.Service
	surge    *appsurge.Service // nil unless FEATURE_SURGE_HEATMAP
}

// services builds the use cases from validated config.
func services(cfg config.Config, pool *pgxpool.Pool, rdb *redis.Client, tokens *auth.Tokens, log *slog.Logger) app {
	var unpaid, unaccepted time.Duration
	if cfg.AutoCancelUnpaid {
		unpaid = cfg.AutoCancelUnpaidAfter
	}
	if cfg.AutoCancelUnaccepted {
		unaccepted = cfg.AutoCancelUnacceptedAfter
	}
	etaParams := eta.Params{PrepEstimate: cfg.PrepEstimate, DispatchAllowance: cfg.DispatchAllowance, PickupDwell: cfg.PickupDwell,
		DropoffDwell: cfg.DropoffDwell, PromiseBuffer: cfg.PromiseBuffer, RoadFactor: cfg.RoadFactor, SpeedMPS: cfg.CitySpeedMPS}
	orderSvc := &orders.Service{Store: &postgres.OrderStore{Pool: pool}, Log: log, Cfg: orders.Config{
		EvalMode: cfg.EvalMode, AutoCancelUnpaidAfter: unpaid, DispatchAvailable: true,
		ETA: etaParams,
	}}
	store := &postgres.PaymentStore{Pool: pool}
	paySvc := &payments.Service{Store: store, Log: log, Cfg: payments.Config{
		Secret: cfg.WebhookSecret, MaxAge: cfg.WebhookMaxAge, FutureSkew: cfg.WebhookFutureSk, AutoCancelUnacceptedAfter: unaccepted}}
	refunder := &payments.Refunder{Store: store, Provider: &postgres.MockProvider{Pool: pool}}
	loc := &redisx.Location{Client: rdb}
	wakeStore := &postgres.WakeStore{Pool: pool}
	locSvc := &location.Service{Cache: loc, Sessions: &postgres.SessionStore{Pool: pool}, Tokens: tokens, TokenTTL: cfg.JWTTTL,
		MaxAccuracyM: cfg.LocationMaxAccuracyM, Hints: wakeStore, Log: log}
	dispSvc := &dispatch.Service{Store: &postgres.DispatchStore{Pool: pool}, Locator: loc,
		RadiiKm: cfg.DispatchRadiiKm, OfferTTL: cfg.OfferTTL,
		Observe: func(outcome string, readyToOffer time.Duration) {
			observability.DispatchAttempt(outcome)
			if outcome == "reserved" {
				observability.ReadyToOffer(readyToOffer)
			}
		}}
	wakeSvc := &wake.Service{Store: wakeStore, Locator: loc, Log: log,
		RadiusKm: cfg.DispatchRadiiKm[len(cfg.DispatchRadiiKm)-1]}
	recSvc := &recovery.Service{Store: &postgres.RecoveryStore{Pool: pool}, Expirer: dispSvc, Log: log}
	trackSvc := &tracking.Service{Orders: orderSvc, Store: &postgres.TrackingStore{Pool: pool}, Presence: loc, ETA: etaParams,
		Log: log, RecordPredictions: cfg.ETAPredictions}
	if cfg.RoutingProvider == "osrm" {
		// Optional self-hosted OSRM; any failure falls back to the heuristic.
		trackSvc.Router = &osrm.Client{BaseURL: cfg.OSRMURL, Timeout: cfg.OSRMTimeout}
	}
	relaySvc := &relay.Service{Store: &postgres.OutboxStore{Pool: pool}, Publisher: &redisx.Publisher{Client: rdb}, Log: log}
	supSvc := &support.Service{Orders: orderSvc, Tracking: trackSvc, Store: &postgres.TrackingStore{Pool: pool},
		Timeout: cfg.SupportTimeout, ETA: etaParams, Log: log}
	if cfg.SupportProvider == "anthropic" {
		// Optional model routing; answers stay template-composed and fall back
		// deterministically on any provider failure.
		supSvc.Provider = anthropicx.New(anthropicx.Config{APIKey: string(cfg.AnthropicAPIKey), Model: cfg.SupportModel, Timeout: cfg.SupportTimeout})
	}
	if cfg.SupportProvider == "groq" {
		// Optional GroqCloud routing (AI-03) behind the same port: same tools,
		// templates and deterministic fallback. Fixed production host.
		supSvc.Provider = groqx.New(groqx.Config{APIKey: string(cfg.GroqAPIKey), Model: cfg.SupportModel, Timeout: cfg.SupportTimeout, Log: log})
	}
	var surgeSvc *appsurge.Service
	if cfg.FeatureSurgeHeatmap {
		// Optional H3 zone aggregation (P4-02); read-only over PostgreSQL.
		p := surge.DefaultParams()
		p.Resolution, p.Alpha = cfg.SurgeResolution, cfg.SurgeAlpha
		surgeSvc = &appsurge.Service{Store: &postgres.SurgeStore{Pool: pool}, Presence: loc,
			Snapshots: &redisx.SurgeSnapshots{Client: rdb}, Params: p, Interval: cfg.SurgeInterval,
			Observe: observeSurgeSnapshot,
			OnSkip:  func() { observability.SurgeAggregation("skipped_other_worker") }}
	}
	if cfg.FeatureSurge {
		// Optional surge-aware ordering (P4-03). Off = strict nearest.
		sp := surge.DefaultScoreParams()
		sp.WindowM, sp.AgeGuard = cfg.SurgeWindowM, cfg.SurgeAgeGuard
		dispSvc.Surge = &dispatch.SurgePolicy{Zones: surgeSvc, Workload: &postgres.DispatchStore{Pool: pool},
			Params: sp, Resolution: cfg.SurgeResolution, Observe: observability.DispatchSurgePolicy}
	}
	if cfg.FeatureBatching {
		// Optional route-aware batching (P5, ADR D38). Off = strict nearest
		// with the FIFO stop plan. Matrix: self-hosted OSRM Table when
		// configured, else the deterministic heuristic; engine: exact pure-Go
		// enumeration, or VROOM with exact as validator and fallback.
		bp := batch.DefaultParams()
		bp.MaxDetour, bp.DetourFraction = cfg.BatchingMaxDetour, cfg.BatchingDetourFrac
		planner := &batching.Policy{Params: bp, RoadFactor: cfg.RoadFactor, SpeedMPS: cfg.CitySpeedMPS,
			SolveTimeout: cfg.BatchingSolverTimeout, Observe: observability.BatchPlanner}
		if cfg.RoutingProvider == "osrm" {
			planner.Matrix = &osrm.Client{BaseURL: cfg.OSRMURL, Timeout: cfg.OSRMTimeout}
		}
		if cfg.BatchingEngine == "vroom" {
			planner.Engine = &vroom.Client{BaseURL: cfg.VROOMURL}
		}
		dispSvc.Batching = &dispatch.BatchPolicy{Reader: &postgres.DispatchStore{Pool: pool}, Planner: planner,
			WindowM: cfg.BatchingWindowM, AgeGuard: cfg.BatchingAgeGuard, CustomerWeight: cfg.BatchingCustomerW,
			PickupDwell: cfg.PickupDwell, DropoffDwell: cfg.DropoffDwell, Observe: observability.DispatchBatchPolicy}
	}
	return app{orders: orderSvc, payments: paySvc, refunder: refunder, location: locSvc, dispatch: dispSvc, locCache: loc,
		wake: wakeSvc, recovery: recSvc, tracking: trackSvc, relay: relaySvc, support: supSvc, surge: surgeSvc}
}

// observeSurgeSnapshot exports a saved surge snapshot as gauges.
func observeSurgeSnapshot(s appsurge.Snapshot) {
	observability.SurgeAggregation("ok")
	zones := make([]observability.SurgeZone, len(s.Zones))
	for i, z := range s.Zones {
		zones[i] = observability.SurgeZone{Cell: z.Cell, Smoothed: z.Smoothed, Level: z.Level, ZeroSupply: z.ZeroSupply}
	}
	observability.SetSurgeSnapshot(zones, s.DemandOrders, s.FreeSlots, observability.SurgeSkipped{
		Full: s.Skipped.Full, Unknown: s.Skipped.Unknown, Offline: s.Skipped.Offline, StalePosition: s.Skipped.StalePosition}, s.ComputedAt)
}

// surgeHeatmap adapts the surge service to the admin endpoint.
type surgeHeatmap struct {
	s          *appsurge.Service
	assignment bool
}

func (h surgeHeatmap) Heatmap(ctx context.Context, now time.Time) (appsurge.Heatmap, error) {
	return h.s.Heatmap(ctx, now, h.assignment)
}

// warnBonusFlags logs enabled optional features; with EVAL_MODE they are a
// deliberate bonus demonstration, never the evaluator baseline (A24).
func warnBonusFlags(log *slog.Logger, cfg config.Config) {
	if cfg.FeatureRateLimit {
		log.Info("FEATURE_RATE_LIMIT=true: actor/IP budgets enforced (redis_rate GCRA, bounded local fallback)")
	}
	if cfg.FeatureSurgeHeatmap {
		log.Info("FEATURE_SURGE_HEATMAP=true: H3 zone aggregation enabled", "resolution", cfg.SurgeResolution)
	}
	if cfg.FeatureSurge {
		log.Warn("FEATURE_SURGE=true: surge-aware candidate ordering replaces strict nearest within a bounded window")
		if cfg.EvalMode {
			log.Warn("FEATURE_SURGE with EVAL_MODE: bonus demonstration only; the evaluator baseline is FEATURE_SURGE=false")
		}
	}
}

func openDB(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	pending, err := postgres.PendingMigrations(ctx, pool, migrations.FS)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if len(pending) > 0 {
		pool.Close()
		return nil, fmt.Errorf("database schema is behind this binary (pending migrations %v); run `tomato migrate`", pending)
	}
	return pool, nil
}

// runWorker leases and runs durable jobs until SIGTERM, then stops leasing and
// drains in-flight jobs. Unacked jobs are recovered by lease expiry.
func runWorker() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	log := newLogger(cfg.LogLevel)
	log.Info("starting worker", "config", cfg.String(), "concurrency", cfg.WorkerConcurrency)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	rdb, err := redisx.New(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer rdb.Close()
	a := services(cfg, pool, rdb, nil, log)
	observability.Registry.MustRegister(&observability.PoolCollector{Pool: pool, Role: "worker"},
		&observability.DBCollector{Pool: pool, Timeout: 2 * time.Second})
	metricsDone := serveMetrics(ctx, cfg.MetricsAddr, log)
	defer func() { <-metricsDone }()
	warnBonusFlags(log, cfg)
	surgeDone := make(chan struct{})
	go func() {
		defer close(surgeDone)
		if a.surge == nil {
			return
		}
		a.surge.Run(ctx, func(err error) {
			observability.SurgeAggregation("error")
			log.Warn("surge aggregation failed", "err", err)
		})
	}()
	defer func() { <-surgeDone }()
	delayDone := make(chan struct{})
	go func() {
		defer close(delayDone)
		runDelayAggregation(ctx, a, pool, 30*time.Second, log)
	}()
	defer func() { <-delayDone }()
	w := &jobs.Worker{Queue: &jobs.Queue{Pool: pool}, Handlers: worker.Handlers(a.orders, a.refunder, a.dispatch),
		Concurrency: cfg.WorkerConcurrency, Poll: 200 * time.Millisecond, Lease: 30 * time.Second, Log: log}
	sweepDone, revokeDone, wakeDone, recDone := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		worker.RunRelay(ctx, a.relay, 100*time.Millisecond, log)
	}()
	go func() {
		defer close(wakeDone)
		worker.RunWaker(ctx, a.wake, 200*time.Millisecond, log)
	}()
	go func() {
		defer close(recDone)
		worker.RunReconciler(ctx, a.recovery, 10*time.Second, log)
	}()
	go func() {
		defer close(sweepDone)
		worker.RunSweeper(ctx, a.locCache, 5*time.Second, log)
	}()
	go func() {
		defer close(revokeDone)
		worker.RunRevoker(ctx, a.dispatch, 15*time.Second, cfg.OfflineRevokeGrace, log)
	}()
	err = w.Run(ctx)
	<-sweepDone
	<-revokeDone
	<-wakeDone
	<-recDone
	<-relayDone
	log.Info("worker stopped")
	return err
}

func runAPI() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	log := newLogger(cfg.LogLevel)
	log.Info("starting api", "config", cfg.String())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	rdb, err := redisx.New(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		// Not fatal: readiness reports Redis as unavailable and DB-backed
		// paths keep working (design §14).
		log.Warn("redis unavailable at startup", "err", err)
	}

	tokens, err := auth.NewTokens(cfg.JWTSigningKey, cfg.JWTIssuer, cfg.JWTAudience)
	if err != nil {
		return err
	}
	authSvc := &auth.Service{Tokens: tokens, Store: &postgres.ActorStore{Pool: pool}, TTL: cfg.JWTTTL}
	var evalSvc *eval.Service
	if cfg.EvalMode {
		evalSvc = &eval.Service{Store: &postgres.EvalStore{Pool: pool}, Presence: &redisx.Presence{Client: rdb},
			Tokens: tokens, TokenTTL: cfg.EvalTokenTTL, Log: log}
		log.Warn("EVAL_MODE=true: evaluator actor hook is enabled; use only in an isolated environment")
	}
	a := services(cfg, pool, rdb, tokens, log)
	observability.Registry.MustRegister(&observability.PoolCollector{Pool: pool, Role: "api"})
	metricsDone := serveMetrics(ctx, cfg.MetricsAddr, log)
	defer func() { <-metricsDone }()
	shutdownTracing, err := observability.SetupTracing(ctx, "tomato-api")
	if err != nil {
		return fmt.Errorf("tracing: %w", err)
	}
	defer func() {
		tctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdownTracing(tctx)
	}()
	warnBonusFlags(log, cfg)
	var limiter ratelimit.Limiter
	if cfg.FeatureRateLimit {
		rl := redisx.NewRateLimiter(rdb, cfg.RateLimitFallbackKeys)
		rl.Timeout = cfg.RateLimitRedisTimeout
		limiter = rl
		sweepDone := make(chan struct{})
		go func() {
			defer close(sweepDone)
			rl.RunSweeper(ctx, time.Minute)
		}()
		defer func() { <-sweepDone }()
	}
	var surgeReader httpapi.SurgeReader
	if a.surge != nil {
		surgeReader = surgeHeatmap{s: a.surge, assignment: cfg.FeatureSurge}
	}
	hub := &redisx.Hub{Client: rdb}
	hubDone := make(chan struct{})
	go func() {
		defer close(hubDone)
		hub.Run(ctx)
	}()
	defer func() { <-hubDone }()
	reads, prom := newReads(cfg, pool, a, log), newProm(cfg)
	var copilot httpapi.CopilotAsker
	if cfg.FeatureOpsCopilot && cfg.EvalMode {
		log.Warn("FEATURE_OPS_COPILOT ignored: the operations copilot is never enabled in EVAL_MODE")
	} else if cfg.FeatureOpsCopilot {
		// Optional admin operations copilot (COPILOT-04): existing read
		// models only; the same provider and deterministic fallback as support.
		cs := &opscopilot.Service{Overview: reads, Process: copilotProcess, Provider: a.support.Provider, Timeout: cfg.SupportTimeout, Log: log}
		if surgeReader != nil {
			cs.Surge = surgeReader
		}
		if prom != nil {
			cs.Prom = copilotProm{prom}
		}
		copilot = cs
	}
	handler, apiSrv := httpapi.New(httpapi.Deps{
		Tracking: a.tracking, Bus: hub, Support: supportAdapter{a.support},
		Log: log, Auth: authSvc, Eval: evalSvc, EvalMode: cfg.EvalMode, DemoPayments: cfg.DemoPayments,
		Orders: a.orders, Payments: a.payments, Location: a.location, Dispatch: a.dispatch, CORSOrigins: cfg.CORSAllowedOrigins,
		Postgres:       httpapi.PingFunc(pool.Ping),
		Redis:          httpapi.PingFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() }),
		OpenAPI:        api.OpenAPI,
		MaxBodyBytes:   cfg.MaxBodyBytes,
		RequestTimeout: cfg.RequestTimeout,
		RateLimiter:    limiter,
		RateBudgets:    cfg.RateBudgets,
		Surge:          surgeReader,
		Reads:          reads,
		Prom:           prom,
		Copilot:        copilot,
	})
	if observability.TracingEnabled() {
		handler = observability.TraceHTTP(handler)
		log.Info("tracing enabled (OTLP/HTTP)")
	}
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	srv.RegisterOnShutdown(apiSrv.CloseStreams)
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
		close(errc)
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutdown signal received; draining", "timeout", cfg.ShutdownTimeout.String())
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	log.Info("shutdown complete")
	return nil
}

// newReads builds the role-scoped read APIs (frontend F2-02, ADR D40).
func newReads(cfg config.Config, pool *pgxpool.Pool, a app, log *slog.Logger) *readmodel.Service {
	r := &readmodel.Service{Store: &postgres.ReadStore{Pool: pool}, Presence: a.locCache, Log: log,
		// Page cursors are signed with a key derived one-way from the JWT
		// signing key (ADR D42); no new secret, nothing reversible.
		CursorKey: readmodel.DeriveCursorKey(cfg.JWTSigningKey),
		Delay:     delayAdapter{a: a, pool: pool},
		// Read-only startup configuration shown to operators: flag values
		// only, never secrets or URLs. There is no runtime toggle API.
		Features: map[string]any{
			"eval_mode":             cfg.EvalMode,
			"feature_rate_limit":    cfg.FeatureRateLimit,
			"feature_surge":         cfg.FeatureSurge,
			"feature_surge_heatmap": cfg.FeatureSurgeHeatmap,
			"feature_batching":      cfg.FeatureBatching,
			"batching_engine":       cfg.BatchingEngine,
			"routing_provider":      cfg.RoutingProvider,
			"support_provider":      cfg.SupportProvider,
			"prometheus_configured": cfg.PrometheusURL != "",
		}}
	if cfg.RoutingProvider == "osrm" {
		r.Router = &osrm.Client{BaseURL: cfg.OSRMURL, Timeout: cfg.OSRMTimeout}
	}
	return r
}

// copilotProcess and copilotProm adapt the observability views to the
// copilot's own types (the application layer does not import observability).
func copilotProcess() (opscopilot.ProcessCounters, error) {
	s, err := observability.Summary()
	return opscopilot.ProcessCounters{ReadAt: s.ReadAt, HTTPByClass: s.HTTPByClass,
		SupportFallbacks: copilotCounts(s.SupportFallbacks), PaymentWebhooks: copilotCounts(s.PaymentWebhooks)}, err
}

func copilotCounts(in []observability.LabelCount) []opscopilot.LabelCount {
	out := make([]opscopilot.LabelCount, 0, len(in))
	for _, c := range in {
		out = append(out, opscopilot.LabelCount{Labels: c.Labels, Value: c.Value})
	}
	return out
}

type copilotProm struct{ q httpapi.MetricsQuerier }

func (c copilotProm) Snapshot(ctx context.Context) opscopilot.PromSnapshot {
	s := c.q.Snapshot(ctx)
	out := opscopilot.PromSnapshot{Configured: s.Configured, Reachable: s.Reachable, ReadAt: s.ReadAt, Series: make([]opscopilot.PromSeries, 0, len(s.Series))}
	for _, x := range s.Series {
		out.Series = append(out.Series, opscopilot.PromSeries{Query: x.Query, Labels: x.Labels, Value: x.Value})
	}
	return out
}

func newProm(cfg config.Config) httpapi.MetricsQuerier {
	if cfg.PrometheusURL == "" {
		return nil
	}
	return &promquery.Client{BaseURL: cfg.PrometheusURL}
}

// delayAdapter runs the recorded-evidence delay classifier on demand for the
// admin overview, exactly as runDelayAggregation does: no prediction rows
// are written and the model provider is never called.
type delayAdapter struct {
	a    app
	pool *pgxpool.Pool
}

func (d delayAdapter) Summary(ctx context.Context, limit int) (readmodel.DelayView, error) {
	trk := *d.a.tracking
	trk.RecordPredictions = false
	sup := *d.a.support
	sup.Tracking = &trk
	sup.Provider = nil
	sum, err := sup.DelaySummary(ctx, &postgres.TrackingStore{Pool: d.pool}, limit)
	if err != nil {
		return readmodel.DelayView{}, err
	}
	v := readmodel.DelayView{AsOf: sum.AsOf, Classified: sum.Orders, Failed: sum.Failed, Truncated: sum.Truncated,
		Limit: sum.Limit, ByAssess: sum.ByAssess, Counts: make([]readmodel.DelayCount, 0, len(sum.Counts))}
	for _, c := range sum.Counts {
		v.Counts = append(v.Counts, readmodel.DelayCount{Reason: c.Reason, Assessment: c.Assessment, Orders: c.Orders})
	}
	return v, nil
}

// supportAdapter maps the transport request to the support use case.
type supportAdapter struct{ s *support.Service }

func (a supportAdapter) Ask(ctx context.Context, p orders.Principal, r httpapi.SupportRequest) (any, error) {
	return a.s.Ask(ctx, p, support.Request{OrderID: r.OrderID, Question: r.Question})
}

// serveMetrics runs the internal Prometheus listener until ctx ends. It is a
// separate server from the public API so /metrics is never internet-facing;
// "off" disables it. The returned channel closes after shutdown.
func serveMetrics(ctx context.Context, addr string, log *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	if addr == "" || addr == "off" {
		close(done)
		return done
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", observability.Handler())
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second}
	go func() {
		defer close(done)
		go func() {
			<-ctx.Done()
			sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(sctx)
		}()
		log.Info("metrics listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Warn("metrics listener failed", "err", err)
		}
	}()
	return done
}

// runDelayAggregation periodically classifies active orders from recorded
// delay evidence (the support classifier) and exports the counts as gauges.
// Predictions are not recorded by these reads.
func runDelayAggregation(ctx context.Context, a app, pool *pgxpool.Pool, every time.Duration, log *slog.Logger) {
	trk := *a.tracking
	trk.RecordPredictions = false
	sup := *a.support
	sup.Tracking = &trk
	sup.Provider = nil
	lister := &postgres.TrackingStore{Pool: pool}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		actx, cancel := context.WithTimeout(ctx, every)
		sum, err := sup.DelaySummary(actx, lister, 1000)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("delay aggregation failed", "err", err)
			}
			continue
		}
		counts := make([]observability.DelayCount, 0, len(sum.Counts))
		for _, c := range sum.Counts {
			counts = append(counts, observability.DelayCount{Reason: c.Reason, Assessment: c.Assessment, Orders: c.Orders})
		}
		observability.SetDelayAggregation(counts, sum.AsOf)
		if sum.Truncated || sum.Failed > 0 {
			log.Info("delay aggregation partial", "classified", sum.Orders, "failed", sum.Failed, "truncated", sum.Truncated)
		}
	}
}
