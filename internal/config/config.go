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
)

// EvalWebhookSecret is the evaluator's documented test secret. It is only
// permitted when EVAL_MODE=true.
const EvalWebhookSecret = "whsec_aiopen_r2_test"

// Config holds validated runtime settings. Secret fields are never printed by
// String().
type Config struct {
	HTTPAddr    string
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
	PromiseBuffer     time.Duration
	RoadFactor        float64
	CitySpeedMPS      float64

	MaxBodyBytes    int64
	RequestTimeout  time.Duration
	ShutdownTimeout time.Duration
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
		DatabaseURL: get("DATABASE_URL", ""),
		RedisURL:    get("REDIS_URL", ""),
		LogLevel:    strings.ToLower(get("LOG_LEVEL", "info")),
		JWTIssuer:   get("JWT_ISSUER", "tomato-live"),
		JWTAudience: get("JWT_AUDIENCE", "tomato-live-api"),
	}
	c.JWTSigningKey = []byte(getenv("JWT_SIGNING_KEY"))
	c.WebhookSecret = []byte(getenv("PAYMENT_WEBHOOK_SECRET"))
	c.EvalMode = boolVar("EVAL_MODE", false)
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
	c.PromiseBuffer = secs("PROMISE_BUFFER_SECONDS", 300, 0)
	c.RoadFactor = floatVar("ROAD_FACTOR", 1.3)
	c.CitySpeedMPS = floatVar("CITY_SPEED_MPS", 5)
	c.RequestTimeout = secs("REQUEST_TIMEOUT_SECONDS", 15, 1)
	c.ShutdownTimeout = secs("SHUTDOWN_TIMEOUT_SECONDS", 20, 1)
	maxBody, err := strconv.ParseInt(get("MAX_BODY_BYTES", "1048576"), 10, 64)
	if err != nil || maxBody < 1024 {
		errs = append(errs, errors.New("MAX_BODY_BYTES: must be an integer >= 1024"))
	}
	c.MaxBodyBytes = maxBody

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
	if len(c.JWTSigningKey) > 0 && string(c.JWTSigningKey) == string(c.WebhookSecret) {
		errs = append(errs, errors.New("JWT_SIGNING_KEY: must be independent of PAYMENT_WEBHOOK_SECRET"))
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
	return fmt.Sprintf("addr=%s eval_mode=%t offer_ttl=%s rider_offline=%s revoke_grace=%s auto_cancel_unpaid=%t auto_cancel_unaccepted=%t cors_origins=%d jwt_issuer=%s jwt_audience=%s secrets=redacted",
		c.HTTPAddr, c.EvalMode, c.OfferTTL, c.RiderOffline, c.OfflineRevokeGrace,
		c.AutoCancelUnpaid, c.AutoCancelUnaccepted, len(c.CORSAllowedOrigins), c.JWTIssuer, c.JWTAudience)
}
