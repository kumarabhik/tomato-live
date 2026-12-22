// Package payment holds signature-independent payment policy: how a valid,
// amount-matching mock payment event affects an order (design §9).
package payment

import "tomatolive/internal/domain/order"

// Outcome of a successfully processed payment event.
type Outcome string

const (
	// Applied: first matching payment on a payable order; marks it PAID.
	Applied Outcome = "APPLIED"
	// Extra: a distinct valid payment on an already-paid order; refunded.
	Extra Outcome = "EXTRA_PAYMENT"
	// LateCancelled: payment for a cancelled order; refunded, no resurrection.
	LateCancelled Outcome = "LATE_PAYMENT_CANCELLED"
)

// RefundReason maps a non-applied outcome to its refund reason.
func (o Outcome) RefundReason() string {
	switch o {
	case Extra:
		return "EXTRA_PAYMENT"
	case LateCancelled:
		return "LATE_PAYMENT_CANCELLED"
	}
	return ""
}

// Classify decides the outcome under the order lock. Each distinct valid
// event ID is one mock receipt (no provider charge ID exists in the brief);
// at most one receipt per order is ever applied.
func Classify(status order.Status, ps order.PaymentStatus) Outcome {
	switch {
	case status == order.Cancelled:
		return LateCancelled
	case ps == order.PaymentPending:
		return Applied
	default:
		return Extra
	}
}
