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
}

func TestValidationErrors(t *testing.T) {
	cases := map[string]func(m map[string]string){
		"DATABASE_URL":           func(m map[string]string) { delete(m, "DATABASE_URL") },
		"REDIS_URL":              func(m map[string]string) { delete(m, "REDIS_URL") },
		"JWT_SIGNING_KEY: req":   func(m map[string]string) { m["JWT_SIGNING_KEY"] = "short" },
		"PAYMENT_WEBHOOK_SECRET": func(m map[string]string) { delete(m, "PAYMENT_WEBHOOK_SECRET") },
		"evaluator test secret":  func(m map[string]string) { m["PAYMENT_WEBHOOK_SECRET"] = EvalWebhookSecret },
		"independent":            func(m map[string]string) { m["PAYMENT_WEBHOOK_SECRET"] = m["JWT_SIGNING_KEY"] },
		"EVAL_MODE":              func(m map[string]string) { m["EVAL_MODE"] = "maybe" },
		"OFFER_TTL_SECONDS":      func(m map[string]string) { m["OFFER_TTL_SECONDS"] = "0" },
		"LOG_LEVEL":              func(m map[string]string) { m["LOG_LEVEL"] = "loud" },
		"ROAD_FACTOR":            func(m map[string]string) { m["ROAD_FACTOR"] = "-1" },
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
