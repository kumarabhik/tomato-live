// Package promquery is the optional read-only adapter from the admin metrics
// view to a PRIVATE Prometheus server (deploy/compose.observability.yaml)
// that scrapes the api and worker processes (frontend F2-10, ADR D40).
//
// It runs only the fixed queries below: no caller-supplied PromQL, label or
// range ever reaches Prometheus. Each query is bounded (timeout, response
// size, series count) and only allowlisted labels are returned. Prometheus
// itself stays on the private network; nothing here proxies its API.
package promquery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tomatolive/internal/observability"
)

// Query is one fixed PromQL expression and the labels it may return.
type Query struct {
	ID     string
	Expr   string
	Labels []string
}

// Queries is the complete allowlist.
var Queries = []Query{
	{"dispatch_attempts_rate_5m", `sum by (outcome) (rate(tomato_dispatch_attempts_total[5m]))`, []string{"outcome"}},
	{"ready_to_assignment_p95_15m", `histogram_quantile(0.95, sum by (le) (rate(tomato_dispatch_ready_to_assignment_seconds_bucket[15m])))`, nil},
	{"queue_lag_p95_5m", `histogram_quantile(0.95, sum by (le, job_type) (rate(tomato_dispatch_queue_lag_seconds_bucket[5m])))`, []string{"job_type"}},
	{"worker_results_1h", `sum by (job_type, result) (increase(tomato_worker_executions_total[1h]))`, []string{"job_type", "result"}},
	{"db_failures_1h", `sum by (class) (increase(tomato_db_transaction_failures_total[1h]))`, []string{"class"}},
	{"sse_connections", `sum(tomato_sse_connections)`, nil},
	{"rate_limit_1h", `sum by (category, result) (increase(tomato_rate_limit_decisions_total[1h]))`, []string{"category", "result"}},
	{"planner_p95_15m", `histogram_quantile(0.95, sum by (le, stage) (rate(tomato_batch_planner_seconds_bucket[15m])))`, []string{"stage"}},
	{"planner_results_1h", `sum by (stage, result) (increase(tomato_batch_planner_total[1h]))`, []string{"stage", "result"}},
	{"offer_outcomes_1h", `sum by (outcome) (increase(tomato_offer_outcomes_total[1h]))`, []string{"outcome"}},
	{"presence_removed_1h", `sum by (kind) (increase(tomato_presence_sweep_removed_total[1h]))`, []string{"kind"}},
	{"delay_orders", `sum by (reason, assessment) (tomato_orders_delay)`, []string{"reason", "assessment"}},
	{"scrape_up", `up{job=~"tomato-.*"}`, []string{"job"}},
}

// maxSeries bounds the series kept per query.
const maxSeries = 40

// Client queries one private Prometheus server.
type Client struct {
	BaseURL string        // e.g. http://prometheus:9090 (private network only)
	Timeout time.Duration // per query, default 2 s
	HTTP    *http.Client
}

type apiResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  [2]any            `json:"value"`
		} `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

// Snapshot runs every fixed query. A failure of one query fails the
// snapshot (reported, not partially invented).
func (c *Client) Snapshot(ctx context.Context) observability.PromSnapshot {
	out := observability.PromSnapshot{Configured: true, Series: []observability.PromSeries{}}
	for _, q := range Queries {
		series, err := c.run(ctx, q)
		if err != nil {
			out.Error = sanitize(err)
			out.Series = []observability.PromSeries{}
			return out
		}
		out.Series = append(out.Series, series...)
	}
	now := time.Now().UTC()
	out.Reachable, out.ReadAt = true, &now
	return out
}

func sanitize(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		// Never echo URLs or bodies; the class of failure is enough.
		return "query_failed"
	}
}

func (c *Client) run(ctx context.Context, q Query) ([]observability.PromSeries, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	u := strings.TrimRight(c.BaseURL, "/") + "/api/v1/query?query=" + url.QueryEscape(q.Expr)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r apiResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if resp.StatusCode != http.StatusOK || r.Status != "success" || r.Data.ResultType != "vector" {
		return nil, fmt.Errorf("prometheus: HTTP %d status %q", resp.StatusCode, r.Status)
	}
	out := []observability.PromSeries{}
	for i, s := range r.Data.Result {
		if i >= maxSeries {
			break
		}
		labels := map[string]string{}
		for _, k := range q.Labels {
			if v, ok := s.Metric[k]; ok && len(v) <= 64 {
				labels[k] = v
			}
		}
		raw, _ := s.Value[1].(string)
		f, err := strconv.ParseFloat(raw, 64)
		var val *float64
		if err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			val = &f
		}
		out = append(out, observability.PromSeries{Query: q.ID, Labels: labels, Value: val})
	}
	return out, nil
}
