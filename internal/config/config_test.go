package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func base() map[string]string {
	return map[string]string{
		"DATABASE_URL":           "postgres://x",
		"REDIS_URL":              "redis://x",
		"JWT_SIGNING_KEY":        "0123456789abcdef0123456789abcdef",
		"PAYMENT_WEBHOOK_SECRET": "private-webhook-secret",
	}
}

func TestDefaults(t *testing.T) {
	c, err := LoadFrom(env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if c.EvalMode || c.OfferTTL != 30*time.Second || c.RiderOffline != 60*time.Second || c.OfflineRevokeGrace != 600*time.Second {
		t.Fatalf("design defaults not applied: %+v", c)
	}
	if !c.AutoCancelUnpaid || !c.AutoCancelUnaccepted {
		t.Fatal("auto-cancel policies default on in normal mode")
	}
	if len(c.DispatchRadiiKm) != 3 || c.DispatchRadiiKm[0] != 2 || c.DispatchRadiiKm[2] != 10 {
		t.Fatalf("radius ladder default: %v", c.DispatchRadiiKm)
	}
	m := base()
	m["EVAL_MODE"] = "true"
	m["PAYMENT_WEBHOOK_SECRET"] = EvalWebhookSecret
	c, err = LoadFrom(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if !c.EvalMode || c.AutoCancelUnpaid || c.AutoCancelUnaccepted {
		t.Fatal("eval mode: auto-cancel must default off")
	}
	if c.DemoPayments {
		t.Fatal("DEMO_PAYMENTS defaults off, also in eval mode")
	}
	m["DEMO_PAYMENTS"] = "true"
	if c, err = LoadFrom(env(m)); err != nil || !c.DemoPayments {
		t.Fatalf("DEMO_PAYMENTS with EVAL_MODE: %v %+v", err, c.DemoPayments)
	}
}

func TestPolicyDurationsAndCORS(t *testing.T) {
	c, err := LoadFrom(env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if c.AutoCancelUnpaidAfter != 15*time.Minute || c.AutoCancelUnacceptedAfter != 10*time.Minute {
		t.Fatalf("design auto-cancel delays not applied: %s %s", c.AutoCancelUnpaidAfter, c.AutoCancelUnacceptedAfter)
	}
	if len(c.CORSAllowedOrigins) != 0 {
		t.Fatal("CORS must default to disabled (no origins)")
	}
	m := base()
	m["CORS_ALLOWED_ORIGINS"] = "https://ui.example.com, http://localhost:5173/"
	c, err = LoadFrom(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.CORSAllowedOrigins) != 2 || c.CORSAllowedOrigins[0] != "https://ui.example.com" || c.CORSAllowedOrigins[1] != "http://localhost:5173" {
		t.Fatalf("origins not normalized: %v", c.CORSAllowedOrigins)
	}
}

func TestValidationErrors(t *testing.T) {
	cases := map[string]func(m map[string]string){
		"DATABASE_URL":                   func(m map[string]string) { delete(m, "DATABASE_URL") },
		"REDIS_URL":                      func(m map[string]string) { delete(m, "REDIS_URL") },
		"JWT_SIGNING_KEY: req":           func(m map[string]string) { m["JWT_SIGNING_KEY"] = "short" },
		"PAYMENT_WEBHOOK_SECRET":         func(m map[string]string) { delete(m, "PAYMENT_WEBHOOK_SECRET") },
		"evaluator test secret":          func(m map[string]string) { m["PAYMENT_WEBHOOK_SECRET"] = EvalWebhookSecret },
		"independent":                    func(m map[string]string) { m["PAYMENT_WEBHOOK_SECRET"] = m["JWT_SIGNING_KEY"] },
		"EVAL_MODE":                      func(m map[string]string) { m["EVAL_MODE"] = "maybe" },
		"OFFER_TTL_SECONDS":              func(m map[string]string) { m["OFFER_TTL_SECONDS"] = "0" },
		"LOG_LEVEL":                      func(m map[string]string) { m["LOG_LEVEL"] = "loud" },
		"ROAD_FACTOR":                    func(m map[string]string) { m["ROAD_FACTOR"] = "-1" },
		"CORS_ALLOWED_ORIGINS: wildcard": func(m map[string]string) { m["CORS_ALLOWED_ORIGINS"] = "*" },
		"CORS_ALLOWED_ORIGINS: path":     func(m map[string]string) { m["CORS_ALLOWED_ORIGINS"] = "https://a.example/app" },
		"AUTO_CANCEL_UNPAID_SECONDS":     func(m map[string]string) { m["AUTO_CANCEL_UNPAID_SECONDS"] = "0" },
		"WORKER_CONCURRENCY":             func(m map[string]string) { m["WORKER_CONCURRENCY"] = "0" },
		"OFFER_TTL_SECONDS: short":       func(m map[string]string) { m["OFFER_TTL_SECONDS"] = "5" },
		"RIDER_OFFLINE_SECONDS: short":   func(m map[string]string) { m["RIDER_OFFLINE_SECONDS"] = "10" },
		"DISPATCH_RADII_KM: order":       func(m map[string]string) { m["DISPATCH_RADII_KM"] = "5,2" },
		"DISPATCH_RADII_KM: junk":        func(m map[string]string) { m["DISPATCH_RADII_KM"] = "2,x" },
		"DEMO_PAYMENTS: without eval":    func(m map[string]string) { m["DEMO_PAYMENTS"] = "true" },
	}
	for want, mutate := range cases {
		m := base()
		mutate(m)
		_, err := LoadFrom(env(m))
		if err == nil || !strings.Contains(err.Error(), strings.Split(want, ":")[0]) {
			t.Fatalf("%s: expected validation error mentioning it, got %v", want, err)
		}
	}
}

func TestStringRedactsSecrets(t *testing.T) {
	m := base()
	c, _ := LoadFrom(env(m))
	s := c.String()
	for _, secret := range []string{m["JWT_SIGNING_KEY"], m["PAYMENT_WEBHOOK_SECRET"], m["DATABASE_URL"]} {
		if strings.Contains(s, secret) {
			t.Fatalf("String() leaks %q", secret)
		}
	}
}

func TestLocationAccuracyFilter(t *testing.T) {
	c, err := LoadFrom(env(base()))
	if err != nil || c.LocationMaxAccuracyM != 100 {
		t.Fatalf("default accuracy filter must be 100 m: %v %v", c.LocationMaxAccuracyM, err)
	}
	for v, want := range map[string]float64{"25": 25, "off": -1, "OFF": -1} {
		m := base()
		m["LOCATION_MAX_ACCURACY_M"] = v
		if c, err := LoadFrom(env(m)); err != nil || c.LocationMaxAccuracyM != want {
			t.Fatalf("%q: got %v %v", v, c.LocationMaxAccuracyM, err)
		}
	}
	for _, bad := range []string{"0", "-5", "abc", "100001"} {
		m := base()
		m["LOCATION_MAX_ACCURACY_M"] = bad
		if _, err := LoadFrom(env(m)); err == nil || !strings.Contains(err.Error(), "LOCATION_MAX_ACCURACY_M") {
			t.Fatalf("%q must be rejected: %v", bad, err)
		}
	}
}

func TestRoutingAndSupportConfig(t *testing.T) {
	defaults := base()
	cases := []struct {
		name string
		env  map[string]string
		ok   bool
	}{
		{"defaults", nil, true},
		{"osrm self-hosted", map[string]string{"ROUTING_PROVIDER": "osrm", "OSRM_URL": "http://osrm:5000"}, true},
		{"osrm missing url", map[string]string{"ROUTING_PROVIDER": "osrm"}, false},
		{"osrm public demo refused", map[string]string{"ROUTING_PROVIDER": "osrm", "OSRM_URL": "https://router.project-osrm.org"}, false},
		{"bad provider", map[string]string{"ROUTING_PROVIDER": "google"}, false},
		{"osrm timeout bounds", map[string]string{"OSRM_TIMEOUT_MS": "10"}, false},
		{"anthropic needs key", map[string]string{"SUPPORT_PROVIDER": "anthropic"}, false},
		{"anthropic with key", map[string]string{"SUPPORT_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": "k"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := map[string]string{}
			for k, v := range defaults {
				env[k] = v
			}
			for k, v := range c.env {
				env[k] = v
			}
			cfg, err := LoadFrom(func(k string) string { return env[k] })
			if (err == nil) != c.ok {
				t.Fatalf("err=%v want ok=%v", err, c.ok)
			}
			if err == nil && strings.Contains(cfg.String(), "ANTHROPIC") {
				t.Fatal("secrets must not appear in String()")
			}
		})
	}
}
