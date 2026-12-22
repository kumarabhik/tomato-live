package httpapi

import (
	"net/http"
	"time"

	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/application/location"
	"tomatolive/internal/observability"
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
		observability.GPSIngestion(errorCode(err))
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	res, err := s.location.Ingest(r.Context(), p, ping)
	if err != nil {
		observability.GPSIngestion(errorCode(err))
		writeError(w, r, s.log, err)
		return
	}
	observability.GPSIngestion(res.Quality)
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

// riderAcceptOffer handles POST /api/riders/{id}/offers/{offerId}/accept
// (P1-11, A14). The body is ignored (empty allowed); the exact offer comes
// from the URL. 200 returns the current order with its assignment, also for
// an active or delivered replay by the same rider. 409 OFFER_EXPIRED,
// OFFER_DECLINED or ASSIGNMENT_ENDED otherwise; another rider's offer is 404.
func (s *Server) riderAcceptOffer(w http.ResponseWriter, r *http.Request) {
	if _, err := readBody(r); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	offerID, _ := pathUUID(r, "offerId")
	res, err := s.dispatcher.Accept(r.Context(), p.ID, offerID)
	if err != nil {
		observability.OfferOutcome(errorCode(err))
		writeError(w, r, s.log, err)
		return
	}
	switch res.Outcome {
	case dispatch.AcceptNew:
		observability.OfferOutcome("accepted")
		if res.Order.ReadyAt != nil {
			observability.ReadyToAssignment(time.Since(*res.Order.ReadyAt))
		}
	case dispatch.AcceptReplayed, dispatch.AcceptDelivered:
		observability.OfferOutcome("accept_replayed")
	}
	writeJSON(w, http.StatusOK, res.Order)
}

// riderDeclineOffer handles POST /api/riders/{id}/offers/{offerId}/decline
// (P1-12, optional route). 200 {"offer_id","state"} where state is DECLINED,
// or EXPIRED when the DB deadline had already passed; a repeated decline is
// 200 DECLINED with no effects.
func (s *Server) riderDeclineOffer(w http.ResponseWriter, r *http.Request) {
	if _, err := readBody(r); err != nil {
		writeError(w, r, s.log, err)
		return
	}
	p, _ := PrincipalFrom(r.Context())
	offerID, _ := pathUUID(r, "offerId")
	state, err := s.dispatcher.Decline(r.Context(), p.ID, offerID)
	if err != nil {
		observability.OfferOutcome(errorCode(err))
		writeError(w, r, s.log, err)
		return
	}
	observability.OfferOutcome("decline_" + state)
	writeJSON(w, http.StatusOK, map[string]any{"offer_id": offerID, "state": state})
}
