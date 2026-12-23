package simulator

import (
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"time"
)

// Config contains only public-API workload controls. It is deliberately
// serializable so a run can be reproduced from its JSON artifact.
type Config struct {
	BaseURL          string        `json:"base_url"`
	Seed             int64         `json:"seed"`
	Riders           int           `json:"riders"`
	Restaurants      int           `json:"restaurants"`
	Customers        int           `json:"customers"`
	Orders           int           `json:"orders"`
	Capacity         int           `json:"capacity"`
	Duration         time.Duration `json:"duration"`
	LocationInterval time.Duration `json:"location_interval"`
	AcceptRate       float64       `json:"accept_rate"`
	DeclineRate      float64       `json:"decline_rate"`
	TimeoutRate      float64       `json:"timeout_rate"`
	OfflineRate      float64       `json:"offline_rate"`
	DeliveryDuration time.Duration `json:"delivery_duration"`
	Burst            int           `json:"burst"`
	GeoClusters      int           `json:"geo_clusters"`
	NoDelivery       bool          `json:"no_delivery"`
	DuplicateRetries int           `json:"duplicate_retries"`
	WebhookSecret    string        `json:"-"`
	HTTPTimeout      time.Duration `json:"http_timeout"`
	// DrainTimeout > 0 keeps the run going after order arrival until every
	// created order is delivered (as observed by the simulator) or the timeout
	// passes. 0 keeps the legacy fixed window (delivery duration + 2 s).
	DrainTimeout     time.Duration `json:"drain_timeout"`
	TransientRetries int           `json:"transient_retries"`
	RetryBackoff     time.Duration `json:"retry_backoff"`
}

func DefaultConfig() Config {
	return Config{BaseURL: "http://localhost:8080", Seed: 1, Riders: 100, Restaurants: 10, Customers: 200,
		Orders: 200, Capacity: 2, Duration: 120 * time.Second, LocationInterval: 5 * time.Second,
		AcceptRate: .75, DeclineRate: .10, TimeoutRate: .10, OfflineRate: .05,
		DeliveryDuration: 30 * time.Second, Burst: 1, GeoClusters: 1,
		WebhookSecret: "whsec_aiopen_r2_test", HTTPTimeout: 10 * time.Second,
		TransientRetries: 5, RetryBackoff: 250 * time.Millisecond}
}

func (c Config) Validate() error {
	if c.BaseURL == "" {
		return errors.New("base-url is required")
	}
	if c.Riders < 0 || c.Restaurants < 0 || c.Customers < 0 || c.Orders < 0 {
		return errors.New("actor and order counts cannot be negative")
	}
	if c.Orders > 0 && (c.Restaurants == 0 || c.Customers == 0) {
		return errors.New("orders require at least one restaurant and customer")
	}
	if c.Riders > 0 && (c.Capacity < 1 || c.Capacity > 10) {
		return errors.New("capacity must be 1..10 when riders are configured")
	}
	if c.Duration <= 0 || c.LocationInterval <= 0 || c.DeliveryDuration < 0 || c.HTTPTimeout <= 0 {
		return errors.New("durations must be positive (delivery may be zero)")
	}
	if c.Burst < 1 || c.GeoClusters < 1 {
		return errors.New("burst and geo-clusters must be positive")
	}
	for name, value := range map[string]float64{"accept-rate": c.AcceptRate, "decline-rate": c.DeclineRate, "timeout-rate": c.TimeoutRate, "offline-rate": c.OfflineRate} {
		if value < 0 || value > 1 {
			return fmt.Errorf("%s must be between 0 and 1", name)
		}
	}
	if c.AcceptRate+c.DeclineRate+c.TimeoutRate > 1.0000001 {
		return errors.New("accept, decline and timeout rates cannot exceed 1")
	}
	if c.DrainTimeout < 0 {
		return errors.New("drain-timeout cannot be negative")
	}
	if c.DuplicateRetries < 0 {
		return errors.New("duplicate-retries cannot be negative")
	}
	if c.TransientRetries < 0 || c.RetryBackoff < 0 {
		return errors.New("transient retries and retry backoff cannot be negative")
	}
	return nil
}

func (c Config) RNG() *rand.Rand { return rand.New(rand.NewSource(c.Seed)) }

func AddFlags(fs *flag.FlagSet, c *Config) {
	fs.StringVar(&c.BaseURL, "base-url", c.BaseURL, "backend base URL")
	fs.Int64Var(&c.Seed, "seed", c.Seed, "reproducible workload seed")
	fs.IntVar(&c.Riders, "riders", c.Riders, "rider count")
	fs.IntVar(&c.Restaurants, "restaurants", c.Restaurants, "restaurant count")
	fs.IntVar(&c.Customers, "customers", c.Customers, "customer count")
	fs.IntVar(&c.Orders, "orders", c.Orders, "order count")
	fs.IntVar(&c.Capacity, "capacity", c.Capacity, "rider capacity")
	fs.DurationVar(&c.Duration, "duration", c.Duration, "order generation duration")
	fs.DurationVar(&c.LocationInterval, "location-interval", c.LocationInterval, "rider movement interval")
	fs.Float64Var(&c.AcceptRate, "accept-rate", c.AcceptRate, "probability of accepting an offer")
	fs.Float64Var(&c.DeclineRate, "decline-rate", c.DeclineRate, "probability of declining an offer")
	fs.Float64Var(&c.TimeoutRate, "timeout-rate", c.TimeoutRate, "probability of ignoring an offer")
	fs.Float64Var(&c.OfflineRate, "offline-rate", c.OfflineRate, "probability of temporarily going offline")
	fs.DurationVar(&c.DeliveryDuration, "delivery-duration", c.DeliveryDuration, "time between pickup and delivery")
	fs.IntVar(&c.Burst, "burst", c.Burst, "orders generated per burst")
	fs.IntVar(&c.GeoClusters, "geo-clusters", c.GeoClusters, "number of deterministic geo clusters")
	fs.BoolVar(&c.NoDelivery, "no-delivery", c.NoDelivery, "do not perform pickup/delivery transitions")
	fs.IntVar(&c.DuplicateRetries, "duplicate-retries", c.DuplicateRetries, "additional concurrent create/payment retries")
	fs.StringVar(&c.WebhookSecret, "webhook-secret", c.WebhookSecret, "payment signing secret")
	fs.DurationVar(&c.HTTPTimeout, "http-timeout", c.HTTPTimeout, "per-request timeout")
	fs.DurationVar(&c.DrainTimeout, "drain-timeout", c.DrainTimeout, "after arrival, wait up to this long for every created order to be delivered (0 = legacy fixed window)")
	fs.IntVar(&c.TransientRetries, "transient-retries", c.TransientRetries, "bounded retries for transient delivery/status failures")
	fs.DurationVar(&c.RetryBackoff, "retry-backoff", c.RetryBackoff, "initial delay between transient retries")
}
