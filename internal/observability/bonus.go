package observability

import (
	"sort"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Optional-feature metrics (P4-01..P4-03). Registered always so dashboards
// can tell "feature off" (no samples) from "feature on, nothing happening".

// MaxZoneSeries bounds the per-zone gauge: only the top zones by smoothed
// ratio get a series each scrape, so H3 cells cannot grow cardinality.
const MaxZoneSeries = 20

var (
	rateLimitDecisions = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "rate_limit_decisions_total",
		Help: "Rate-limit decisions by category, backend (redis = distributed GCRA, local = per-process fallback) and result."},
		[]string{"category", "backend", "result"})
	surgeAggregations = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "surge_aggregations_total",
		Help: "Surge aggregation ticks by result (ok, skipped_other_worker, error)."}, []string{"result"})
	surgeZones = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "surge_zones",
		Help: "Zones in the latest surge snapshot by level (0..3)."}, []string{"level"})
	surgeZeroSupply = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "surge_zero_supply_zones",
		Help: "Zones with waiting demand and no available slot."})
	surgeDemand = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "surge_demand_orders",
		Help: "Waiting READY orders counted in the latest snapshot."})
	surgeFree = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "surge_free_slots",
		Help: "Available slots of fresh, online, eligible riders counted in the latest snapshot."})
	surgeSkipped = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "surge_supply_excluded_riders",
		Help: "Riders excluded from supply in the latest snapshot by reason."}, []string{"reason"})
	surgeMaxRatio = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "surge_max_smoothed_ratio",
		Help: "Highest smoothed demand/supply ratio in the latest snapshot."})
	surgeZoneRatio = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: ns, Name: "surge_zone_smoothed_ratio",
		Help: "Smoothed demand/supply ratio of the top zones (bounded to 20 series; label is the H3 cell)."}, []string{"cell"})
	surgeSnapshotAt = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: ns, Name: "surge_snapshot_timestamp_seconds",
		Help: "Unix time of the latest saved surge snapshot."})
	dispatchPolicy = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "dispatch_surge_policy_total",
		Help: "Surge-aware ordering results per dispatch (reordered, unchanged, degraded)."}, []string{"result"})
)

func init() {
	Registry.MustRegister(rateLimitDecisions, surgeAggregations, surgeZones, surgeZeroSupply, surgeDemand, surgeFree,
		surgeSkipped, surgeMaxRatio, surgeZoneRatio, surgeSnapshotAt, dispatchPolicy)
}

// RateLimit counts one decision. category comes from the fixed category set.
func RateLimit(category, backend, result string) {
	rateLimitDecisions.WithLabelValues(category, backend, result).Inc()
}

// SurgeAggregation counts one tick result.
func SurgeAggregation(result string) { surgeAggregations.WithLabelValues(result).Inc() }

// DispatchSurgePolicy counts one surge ordering result.
func DispatchSurgePolicy(result string) { dispatchPolicy.WithLabelValues(result).Inc() }

// SurgeZone is the metrics view of one zone.
type SurgeZone struct {
	Cell       string
	Smoothed   float64
	Level      int
	ZeroSupply bool
}

// SurgeSkipped are the supply exclusion counts.
type SurgeSkipped struct{ Full, Unknown, Offline, StalePosition int }

// SetSurgeSnapshot replaces the surge gauges with a new snapshot.
func SetSurgeSnapshot(zones []SurgeZone, demand, free int, sk SurgeSkipped, at time.Time) {
	surgeZones.Reset()
	surgeZoneRatio.Reset()
	levels := [4]int{}
	zero, max := 0, 0.0
	for _, z := range zones {
		if z.Level >= 0 && z.Level < 4 {
			levels[z.Level]++
		}
		if z.ZeroSupply {
			zero++
		}
		if z.Smoothed > max {
			max = z.Smoothed
		}
	}
	for l, n := range levels {
		surgeZones.WithLabelValues(strconv.Itoa(l)).Set(float64(n))
	}
	top := append([]SurgeZone(nil), zones...)
	sort.Slice(top, func(i, j int) bool { return top[i].Smoothed > top[j].Smoothed })
	seen := map[string]bool{}
	for _, z := range top {
		if len(seen) >= MaxZoneSeries {
			break
		}
		if seen[z.Cell] {
			continue // two cohorts share the cell: the first (larger) value stands
		}
		seen[z.Cell] = true
		surgeZoneRatio.WithLabelValues(z.Cell).Set(z.Smoothed)
	}
	surgeZeroSupply.Set(float64(zero))
	surgeDemand.Set(float64(demand))
	surgeFree.Set(float64(free))
	surgeMaxRatio.Set(max)
	surgeSkipped.WithLabelValues("full").Set(float64(sk.Full))
	surgeSkipped.WithLabelValues("unknown").Set(float64(sk.Unknown))
	surgeSkipped.WithLabelValues("offline").Set(float64(sk.Offline))
	surgeSkipped.WithLabelValues("stale_position").Set(float64(sk.StalePosition))
	surgeSnapshotAt.Set(float64(at.Unix()))
}

// Optional batching metrics (P5, ADR D38). Labels come from fixed sets.
var (
	batchPolicy = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "dispatch_batch_policy_total",
		Help: "Batching ordering results per dispatch (reordered, unchanged, age_guard, degraded)."}, []string{"result"})
	batchStage = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: ns, Name: "batch_planner_total",
		Help: "Batching planner stage results: matrix (osrm, heuristic, heuristic_fallback) and engine (exact, vroom, infeasible, fallback_error, fallback_timeout, fallback_invalid)."},
		[]string{"stage", "result"})
	batchStageSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: ns, Name: "batch_planner_seconds",
		Help:    "Batching planner stage latency.",
		Buckets: []float64{0.0001, 0.0005, 0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1}}, []string{"stage"})
)

func init() { Registry.MustRegister(batchPolicy, batchStage, batchStageSeconds) }

// DispatchBatchPolicy counts one batching ordering result.
func DispatchBatchPolicy(result string) { batchPolicy.WithLabelValues(result).Inc() }

// BatchPlanner records one planner stage result and its latency.
func BatchPlanner(stage, result string, d time.Duration) {
	batchStage.WithLabelValues(stage, result).Inc()
	batchStageSeconds.WithLabelValues(stage).Observe(d.Seconds())
}
