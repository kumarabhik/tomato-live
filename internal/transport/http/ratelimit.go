package httpapi

import (
	"net"
	"net/http"
	"strconv"

	"tomatolive/internal/application/ratelimit"
	"tomatolive/internal/observability"
)

// rateLimited applies one budget to a route (P4-01). With FEATURE_RATE_LIMIT
// off no limiter is wired and the handler is returned unchanged, so baseline
// behaviour cannot be affected by this code.
//
// Actor-scoped categories must be wrapped INSIDE requireAuth: the key is the
// authenticated actor id, never the client IP (the evaluator drives many
// actors from one shared IP). IP-scoped categories are only the
// pre-authentication routes (login, eval hook, payment webhook).
func (s *Server) rateLimited(c ratelimit.Category, next http.HandlerFunc) http.HandlerFunc {
	if s.limiter == nil {
		return next
	}
	budget, ok := s.budgets[c]
	if !ok {
		panic("rate limit: no budget for category " + string(c)) // programming error, caught by tests
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var id string
		if ratelimit.ScopeOf(c) == ratelimit.ScopeActor {
			p, ok := PrincipalFrom(r.Context())
			if !ok {
				panic("rate limit: actor category " + string(c) + " used outside requireAuth")
			}
			id = p.ID.String()
		} else {
			id = clientIP(r)
		}
		d := s.limiter.Allow(r.Context(), ratelimit.Key(c, id), budget)
		if d.Allowed {
			observability.RateLimit(string(c), d.Backend, "allowed")
			next(w, r)
			return
		}
		observability.RateLimit(string(c), d.Backend, "limited")
		secs := ratelimit.RetryAfterSeconds(d.RetryAfter)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeEnvelope(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests; retry after the Retry-After delay.",
			map[string]any{"category": string(c), "retry_after_seconds": secs})
	}
}

// clientIP is the TCP peer address. Forwarding headers are not trusted: a
// client could otherwise rotate them to escape the pre-auth budget. Behind a
// reverse proxy every client shares the proxy's address, which is why the
// IP budgets are generous and authenticated traffic is keyed by actor.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
