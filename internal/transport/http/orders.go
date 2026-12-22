package httpapi

import (
	"net/http"
	"slices"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/payments"
	"tomatolive/internal/domain/order"

	"tomatolive/internal/observability"
)

func principalOf(r *http.Request) orders.Principal {
	p, _ := PrincipalFrom(r.Context())
	return orders.Principal{ID: p.ID, Role: order.Role(p.Role)}
}

func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p := principalOf(r)
	res, err := s.orders.Create(r.Context(), p.ID, r.Header.Get("Idempotency-Key"), body)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if res.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	w.WriteHeader(res.Status)
	_, _ = w.Write(res.Body)
	if len(res.Body) == 0 || res.Body[len(res.Body)-1] != '\n' {
		_, _ = w.Write([]byte("\n"))
	}
}

func (s *Server) getOrder(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	v, err := s.orders.Get(r.Context(), principalOf(r), id)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) postOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	req, err := orders.ParseStatus(body, s.evalMode)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	v, err := s.orders.Transition(r.Context(), principalOf(r), id, req)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// paymentWebhook authenticates by signature only (no JWT). The raw body is
// read once, bounded, and verified byte-for-byte before any parsing.
func (s *Server) paymentWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, payments.MaxBodyBytes)
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	res, err := s.payments.Handle(r.Context(), RequestID(r.Context()), r.Header.Get("X-Signature"), body)
	if err != nil {
		observability.PaymentWebhook(errorCode(err))
		writeError(w, r, s.log, err)
		return
	}
	if res.Duplicate {
		observability.PaymentWebhook("duplicate")
	} else {
		observability.PaymentWebhook(res.Outcome)
	}
	writeJSON(w, http.StatusOK, res)
}

// withCORS answers CORS for exactly-allowlisted origins only. Requests from
// other origins get no CORS headers (the browser blocks them); an empty
// allowlist disables CORS entirely. Bearer tokens are used, never cookies,
// so credentials are not allowed.
func withCORS(origins []string, next http.Handler) http.Handler {
	if len(origins) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		w.Header().Add("Vary", "Origin")
		if origin == "" || !slices.Contains(origins, origin) {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Expose-Headers", "X-Request-ID, Idempotent-Replayed")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
			h.Set("Access-Control-Max-Age", "600")
			h.Add("Vary", "Access-Control-Request-Method")
			h.Add("Vary", "Access-Control-Request-Headers")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
