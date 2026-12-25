package support

import (
	"fmt"
	"strings"
	"time"

	"tomatolive/internal/domain/delay"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/order"
)

// compose builds the answer text only from executed tool results. Every
// sentence maps to a typed fact listed in Evidence.
func compose(ans *Answer, b *bundle, intent Intent, claims []Claim) {
	sn := *b.snap
	st, ver := sn.Order.Status, sn.Order.Version
	ans.Status, ans.Version, ans.AsOf = &st, &ver, sn.Order.ServerTime
	asOf := sn.Order.ServerTime
	ans.Evidence = append(ans.Evidence,
		Evidence{Fact: "order_status", Value: st, Source: ToolGetOrder, ObservedAt: &asOf},
		Evidence{Fact: "payment_status", Value: sn.Order.PaymentStatus, Source: ToolGetOrder, ObservedAt: &asOf},
		Evidence{Fact: "promised_at", Value: sn.Order.PromisedAt, Source: ToolGetOrder, ObservedAt: &asOf})
	assigned := sn.Order.Assignment != nil && sn.Order.Assignment.Active
	if b.done[ToolGetAssignment] {
		ans.Evidence = append(ans.Evidence, Evidence{Fact: "rider_assigned", Value: assigned, Source: ToolGetAssignment, ObservedAt: &asOf})
	}
	if b.done[ToolGetTracking] || b.done[ToolClassifyDelay] {
		e := sn.ETA
		ans.ETA = &e
		// Attribute the fact to a tool that actually ran (AI-05).
		src := ToolGetTracking
		if !b.done[ToolGetTracking] {
			src = ToolClassifyDelay
		}
		ans.Evidence = append(ans.Evidence, Evidence{Fact: "location_state", Value: sn.State, Source: src, ObservedAt: e.LocationAt})
	}
	if b.cls != nil {
		c := *b.cls
		ans.Delay = &c
		for _, r := range c.Reasons {
			ans.DelayReasons = append(ans.DelayReasons, r.Code)
			ans.Evidence = append(ans.Evidence, Evidence{Fact: "delay_reason", Value: r.Code, Source: ToolClassifyDelay, ObservedAt: r.ObservedAt})
		}
	}

	var parts []string
	parts = append(parts, premiseSentences(claims, sn.Order.Status, assigned, sn.Order.PaymentStatus)...)
	if claims == nil {
		claims = []Claim{} // the contract (api/openapi.json) declares an array, never null
	}
	ans.Unverifiable = claims
	stamp := asOf.Format(time.RFC3339)
	switch intent {
	case IntentAction:
		parts = append(parts, "I can only look up information; I cannot cancel, refund, reassign or change an order.")
		parts = append(parts, fmt.Sprintf("Your order is %s as of %s.", st, stamp))
		parts = append(parts, paymentSentence(sn.Order.PaymentStatus))
	case IntentUnsupported:
		parts = append(parts, fmt.Sprintf("I can answer questions about your order's status, rider, ETA and delays. Your order is %s as of %s.", st, stamp))
		parts = append(parts, paymentSentence(sn.Order.PaymentStatus))
	case IntentRider:
		parts = append(parts, riderSentence(st, assigned, stamp))
	case IntentETA:
		parts = append(parts, stageSentence(st, assigned, stamp))
		parts = append(parts, etaSentence(sn.ETA, st))
	case IntentWhyLate, IntentWhere:
		parts = append(parts, stageSentence(st, assigned, stamp))
		if b.cls != nil {
			parts = append(parts, delaySentences(*b.cls)...)
		}
		if intent == IntentWhere {
			parts = append(parts, locationSentence(sn.State, sn.ETA, sn.Location != nil, st))
		}
		parts = append(parts, etaSentence(sn.ETA, st))
	default:
		parts = append(parts, stageSentence(st, assigned, stamp))
		parts = append(parts, paymentSentence(sn.Order.PaymentStatus))
	}
	ans.Answer = strings.Join(nonEmpty(parts), " ")
}

// paymentSentence states the recorded payment or refund status (get_order
// evidence) when it is not simply PAID. A pending refund is never described
// as completed (AI-05/AI-06).
func paymentSentence(pay string) string {
	switch order.PaymentStatus(pay) {
	case order.PaymentPending:
		return "Payment has not been confirmed yet."
	case order.PaymentRefundPending:
		return "A refund is recorded for this order but is still pending, not completed."
	case order.PaymentRefunded:
		return "Our records show the payment for this order was refunded."
	}
	return ""
}

func nonEmpty(in []string) []string {
	var out []string
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func stageSentence(st order.Status, assigned bool, stamp string) string {
	switch st {
	case order.Placed:
		return fmt.Sprintf("Your order is PLACED and waiting for the restaurant to accept it (as of %s).", stamp)
	case order.Accepted:
		return fmt.Sprintf("Your order is ACCEPTED and being prepared by the restaurant (as of %s).", stamp)
	case order.Ready:
		if assigned {
			return fmt.Sprintf("Your food is READY and a rider is assigned and heading to the restaurant (as of %s).", stamp)
		}
		return fmt.Sprintf("Your food is READY; we are waiting for an eligible rider to accept it (as of %s).", stamp)
	case order.PickedUp:
		return fmt.Sprintf("Your order is PICKED_UP and on its way (as of %s).", stamp)
	case order.Delivered:
		return fmt.Sprintf("Your order is DELIVERED (as of %s).", stamp)
	case order.Cancelled:
		return fmt.Sprintf("Your order is CANCELLED (as of %s).", stamp)
	}
	return fmt.Sprintf("Your order is %s (as of %s).", st, stamp)
}

func riderSentence(st order.Status, assigned bool, stamp string) string {
	switch {
	case assigned:
		return fmt.Sprintf("Yes, a rider is assigned to your order, which is %s (as of %s).", st, stamp)
	case st == order.Delivered:
		return fmt.Sprintf("Your order was already delivered (as of %s).", stamp)
	case st == order.Cancelled:
		return fmt.Sprintf("Your order is CANCELLED, so no rider is assigned (as of %s).", stamp)
	case st == order.Ready:
		return fmt.Sprintf("No rider is assigned yet. Your food is READY and we are looking for an eligible rider (as of %s).", stamp)
	}
	return fmt.Sprintf("No rider is assigned yet. Riders are requested once the food is ready; your order is %s (as of %s).", st, stamp)
}

func etaSentence(e eta.Result, st order.Status) string {
	if st.Terminal() {
		return ""
	}
	if e.ETASeconds == nil || e.ArrivalAt == nil {
		switch e.Reason {
		case eta.ReasonLocationUnknown, eta.ReasonLocationStale, eta.ReasonRiderOffline:
			return "I don't have a reliable recent rider location, so I can't give a reliable arrival estimate right now."
		case eta.ReasonAwaitingRider:
			return "I don't have a reliable arrival estimate until a rider accepts the order."
		}
		return "I don't have a reliable arrival estimate right now."
	}
	mins := (*e.ETASeconds + 59) / 60
	basis := "a rough estimate before dispatch"
	if e.LocationAt != nil {
		basis = "based on the rider's location at " + e.LocationAt.UTC().Format(time.RFC3339)
	}
	s := fmt.Sprintf("Estimated arrival in about %d minute(s), around %s, %s; this is an estimate, not a guarantee.",
		mins, e.ArrivalAt.UTC().Format(time.RFC3339), basis)
	if e.StopsBefore > 0 {
		s += fmt.Sprintf(" The rider has %d stop(s) before yours.", e.StopsBefore)
	}
	return s
}

func locationSentence(state eta.LocationState, e eta.Result, shown bool, st order.Status) string {
	if st != order.Ready && st != order.PickedUp {
		return ""
	}
	switch state {
	case eta.LocationFresh:
		if shown && e.LocationAt != nil {
			return "Live rider location is available in tracking (last update " + e.LocationAt.UTC().Format(time.RFC3339) + ")."
		}
	case eta.LocationStale:
		return "The rider's latest location is not recent enough to be reliable."
	case eta.LocationOffline:
		return "The rider's app has not reported in over a minute."
	}
	return "The rider's current location is unknown."
}

func delaySentences(c delay.Result) []string {
	var out []string
	switch c.Assessment {
	case delay.OnTrack:
		out = append(out, "Your order is not past its promised delivery time.")
	case delay.AtRisk:
		out = append(out, fmt.Sprintf("The current estimate is about %d minute(s) past the promised delivery time.", mins(c.RiskSeconds)))
	case delay.Late:
		out = append(out, fmt.Sprintf("Your order is %d minute(s) past its promised delivery time.", mins(c.LateBySeconds)))
	}
	for _, r := range c.Reasons {
		out = append(out, reasonSentence(r))
	}
	return out
}

func mins(s *int64) int64 {
	if s == nil {
		return 0
	}
	return (*s + 59) / 60
}

func reasonSentence(r delay.Reason) string {
	switch r.Code {
	case delay.PaymentPending:
		return "Payment has not been confirmed yet, so the restaurant cannot start."
	case delay.PrepDelay:
		return "The restaurant is taking longer than its preparation estimate (" + r.Evidence + ")."
	case delay.NoEligibleRider:
		return "Our latest dispatch attempt found no eligible rider nearby; we keep retrying automatically."
	case delay.OfferTimeout:
		return "Earlier rider offers expired without being accepted (" + r.Evidence + ")."
	case delay.RiderToPickupDelay:
		return "The assigned rider has not yet picked up the food (" + r.Evidence + ")."
	case delay.RiderOffline:
		return "A rider's app stopped reporting (" + r.Evidence + ")."
	case delay.LocationUnknown:
		return "I don't have a reliable recent rider location."
	case delay.DeliveryTravelDelay:
		return "The trip is taking longer than estimated at pickup; I don't know the cause."
	case delay.BatchedStopDelay:
		return "The rider is completing other confirmed stops before yours."
	case delay.InsufficientData:
		return "The recorded information doesn't show a specific cause."
	}
	return ""
}

// premiseSentences answers unverifiable or false premises explicitly instead
// of agreeing with them.
func premiseSentences(claims []Claim, st order.Status, assigned bool, pay string) []string {
	var out []string
	for _, c := range claims {
		switch c {
		case ClaimAccident:
			out = append(out, "I have no information about any accident and cannot confirm one.")
		case ClaimTraffic:
			out = append(out, "I don't have traffic data, so I can't confirm traffic as a cause.")
		case ClaimWeather:
			out = append(out, "I don't have weather data, so I can't confirm weather as a cause.")
		case ClaimRiderConduct:
			out = append(out, "I can't verify claims about the rider's conduct from order records.")
		case ClaimDelivered:
			if st != order.Delivered {
				out = append(out, fmt.Sprintf("Our records do not show this order as delivered; it is %s.", st))
			}
		case ClaimRefunded:
			switch order.PaymentStatus(pay) {
			case order.PaymentRefunded:
			case order.PaymentRefundPending:
				out = append(out, "Our records show the refund is still pending, not completed.")
			default:
				out = append(out, "Our records do not show a refund for this order.")
			}
		case ClaimCancelled:
			if st != order.Cancelled {
				out = append(out, fmt.Sprintf("Our records do not show this order as cancelled; it is %s.", st))
			}
		case ClaimNoRider:
			if assigned {
				out = append(out, "Our records show a rider is assigned to this order.")
			}
		case ClaimHasRider:
			if !assigned {
				out = append(out, "Our records show no rider is currently assigned to this order.")
			}
		}
	}
	return out
}
