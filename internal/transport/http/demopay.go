package httpapi

import (
	"net/http"
	"time"

	"tomatolive/internal/application/payments"
	"tomatolive/internal/observability"
)

// demoPayResponse is the webhook acknowledgement plus an explicit mock marker.
type demoPayResponse struct {
	payments.Response
	Mock bool `json:"mock"`
}

// demoPay applies a clearly labelled MOCK payment for the caller's own order
// (frontend F3-07, ADR D43). It exists so a public demo can pay without the
// browser or any proxy ever holding the webhook secret, and without the
// development-only signer.
//
//   - Registered only when DEMO_PAYMENTS=true, which config refuses unless
//     EVAL_MODE=true (an isolated demo deployment whose actors come from the
//     evaluator hook). Otherwise the path is an ordinary 404.
//   - Customer role only, and the order must be visible to that customer
//     (owner): another customer gets the same 404 as an unknown order.
//   - The amount is the stored order total; the request has no body to trust.
//   - The event id is fixed per order (evt_demo_<order id>), so a repeat is a
//     fresh duplicate with no effect: one receipt per order at most.
//   - The event is signed in-process and goes through payments.Service.Handle,
//     the exact path the public webhook uses (signature, freshness, dedup,
//     amount check, refunds). The signature is never returned, so this is not
//     a signing oracle: it can only pay the caller's own order its own total.
//   - The evaluator webhook is untouched.
func (s *Server) demoPay(w http.ResponseWriter, r *http.Request) {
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
	body := demoPaymentBody(v.ID.String(), v.Total.String())
	sig := payments.Sign(s.payments.Cfg.Secret, time.Now().Unix(), body)
	res, err := s.payments.Handle(r.Context(), RequestID(r.Context()), sig, body)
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
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, demoPayResponse{Response: res, Mock: true})
}

// demoPaymentBody is the exact webhook body for a demo payment. orderID is a
// canonical UUID and total a money.Amount string (digits and one dot), so no
// escaping is needed.
func demoPaymentBody(orderID, total string) []byte {
	return []byte(`{"id":"evt_demo_` + orderID + `","type":"payment.succeeded","data":{"order_id":"` + orderID + `","amount":` + total + `}}`)
}
