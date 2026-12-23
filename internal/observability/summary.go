package observability

import (
	"sort"
	"strings"
	"time"

	dto "github.com/prometheus/client_model/go"
)

// ProcessSummary is a sanitized, allowlisted reading of THIS process's
// registry for the admin metrics view (frontend F2-10, ADR D40). It never
// exposes the raw exposition, route templates with ids, or any label outside
// the fixed vocabularies below. Counters are totals since this process
// started (they reset on restart), which the view states explicitly.
type ProcessSummary struct {
	Source           string         `json:"source"` // "api_process"
	ReadAt           time.Time      `json:"read_at"`
	SSEConnections   *float64       `json:"sse_connections"`
	HTTPByClass      map[string]int `json:"http_requests_by_status_class"`
	RateLimit        []LabelCount   `json:"rate_limit_decisions"`
	SupportAnswers   []LabelCount   `json:"support_answers"`
	SupportFallbacks []LabelCount   `json:"support_fallbacks"`
	TrackRejected    []LabelCount   `json:"track_streams_rejected"`
	GPSIngestions    []LabelCount   `json:"gps_ingestions"`
	OfferOutcomes    []LabelCount   `json:"offer_outcomes"`
	PaymentWebhooks  []LabelCount   `json:"payment_webhooks"`
}

// LabelCount is one series of an allowlisted counter.
type LabelCount struct {
	Labels map[string]string `json:"labels"`
	Value  float64           `json:"value"`
}

// allowedLabels lists, per metric, the labels that may leave the process.
var allowedLabels = map[string][]string{
	ns + "_rate_limit_decisions_total": {"category", "backend", "result"},
	ns + "_support_answers_total":      {"mode", "intent"},
	ns + "_support_fallbacks_total":    {"reason"},
	ns + "_sse_rejected_total":         {"reason"},
	ns + "_gps_ingestions_total":       {"result"},
	ns + "_offer_outcomes_total":       {"outcome"},
	ns + "_payment_webhooks_total":     {"outcome"},
	ns + "_http_requests_total":        {"status"},
	ns + "_sse_connections":            {},
}

// maxSeriesPerMetric bounds each list in the summary.
const maxSeriesPerMetric = 50

// Summary gathers the allowlisted families from the process registry.
func Summary() (ProcessSummary, error) {
	out := ProcessSummary{Source: "api_process", ReadAt: time.Now().UTC(), HTTPByClass: map[string]int{},
		RateLimit: []LabelCount{}, SupportAnswers: []LabelCount{}, SupportFallbacks: []LabelCount{},
		TrackRejected: []LabelCount{}, GPSIngestions: []LabelCount{}, OfferOutcomes: []LabelCount{}, PaymentWebhooks: []LabelCount{}}
	fams, err := Registry.Gather()
	if err != nil {
		return out, err
	}
	for _, f := range fams {
		name := f.GetName()
		allowed, ok := allowedLabels[name]
		if !ok {
			continue
		}
		var list []LabelCount
		for _, m := range f.GetMetric() {
			labels := pick(m.GetLabel(), allowed)
			var v float64
			switch {
			case m.GetCounter() != nil:
				v = m.GetCounter().GetValue()
			case m.GetGauge() != nil:
				v = m.GetGauge().GetValue()
			default:
				continue
			}
			switch name {
			case ns + "_sse_connections":
				vv := v
				out.SSEConnections = &vv
			case ns + "_http_requests_total":
				if s := labels["status"]; len(s) == 3 {
					out.HTTPByClass[s[:1]+"xx"] += int(v)
				}
			default:
				list = append(list, LabelCount{Labels: labels, Value: v})
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Value > list[j].Value })
		if len(list) > maxSeriesPerMetric {
			list = list[:maxSeriesPerMetric]
		}
		switch name {
		case ns + "_rate_limit_decisions_total":
			out.RateLimit = list
		case ns + "_support_answers_total":
			out.SupportAnswers = list
		case ns + "_support_fallbacks_total":
			out.SupportFallbacks = list
		case ns + "_sse_rejected_total":
			out.TrackRejected = list
		case ns + "_gps_ingestions_total":
			out.GPSIngestions = list
		case ns + "_offer_outcomes_total":
			out.OfferOutcomes = list
		case ns + "_payment_webhooks_total":
			out.PaymentWebhooks = list
		}
	}
	return out, nil
}

func pick(lp []*dto.LabelPair, allowed []string) map[string]string {
	out := map[string]string{}
	for _, p := range lp {
		for _, a := range allowed {
			if p.GetName() == a {
				v := p.GetValue()
				if len(v) > 64 {
					v = v[:64]
				}
				out[a] = strings.TrimSpace(v)
			}
		}
	}
	return out
}

// PromSnapshot is the result of the fixed, allowlisted Prometheus queries
// run by the optional admin adapter (infrastructure/promquery). Values come
// from the private Prometheus server that scrapes the api AND worker
// processes; they are not this process's counters.
type PromSnapshot struct {
	Configured bool         `json:"configured"`
	Reachable  bool         `json:"reachable"`
	Error      string       `json:"error,omitempty"`
	ReadAt     *time.Time   `json:"read_at"`
	Series     []PromSeries `json:"series"`
}

// PromSeries is one sample of one fixed query.
type PromSeries struct {
	Query  string            `json:"query"` // fixed query id, e.g. queue_lag_p95_5m
	Labels map[string]string `json:"labels"`
	Value  *float64          `json:"value"` // null when Prometheus returned NaN (no data)
}
