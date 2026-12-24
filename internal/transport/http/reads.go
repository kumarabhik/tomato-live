package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/observability"
)

// MetricsQuerier is the optional private-Prometheus adapter for the admin
// metrics view (infrastructure/promquery). nil: not configured.
type MetricsQuerier interface {
	Snapshot(ctx context.Context) observability.PromSnapshot
}

// Role-scoped read APIs for the optional web workspaces (frontend F2-02,
// ADR D40). Handlers are thin: parse the query, call readmodel with the
// verified principal, write the result. Authorization lives in readmodel
// (role, ownership, rider self-scope) and in the route wrappers.

// strictQuery decodes the query string and rejects malformed encoding.
// r.URL.Query() silently drops a pair it cannot decode (for example
// cursor=%%%), which would turn an invalid filter or cursor into "no filter".
func strictQuery(r *http.Request) (url.Values, error) {
	v, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, apperr.Invalid("query", "query string is not valid URL encoding")
	}
	return v, nil
}

// listOrders is GET /api/orders: the caller's own orders by role.
func (s *Server) listOrders(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	v, err := strictQuery(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	q, err := readmodel.ParseOrderQuery(v, order.Role(p.Role))
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	page, err := s.reads.ListOrders(r.Context(), p, q)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// riderOverview is GET /api/riders/{id}/overview (rider self only).
func (s *Server) riderOverview(w http.ResponseWriter, r *http.Request) {
	if err := noQuery(r); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	id, _ := pathUUID(r, "id")
	ov, err := s.reads.RiderOverview(r.Context(), p, id)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

// riderRoute is GET /api/riders/{id}/route (the rider itself or an admin).
func (s *Server) riderRoute(w http.ResponseWriter, r *http.Request) {
	if err := noQuery(r); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	id, _ := pathUUID(r, "id")
	rt, err := s.reads.RiderRoute(r.Context(), p, id)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

// adminRiders is GET /api/admin/riders.
func (s *Server) adminRiders(w http.ResponseWriter, r *http.Request) {
	v, err := strictQuery(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	q, err := readmodel.ParseRiderQuery(v)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	page, err := s.reads.AdminRiders(r.Context(), p, q)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// adminOverview is GET /api/admin/overview.
func (s *Server) adminOverview(w http.ResponseWriter, r *http.Request) {
	v, err := strictQuery(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	q, err := readmodel.ParseOverviewQuery(v)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	ov, err := s.reads.AdminOverview(r.Context(), p, q)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

// adminMetrics is GET /api/admin/metrics: this API process's allowlisted
// counters, plus the fixed private-Prometheus queries when configured. The
// raw /metrics listener is never proxied.
func (s *Server) adminMetrics(w http.ResponseWriter, r *http.Request) {
	if err := noQuery(r); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	proc, err := observability.Summary()
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	prom := observability.PromSnapshot{Configured: false, Series: []observability.PromSeries{}}
	if s.prom != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		prom = s.prom.Snapshot(ctx)
		cancel()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"process":    proc,
		"prometheus": prom,
		"notes": []string{
			"process values are this API process's totals since it started; they reset on restart and exclude the worker.",
			"prometheus values come from the private Prometheus server scraping api and worker; they are absent when it is not configured.",
		},
	})
}

// noQuery rejects query parameters on endpoints that take none (so nothing,
// such as a token, is ever accepted from a URL by accident).
func noQuery(r *http.Request) error {
	if r.URL.RawQuery != "" {
		return apperr.Invalid("query", "this endpoint takes no query parameters")
	}
	return nil
}
