// Package config loads and validates process configuration from the
// environment. Validation happens once at startup; a process with invalid
// configuration refuses to start.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"tomatolive/internal/application/ratelimit"
	"tomatolive/internal/domain/surge"
)

// EvalWebhookSecret is the evaluator's documented test secret. It is only
// permitted when EVAL_MODE=true.
const EvalWebhookSecret = "whsec_aiopen_r2_test"

// Default support models per provider (SUPPORT_MODEL overrides).
const (
	DefaultAnthropicModel = "claude-opus-5-5"
	DefaultGroqModel      = "openai/gpt-oss-120b" // D49: the live-verified model; 20b fails the respond turn provider-side
)

// validGroqModel accepts a GroqCloud model id: 1..128 characters of
// [A-Za-z0-9._/-], and not a Claude model id left over from another provider.
func validGroqModel(m string) bool {
	if m == "" || len(m) > 128 || strings.HasPrefix(strings.ToLower(m), "claude") {
		return false
	}
	for _, r := range m {
		ok := r == '.' || r == '_' || r == '/' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// Config holds validated runtime settings. Secret fields are never printed by
// String().
type Config struct {
	HTTPAddr string
	// MetricsAddr is the internal Prometheus listener ("off" disables it).
	// It is never the public port and is not published by compose.
	MetricsAddr string
	DatabaseURL string
	RedisURL    string
	LogLevel    string

	JWTSigningKey   []byte
	JWTIssuer       string
	JWTAudience     string
	JWTTTL          time.Duration
	EvalTokenTTL    time.Duration
	WebhookSecret   []byte
	WebhookMaxAge   time.Duration
	WebhookFutureSk time.Duration

	EvalMode bool
	// DemoPayments registers POST /api/demo/orders/{id}/pay (frontend F3-07,
	// ADR D43): an owner-only, server-signed MOCK payment for the public
	// demo. Allowed only with EVAL_MODE=true; default off.
	DemoPayments bool

	OfferTTL             time.Duration
	RiderOffline         time.Duration
	OfflineRevokeGrace   time.Duration
	AutoCancelUnpaid     bool
	AutoCancelUnaccepted bool
	// Delays for the guarded auto-cancel timers (design §4: 15 min unpaid,
	// 10 min paid-unaccepted from paid_at).
	AutoCancelUnpaidAfter     time.Duration
	AutoCancelUnacceptedAfter time.Duration

	// LocationMaxAccuracyM: fixes reporting a worse horizontal accuracy are
	// heartbeat-only. -1 disables the filter ("off"). Pings without an
	// accuracy field are always trusted (evaluator lat/lng pings).
	LocationMaxAccuracyM float64

	// DispatchRadiiKm is the ascending nearest-rider search ladder.
	DispatchRadiiKm []float64

	// CORSAllowedOrigins is an exact-match allowlist; empty disables CORS.
	CORSAllowedOrigins []string
	WorkerConcurrency  int

	PrepEstimate      time.Duration
	DispatchAllowance time.Duration
	PickupDwell       time.Duration
	DropoffDwell      time.Duration
	// Live tracking / ETA (P2-02). RoutingProvider "none" keeps the
	// deterministic heuristic only; "osrm" adds a SELF-HOSTED OSRM engine.
	RoutingProvider string
	OSRMURL         string
	// PrometheusURL is the optional PRIVATE Prometheus server queried by the
	// admin metrics view with fixed queries only (frontend F2-10). Empty:
	// the view reports Prometheus as not configured.
	PrometheusURL  string
	OSRMTimeout    time.Duration
	ETAPredictions bool
	// Support (P2-07). SupportProvider "none" = deterministic grounded
	// answers only; "anthropic" or "groq" (GroqCloud, AI-02) adds model tool
	// orchestration over the same read-only tools. SupportTimeout is the one
	// overall deadline for a provider call, across every tool round.
	SupportProvider string
	AnthropicAPIKey []byte // secret: never logged
	GroqAPIKey      []byte // secret: never logged (SUPPORT_PROVIDER=groq)
	SupportModel    string
	SupportTimeout  time.Duration
	PromiseBuffer   time.Duration
	RoadFactor      float64
	CitySpeedMPS    float64

	MaxBodyBytes    int64
	RequestTimeout  time.Duration
	ShutdownTimeout time.Duration

	// Optional bonuses (P4), all default off; off wires nothing.
	// FeatureRateLimit: actor/IP budgets via redis_rate GCRA (P4-01).
	FeatureRateLimit      bool
	RateBudgets           map[ratelimit.Category]ratelimit.Budget
	RateLimitFallbackKeys int
	RateLimitRedisTimeout time.Duration
	// FeatureSurge: surge-aware candidate ordering (P4-03); requires the
	// heatmap. FeatureSurgeHeatmap: H3 zone aggregation + admin view (P4-02).
	FeatureSurge        bool
	FeatureSurgeHeatmap bool
	// FeatureOpsCopilot enables the admin operations copilot (COPILOT-04);
	// ignored in EVAL_MODE.
	FeatureOpsCopilot bool
	SurgeResolution   int
	SurgeInterval     time.Duration
	SurgeAlpha        float64
	SurgeWindowM      float64
	SurgeAgeGuard     time.Duration

	// Optional route-aware batching (P5, ADR D38), default off; off wires
	// nothing. BatchingEngine "exact" (pure Go enumeration) or "vroom" (a
	// self-hosted VROOM via vroom-express; any failure falls back to exact).
	FeatureBatching       bool
	BatchingEngine        string
	VROOMURL              string
	BatchingSolverTimeout time.Duration
	BatchingMaxDetour     time.Duration
	BatchingDetourFrac    float64
	BatchingWindowM       float64
	BatchingAgeGuard      time.Duration
	BatchingCustomerW     float64
}

// Load reads configuration from the process environment.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads configuration using getenv, which makes validation testable.
func LoadFrom(getenv func(string) string) (Config, error) {
	var errs []error
	get := func(k, def string) string {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
		return def
	}
	boolVar := func(k string, def bool) bool {
		v := get(k, strconv.FormatBool(def))
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid boolean", k))
		}
		return b
	}
	secs := func(k string, def int, min int) time.Duration {
		v := get(k, strconv.Itoa(def))
		n, err := strconv.Atoi(v)
		if err != nil || n < min {
			errs = append(errs, fmt.Errorf("%s: must be an integer >= %d", k, min))
		}
		return time.Duration(n) * time.Second
	}
	floatVar := func(k string, def float64) float64 {
		v := get(k, strconv.FormatFloat(def, 'f', -1, 64))
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f <= 0 {
			errs = append(errs, fmt.Errorf("%s: must be a positive number", k))
		}
		return f
	}

	c := Config{
		HTTPAddr:    get("HTTP_ADDR", ":8080"),
		MetricsAddr: get("METRICS_ADDR", ":9090"),
		DatabaseURL: get("DATABASE_URL", ""),
		RedisURL:    get("REDIS_URL", ""),
		LogLevel:    strings.ToLower(get("LOG_LEVEL", "info")),
		JWTIssuer:   get("JWT_ISSUER", "tomato-live"),
		JWTAudience: get("JWT_AUDIENCE", "tomato-live-api"),
	}
	c.JWTSigningKey = []byte(getenv("JWT_SIGNING_KEY"))
	c.WebhookSecret = []byte(getenv("PAYMENT_WEBHOOK_SECRET"))
	c.EvalMode = boolVar("EVAL_MODE", false)
	c.DemoPayments = boolVar("DEMO_PAYMENTS", false)
	c.JWTTTL = secs("JWT_TTL_SECONDS", 3600, 60)
	c.EvalTokenTTL = secs("EVAL_TOKEN_TTL_SECONDS", 86400, 60)
	c.WebhookMaxAge = secs("WEBHOOK_MAX_AGE_SECONDS", 300, 1)
	c.WebhookFutureSk = secs("WEBHOOK_FUTURE_SKEW_SECONDS", 30, 0)
	c.OfferTTL = secs("OFFER_TTL_SECONDS", 30, 1)
	c.RiderOffline = secs("RIDER_OFFLINE_SECONDS", 60, 1)
	// The 30s offer and 60s offline timings are contract values (brief,
	// design §1). Shortened test timings exist only in-process in tests and
	// can never be deployed through configuration.
	if c.OfferTTL != 30*time.Second {
		errs = append(errs, errors.New("OFFER_TTL_SECONDS: the contract value is 30"))
	}
	if c.RiderOffline != 60*time.Second {
		errs = append(errs, errors.New("RIDER_OFFLINE_SECONDS: the contract value is 60"))
	}
	c.OfflineRevokeGrace = secs("OFFLINE_REVOKE_GRACE_SECONDS", 600, 1)
	// Auto-cancel policies default off in eval and on in normal mode.
	c.AutoCancelUnpaid = boolVar("AUTO_CANCEL_UNPAID", !c.EvalMode)
	c.AutoCancelUnaccepted = boolVar("AUTO_CANCEL_UNACCEPTED", !c.EvalMode)
	c.AutoCancelUnpaidAfter = secs("AUTO_CANCEL_UNPAID_SECONDS", 900, 1)
	c.AutoCancelUnacceptedAfter = secs("AUTO_CANCEL_UNACCEPTED_SECONDS", 600, 1)
	for _, o := range strings.Split(getenv("CORS_ALLOWED_ORIGINS"), ",") {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		if o == "*" || strings.Contains(o, "*") {
			errs = append(errs, errors.New("CORS_ALLOWED_ORIGINS: wildcards are not allowed; list exact origins"))
			continue
		}
		u, err := url.Parse(o)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
			errs = append(errs, fmt.Errorf("CORS_ALLOWED_ORIGINS: %q is not an origin (scheme://host[:port])", o))
			continue
		}
		c.CORSAllowedOrigins = append(c.CORSAllowedOrigins, u.Scheme+"://"+u.Host)
	}
	wc, err := strconv.Atoi(get("WORKER_CONCURRENCY", "8"))
	if err != nil || wc < 1 || wc > 64 {
		errs = append(errs, errors.New("WORKER_CONCURRENCY: integer 1..64"))
	}
	c.WorkerConcurrency = wc
	prev := 0.0
	for _, f := range strings.Split(get("DISPATCH_RADII_KM", "2,5,10"), ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
		if err != nil || v <= prev || v > 20000 {
			errs = append(errs, errors.New("DISPATCH_RADII_KM: strictly ascending positive km values, e.g. 2,5,10"))
			break
		}
		c.DispatchRadiiKm, prev = append(c.DispatchRadiiKm, v), v
	}
	if v := get("LOCATION_MAX_ACCURACY_M", "100"); strings.EqualFold(v, "off") {
		c.LocationMaxAccuracyM = -1
	} else if f, err := strconv.ParseFloat(v, 64); err != nil || f <= 0 || f > 100000 {
		errs = append(errs, errors.New("LOCATION_MAX_ACCURACY_M: metres in (0, 100000], or off"))
	} else {
		c.LocationMaxAccuracyM = f
	}
	c.PrepEstimate = secs("PREP_ESTIMATE_SECONDS", 900, 1)
	c.DispatchAllowance = secs("DISPATCH_ALLOWANCE_SECONDS", 120, 0)
	c.PickupDwell = secs("PICKUP_DWELL_SECONDS", 60, 0)
	c.DropoffDwell = secs("DROPOFF_DWELL_SECONDS", 60, 0)
	c.PromiseBuffer = secs("PROMISE_BUFFER_SECONDS", 300, 0)
	c.RoadFactor = floatVar("ROAD_FACTOR", 1.3)
	c.CitySpeedMPS = floatVar("CITY_SPEED_MPS", 5)
	c.RequestTimeout = secs("REQUEST_TIMEOUT_SECONDS", 15, 1)
	c.RoutingProvider = strings.ToLower(get("ROUTING_PROVIDER", "none"))
	c.OSRMURL = strings.TrimSpace(get("OSRM_URL", ""))
	switch c.RoutingProvider {
	case "none":
	case "osrm":
		u, err := url.Parse(c.OSRMURL)
		switch {
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			errs = append(errs, errors.New("OSRM_URL: required http(s) URL of a self-hosted OSRM engine when ROUTING_PROVIDER=osrm"))
		case strings.Contains(strings.ToLower(u.Host), "project-osrm.org"):
			errs = append(errs, errors.New("OSRM_URL: the public OSRM demo server is not allowed; self-host the engine"))
		}
	default:
		errs = append(errs, errors.New("ROUTING_PROVIDER: none or osrm"))
	}
	if ms, err := strconv.Atoi(get("OSRM_TIMEOUT_MS", "300")); err != nil || ms < 50 || ms > 5000 {
		errs = append(errs, errors.New("OSRM_TIMEOUT_MS: integer 50..5000"))
	} else {
		c.OSRMTimeout = time.Duration(ms) * time.Millisecond
	}
	c.PrometheusURL = strings.TrimSpace(get("PROMETHEUS_URL", ""))
	if c.PrometheusURL != "" {
		if u, err := url.Parse(c.PrometheusURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			errs = append(errs, errors.New("PROMETHEUS_URL: http(s) URL of a private Prometheus server, without credentials"))
		}
	}
	c.ETAPredictions = get("ETA_PREDICTIONS", "true") != "false"
	c.SupportProvider = strings.ToLower(get("SUPPORT_PROVIDER", "none"))
	c.AnthropicAPIKey = []byte(get("ANTHROPIC_API_KEY", ""))
	c.GroqAPIKey = []byte(get("GROQ_API_KEY", ""))
	// SUPPORT_MODEL is shared by both providers; an empty value means the
	// selected provider's default, so a Claude model id never reaches Groq.
	c.SupportModel = get("SUPPORT_MODEL", "")
	switch c.SupportProvider {
	case "none":
		if c.SupportModel == "" {
			c.SupportModel = DefaultAnthropicModel
		}
	case "anthropic":
		if len(c.AnthropicAPIKey) == 0 {
			errs = append(errs, errors.New("ANTHROPIC_API_KEY: required when SUPPORT_PROVIDER=anthropic"))
		}
		if c.SupportModel == "" {
			c.SupportModel = DefaultAnthropicModel
		}
	case "groq":
		if len(c.GroqAPIKey) == 0 {
			errs = append(errs, errors.New("GROQ_API_KEY: required when SUPPORT_PROVIDER=groq"))
		}
		if c.SupportModel == "" {
			c.SupportModel = DefaultGroqModel
		}
		if !validGroqModel(c.SupportModel) {
			errs = append(errs, errors.New("SUPPORT_MODEL: a GroqCloud model id (for example openai/gpt-oss-120b), not a Claude model"))
		}
	default:
		errs = append(errs, errors.New("SUPPORT_PROVIDER: none, anthropic or groq"))
	}
	if ms, err := strconv.Atoi(get("SUPPORT_TIMEOUT_MS", "8000")); err != nil || ms < 500 || ms > 30000 {
		errs = append(errs, errors.New("SUPPORT_TIMEOUT_MS: integer 500..30000"))
	} else {
		c.SupportTimeout = time.Duration(ms) * time.Millisecond
	}
	c.ShutdownTimeout = secs("SHUTDOWN_TIMEOUT_SECONDS", 20, 1)
	maxBody, err := strconv.ParseInt(get("MAX_BODY_BYTES", "1048576"), 10, 64)
	if err != nil || maxBody < 1024 {
		errs = append(errs, errors.New("MAX_BODY_BYTES: must be an integer >= 1024"))
	}
	c.MaxBodyBytes = maxBody

	c.FeatureRateLimit = boolVar("FEATURE_RATE_LIMIT", false)
	if b, err := ratelimit.ParseBudgets(getenv("RATE_LIMIT_BUDGETS")); err != nil {
		errs = append(errs, fmt.Errorf("RATE_LIMIT_BUDGETS: %w", err))
	} else {
		c.RateBudgets = b
	}
	if n, err := strconv.Atoi(get("RATE_LIMIT_FALLBACK_MAX_KEYS", "10000")); err != nil || n < 100 || n > 1000000 {
		errs = append(errs, errors.New("RATE_LIMIT_FALLBACK_MAX_KEYS: integer 100..1000000"))
	} else {
		c.RateLimitFallbackKeys = n
	}
	if ms, err := strconv.Atoi(get("RATE_LIMIT_REDIS_TIMEOUT_MS", "50")); err != nil || ms < 5 || ms > 1000 {
		errs = append(errs, errors.New("RATE_LIMIT_REDIS_TIMEOUT_MS: integer 5..1000"))
	} else {
		c.RateLimitRedisTimeout = time.Duration(ms) * time.Millisecond
	}
	c.FeatureOpsCopilot = boolVar("FEATURE_OPS_COPILOT", false)
	c.FeatureSurge = boolVar("FEATURE_SURGE", false)
	c.FeatureSurgeHeatmap = boolVar("FEATURE_SURGE_HEATMAP", c.FeatureSurge)
	if c.FeatureSurge && !c.FeatureSurgeHeatmap {
		errs = append(errs, errors.New("FEATURE_SURGE_HEATMAP: the surge policy needs the zone aggregation; it cannot be false when FEATURE_SURGE=true"))
	}
	if n, err := strconv.Atoi(get("SURGE_H3_RESOLUTION", strconv.Itoa(surge.DefaultResolution))); err != nil || !surge.ValidResolution(n) {
		errs = append(errs, errors.New("SURGE_H3_RESOLUTION: integer 5..10"))
	} else {
		c.SurgeResolution = n
	}
	c.SurgeInterval = secs("SURGE_INTERVAL_SECONDS", 10, 2)
	if c.SurgeAlpha = floatVar("SURGE_EWMA_ALPHA", 0.5); c.SurgeAlpha > 1 {
		errs = append(errs, errors.New("SURGE_EWMA_ALPHA: must be in (0, 1]"))
	}
	if c.SurgeWindowM = floatVar("SURGE_WINDOW_M", 1500); c.SurgeWindowM > 20000 {
		errs = append(errs, errors.New("SURGE_WINDOW_M: metres in (0, 20000]"))
	}
	c.SurgeAgeGuard = secs("SURGE_AGE_GUARD_SECONDS", 90, 1)

	c.FeatureBatching = boolVar("FEATURE_BATCHING", false)
	c.BatchingEngine = strings.ToLower(get("BATCHING_ENGINE", "exact"))
	c.VROOMURL = strings.TrimSpace(get("VROOM_URL", ""))
	switch c.BatchingEngine {
	case "exact":
	case "vroom":
		if u, err := url.Parse(c.VROOMURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("VROOM_URL: required http(s) URL of a self-hosted vroom-express when BATCHING_ENGINE=vroom"))
		}
	default:
		errs = append(errs, errors.New("BATCHING_ENGINE: one of exact, vroom"))
	}
	if ms, err := strconv.Atoi(get("BATCHING_SOLVER_TIMEOUT_MS", "250")); err != nil || ms < 10 || ms > 5000 {
		errs = append(errs, errors.New("BATCHING_SOLVER_TIMEOUT_MS: integer 10..5000"))
	} else {
		c.BatchingSolverTimeout = time.Duration(ms) * time.Millisecond
	}
	c.BatchingMaxDetour = secs("BATCHING_MAX_DETOUR_SECONDS", 180, 1)
	if c.BatchingDetourFrac = floatVar("BATCHING_DETOUR_FRACTION", 0.2); c.BatchingDetourFrac > 1 {
		errs = append(errs, errors.New("BATCHING_DETOUR_FRACTION: must be in (0, 1]"))
	}
	if c.BatchingWindowM = floatVar("BATCHING_WINDOW_M", 2000); c.BatchingWindowM > 20000 {
		errs = append(errs, errors.New("BATCHING_WINDOW_M: metres in (0, 20000]"))
	}
	c.BatchingAgeGuard = secs("BATCHING_AGE_GUARD_SECONDS", 90, 1)
	if c.BatchingCustomerW = floatVar("BATCHING_CUSTOMER_WEIGHT", 0.5); c.BatchingCustomerW > 10 {
		errs = append(errs, errors.New("BATCHING_CUSTOMER_WEIGHT: must be in (0, 10]"))
	}

	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL: required"))
	}
	if c.RedisURL == "" {
		errs = append(errs, errors.New("REDIS_URL: required"))
	}
	if len(c.JWTSigningKey) < 32 {
		errs = append(errs, errors.New("JWT_SIGNING_KEY: required, at least 32 bytes"))
	}
	if len(c.WebhookSecret) < 16 {
		errs = append(errs, errors.New("PAYMENT_WEBHOOK_SECRET: required, at least 16 bytes"))
	}
	if string(c.WebhookSecret) == EvalWebhookSecret && !c.EvalMode {
		errs = append(errs, errors.New("PAYMENT_WEBHOOK_SECRET: the evaluator test secret is only allowed with EVAL_MODE=true"))
	}
	if c.DemoPayments && !c.EvalMode {
		errs = append(errs, errors.New("DEMO_PAYMENTS: only allowed with EVAL_MODE=true (an isolated demo deployment)"))
	}
	if len(c.JWTSigningKey) > 0 && string(c.JWTSigningKey) == string(c.WebhookSecret) {
		errs = append(errs, errors.New("JWT_SIGNING_KEY: must be independent of PAYMENT_WEBHOOK_SECRET"))
	}
	if c.MetricsAddr != "off" && c.MetricsAddr == c.HTTPAddr {
		errs = append(errs, errors.New("METRICS_ADDR: must differ from HTTP_ADDR (metrics stay off the public port)"))
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, errors.New("LOG_LEVEL: one of debug, info, warn, error"))
	}
	return c, errors.Join(errs...)
}

// String renders non-secret configuration for startup logs.
func (c Config) String() string {
	return fmt.Sprintf("addr=%s metrics_addr=%s eval_mode=%t demo_payments=%t offer_ttl=%s rider_offline=%s revoke_grace=%s auto_cancel_unpaid=%t auto_cancel_unaccepted=%t cors_origins=%d jwt_issuer=%s jwt_audience=%s routing=%s support=%s feature_rate_limit=%t feature_surge=%t feature_surge_heatmap=%t surge_h3_res=%d feature_batching=%t batching_engine=%s feature_ops_copilot=%t prometheus_configured=%t secrets=redacted",
		c.HTTPAddr, c.MetricsAddr, c.EvalMode, c.DemoPayments, c.OfferTTL, c.RiderOffline, c.OfflineRevokeGrace,
		c.AutoCancelUnpaid, c.AutoCancelUnaccepted, len(c.CORSAllowedOrigins), c.JWTIssuer, c.JWTAudience, c.RoutingProvider, c.SupportProvider,
		c.FeatureRateLimit, c.FeatureSurge, c.FeatureSurgeHeatmap, c.SurgeResolution, c.FeatureBatching, c.BatchingEngine, c.FeatureOpsCopilot, c.PrometheusURL != "")
}
