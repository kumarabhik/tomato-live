package httpapi

import (
	"net/http"
	"time"

	"tomatolive/internal/application/location"
)

// riderLocation handles POST /api/riders/{id}/location (P1-05..P1-07). The
// route is wrapped in requireAuth(riderOnly) + riderScoped, so the principal
// is the rider named in the path.
func (s *Server) riderLocation(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	ping, err := location.ParsePing(body)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	res, err := s.location.Ingest(r.Context(), p, ping)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accepted":         true,
		"rider_id":         p.ID,
		"server_time":      res.ServerTime.Format(time.RFC3339Nano),
		"position_quality": res.Quality,
		"session_aware":    res.Strict,
	})
}

// offerJSON is the exact evaluator element shape {"offer_id","order_id"}.
type offerJSON struct {
	OfferID string `json:"offer_id"`
	OrderID string `json:"order_id"`
}

// riderOffers handles GET /api/riders/{id}/offers with the exact contract
// shape: {"offers":[{"offer_id":"uuid","order_id":"uuid"}]} or {"offers":[]}.
func (s *Server) riderOffers(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	offers, err := s.dispatcher.Offers(r.Context(), p.ID)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	out := make([]offerJSON, 0, len(offers))
	for _, o := range offers {
		out = append(out, offerJSON{OfferID: o.OfferID.String(), OrderID: o.OrderID.String()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"offers": out})
}

// riderSession handles POST /api/riders/{id}/session: rotate to a new
// session-aware token bound to a fresh durable epoch (P1-07, D11). Prior
// session tokens stop being accepted for location pings once it succeeds.
func (s *Server) riderSession(w http.ResponseWriter, r *http.Request) {
	p, _ := PrincipalFrom(r.Context())
	sess, err := s.location.Rotate(r.Context(), p)
	if err != nil {
		writeError(w, r, s.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": sess.Token, "token_type": "Bearer", "session_epoch": sess.Epoch,
		"expires_at": sess.ExpiresAt.UTC().Format(time.RFC3339),
	})
}
