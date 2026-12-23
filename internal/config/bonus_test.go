package config

import (
	"strings"
	"testing"
	"time"

	"tomatolive/internal/application/ratelimit"
)

func TestBonusFlagsDefaultOff(t *testing.T) {
	c, err := LoadFrom(env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if c.FeatureRateLimit || c.FeatureSurge || c.FeatureSurgeHeatmap {
		t.Fatalf("bonus flags must default off: rl=%v surge=%v heatmap=%v", c.FeatureRateLimit, c.FeatureSurge, c.FeatureSurgeHeatmap)
	}
	if c.SurgeResolution != 8 || c.SurgeInterval != 10*time.Second || c.SurgeAgeGuard != 90*time.Second {
		t.Fatalf("surge defaults: res=%d interval=%s guard=%s", c.SurgeResolution, c.SurgeInterval, c.SurgeAgeGuard)
	}
	if c.RateBudgets[ratelimit.OfferPoll] != ratelimit.DefaultBudgets()[ratelimit.OfferPoll] {
		t.Fatal("default budgets not loaded")
	}
}

func TestSurgeImpliesHeatmap(t *testing.T) {
	m := base()
	m["FEATURE_SURGE"] = "true"
	c, err := LoadFrom(env(m))
	if err != nil || !c.FeatureSurgeHeatmap {
		t.Fatalf("FEATURE_SURGE should enable the heatmap by default: %v %v", c.FeatureSurgeHeatmap, err)
	}
	m["FEATURE_SURGE_HEATMAP"] = "false"
	if _, err := LoadFrom(env(m)); err == nil || !strings.Contains(err.Error(), "FEATURE_SURGE_HEATMAP") {
		t.Fatalf("surge without heatmap accepted: %v", err)
	}
	m = base()
	m["FEATURE_SURGE_HEATMAP"] = "true" // observe-only heatmap with nearest dispatch
	if c, err := LoadFrom(env(m)); err != nil || c.FeatureSurge || !c.FeatureSurgeHeatmap {
		t.Fatalf("heatmap-only: %v", err)
	}
}

func TestBonusConfigValidation(t *testing.T) {
	for k, v := range map[string]string{
		"SURGE_H3_RESOLUTION":          "11",
		"SURGE_EWMA_ALPHA":             "1.5",
		"SURGE_WINDOW_M":               "0",
		"RATE_LIMIT_BUDGETS":           "offer_poll=0/1s:1",
		"RATE_LIMIT_FALLBACK_MAX_KEYS": "5",
		"RATE_LIMIT_REDIS_TIMEOUT_MS":  "0",
		"FEATURE_RATE_LIMIT":           "maybe",
	} {
		m := base()
		m[k] = v
		if _, err := LoadFrom(env(m)); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s accepted (err=%v)", k, v, err)
		}
	}
}
