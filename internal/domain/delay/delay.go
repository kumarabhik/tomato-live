// Package delay classifies why an order is late or at risk from committed,
// typed evidence only (design §12, ROADMAP P2-08). It is deterministic and
// pure: no I/O, no clock reads, no guesses. A reason is emitted only when a
// concrete recorded fact supports it; traffic, accidents and weather are never
// inferred (there is no data source for them).
package delay

import (
	"fmt"
	"time"

	"tomatolive/internal/domain/order"
)

// Code is a delay reason code.
type Code string

const (
	PaymentPending      Code = "PAYMENT_PENDING"
	PrepDelay           Code = "RESTAURANT_PREP_DELAY"
	NoEligibleRider     Code = "NO_ELIGIBLE_RIDER"
	OfferTimeout        Code = "OFFER_TIMEOUT"
	RiderToPickupDelay  Code = "RIDER_TO_PICKUP_DELAY"
	RiderOffline        Code = "RIDER_OFFLINE"
	LocationUnknown     Code = "LOCATION_UNKNOWN"
	DeliveryTravelDelay Code = "DELIVERY_TRAVEL_DELAY"
	BatchedStopDelay    Code = "BATCHED_STOP_DELAY"
	InsufficientData    Code = "INSUFFICIENT_DATA"
)

// Assessment separates an actual breach from a predicted risk and from
// normal progress.
type Assessment string

const (
	OnTrack   Assessment = "ON_TRACK"
	AtRisk    Assessment = "AT_RISK" // predicted arrival after the promise
	Late      Assessment = "LATE"    // promise already passed
	Completed Assessment = "DELIVERED"
	Cancelled Assessment = "CANCELLED"
)

// Location states as produced by the ETA domain.
const (
	LocFresh   = "FRESH"
	LocStale   = "STALE"
	LocOffline = "OFFLINE"
	LocUnknown = "UNKNOWN"
)

// Input is the typed evidence bundle (all timestamps are committed facts or
// timestamped Redis observations).
type Input struct {
	Status        order.Status
	PaymentStatus string
	Now           time.Time
	PromisedAt    time.Time
	CreatedAt     time.Time
	PrepDueAt     *time.Time
	ReadyAt       *time.Time
	PickedUpAt    *time.Time

	// Current committed assignment (nil AssignedAt: none).
	Assigned   bool
	AssignedAt *time.Time

	// Dispatch evidence for the order.
	OffersExpired  int
	LastOfferAt    *time.Time
	NoCandidate    bool
	NoCandidateAt  *time.Time
	OfflineRevokes int        // assignments revoked because the rider went offline
	LastRevokeAt   *time.Time // most recent such revocation

	// Tracking (only when the assignment is current and fenced).
	Location         string
	LocationAt       *time.Time
	PredictedArrival *time.Time
	StopsBefore      int // other confirmed stops before this order's dropoff

	// ExpectedDelivery is the deterministic estimate made at pickup time
	// (picked_up_at + heuristic travel); nil when not derivable.
	ExpectedDelivery *time.Time
}

// Params are stage thresholds.
type Params struct {
	// PickupAllowance is how long after assignment the rider is expected to
	// have picked up before RIDER_TO_PICKUP_DELAY is reported.
	PickupAllowance time.Duration
}

// Reason is one supported cause with its evidence.
type Reason struct {
	Code       Code       `json:"code"`
	Primary    bool       `json:"primary"`
	Evidence   string     `json:"evidence"`
	ObservedAt *time.Time `json:"observed_at"`
}

// Result is the classification.
type Result struct {
	Assessment    Assessment `json:"assessment"`
	LateBySeconds *int64     `json:"late_by_seconds"`
	RiskSeconds   *int64     `json:"predicted_late_by_seconds"`
	Reasons       []Reason   `json:"reasons"`
}

// Classify applies the rules in priority order (earliest blocking stage
// first); the first reason is primary.
func Classify(in Input, p Params) Result {
	if p.PickupAllowance <= 0 {
		p.PickupAllowance = 15 * time.Minute
	}
	var r Result
	switch in.Status {
	case order.Delivered:
		r.Assessment = Completed
		return r
	case order.Cancelled:
		r.Assessment = Cancelled
		return r
	}
	r.Assessment = OnTrack
	if !in.PromisedAt.IsZero() && in.Now.After(in.PromisedAt) {
		r.Assessment = Late
		s := int64(in.Now.Sub(in.PromisedAt) / time.Second)
		r.LateBySeconds = &s
	} else if in.PredictedArrival != nil && in.PredictedArrival.After(in.PromisedAt) {
		r.Assessment = AtRisk
		s := int64(in.PredictedArrival.Sub(in.PromisedAt) / time.Second)
		r.RiskSeconds = &s
	}
	add := func(c Code, at *time.Time, format string, args ...any) {
		r.Reasons = append(r.Reasons, Reason{Code: c, Evidence: fmt.Sprintf(format, args...), ObservedAt: at})
	}
	switch in.Status {
	case order.Placed:
		if in.PaymentStatus != "PAID" {
			at := in.CreatedAt
			add(PaymentPending, &at, "payment status is %s; order created %s", in.PaymentStatus, ts(in.CreatedAt))
		}
	case order.Accepted:
		if in.PrepDueAt != nil && in.Now.After(*in.PrepDueAt) {
			add(PrepDelay, in.PrepDueAt, "food preparation was due at %s and the order is not yet marked ready", ts(*in.PrepDueAt))
		}
	case order.Ready:
		if !in.Assigned {
			if in.NoCandidate {
				add(NoEligibleRider, in.NoCandidateAt, "the latest dispatch attempt (%s) found no eligible rider nearby", tsp(in.NoCandidateAt))
			}
			if in.OffersExpired > 0 {
				add(OfferTimeout, in.LastOfferAt, "%d rider offer(s) expired without acceptance; last offer at %s", in.OffersExpired, tsp(in.LastOfferAt))
			}
			if in.OfflineRevokes > 0 {
				add(RiderOffline, in.LastRevokeAt, "a previously assigned rider went offline before pickup and was unassigned at %s", tsp(in.LastRevokeAt))
			}
		} else if in.AssignedAt != nil && in.Now.Sub(*in.AssignedAt) > p.PickupAllowance {
			add(RiderToPickupDelay, in.AssignedAt, "rider assigned at %s has not yet confirmed pickup (expected within %d min)",
				ts(*in.AssignedAt), int(p.PickupAllowance/time.Minute))
		}
	}
	if in.Assigned && (in.Status == order.Ready || in.Status == order.PickedUp) {
		switch in.Location {
		case LocOffline:
			add(RiderOffline, in.LocationAt, "the assigned rider's last heartbeat is older than 60 seconds")
		case LocStale, LocUnknown, "":
			add(LocationUnknown, in.LocationAt, "no reliable recent rider location is available")
		}
	}
	if in.Status == order.PickedUp && in.ExpectedDelivery != nil && in.Now.After(*in.ExpectedDelivery) {
		add(DeliveryTravelDelay, in.PickedUpAt, "delivery is taking longer than the estimate made at pickup (%s); the cause is not known",
			ts(*in.ExpectedDelivery))
	}
	if in.Assigned && in.StopsBefore > 0 && r.Assessment != OnTrack {
		add(BatchedStopDelay, nil, "the rider has %d confirmed stop(s) before your delivery", in.StopsBefore)
	}
	if len(r.Reasons) == 0 && r.Assessment != OnTrack {
		add(InsufficientData, nil, "the recorded evidence does not show a specific cause")
	}
	if len(r.Reasons) > 0 {
		r.Reasons[0].Primary = true
	}
	return r
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func tsp(t *time.Time) string {
	if t == nil {
		return "unknown time"
	}
	return ts(*t)
}
