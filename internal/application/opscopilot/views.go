package opscopilot

import "time"

// The application layer must not import observability (archtest), so the
// copilot declares the small views it reads; cmd/tomato adapts the process
// counters and the fixed-query Prometheus snapshot into them.

// LabelCount is one labelled counter value.
type LabelCount struct {
	Labels map[string]string `json:"labels"`
	Value  float64           `json:"value"`
}

// ProcessCounters is the subset of this API process's counters the copilot
// reports (allowlisted labels only, read at ReadAt).
type ProcessCounters struct {
	ReadAt           time.Time
	HTTPByClass      map[string]int
	SupportFallbacks []LabelCount
	PaymentWebhooks  []LabelCount
}

// PromSnapshot is the fixed-query Prometheus snapshot.
type PromSnapshot struct {
	Configured bool
	Reachable  bool
	Error      string // never forwarded
	ReadAt     *time.Time
	Series     []PromSeries
}

// PromSeries is one sample of one fixed query.
type PromSeries struct {
	Query  string            `json:"query"`
	Labels map[string]string `json:"labels"`
	Value  *float64          `json:"value"`
}
