package delay

import (
	"testing"
	"time"

	"tomatolive/internal/domain/order"
)

var t0 = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := t0.Add(d); return &t }

func codes(r Result) []Code {
	var c []Code
	for _, x := range r.Reasons {
		c = append(c, x.Code)
	}
	return c
}

func eq(a, b []Code) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestClassify(t *testing.T) {
	promise := t0.Add(40 * time.Minute)
	cases := []struct {
		name   string
		in     Input
		assess Assessment
		want   []Code
	}{
		{"payment pending", Input{Status: order.Placed, PaymentStatus: "PENDING", Now: t0.Add(time.Minute), PromisedAt: promise, CreatedAt: t0},
			OnTrack, []Code{PaymentPending}},
		{"paid placed is normal progress", Input{Status: order.Placed, PaymentStatus: "PAID", Now: t0.Add(time.Minute), PromisedAt: promise, CreatedAt: t0},
			OnTrack, nil},
		{"prep within due is fine", Input{Status: order.Accepted, PaymentStatus: "PAID", Now: t0.Add(5 * time.Minute), PromisedAt: promise, PrepDueAt: at(15 * time.Minute)},
			OnTrack, nil},
		{"prep overdue", Input{Status: order.Accepted, PaymentStatus: "PAID", Now: t0.Add(20 * time.Minute), PromisedAt: promise, PrepDueAt: at(15 * time.Minute)},
			OnTrack, []Code{PrepDelay}},
		{"ready without evidence is not NO_ELIGIBLE_RIDER", Input{Status: order.Ready, Now: t0.Add(20 * time.Minute), PromisedAt: promise},
			OnTrack, nil},
		{"recorded no-candidate and expiries", Input{Status: order.Ready, Now: t0.Add(45 * time.Minute), PromisedAt: promise,
			NoCandidate: true, NoCandidateAt: at(44 * time.Minute), OffersExpired: 2, LastOfferAt: at(30 * time.Minute)},
			Late, []Code{NoEligibleRider, OfferTimeout}},
		{"offline revoke recorded", Input{Status: order.Ready, Now: t0.Add(25 * time.Minute), PromisedAt: promise, OfflineRevokes: 1, LastRevokeAt: at(24 * time.Minute)},
			OnTrack, []Code{RiderOffline}},
		{"pickup overdue, fresh location", Input{Status: order.Ready, Now: t0.Add(39 * time.Minute), PromisedAt: promise, Assigned: true,
			AssignedAt: at(20 * time.Minute), Location: LocFresh, PredictedArrival: at(50 * time.Minute)},
			AtRisk, []Code{RiderToPickupDelay}},
		{"picked up, offline rider", Input{Status: order.PickedUp, Now: t0.Add(30 * time.Minute), PromisedAt: promise, Assigned: true,
			AssignedAt: at(10 * time.Minute), Location: LocOffline, LocationAt: at(28 * time.Minute)},
			OnTrack, []Code{RiderOffline}},
		{"picked up, redis down", Input{Status: order.PickedUp, Now: t0.Add(30 * time.Minute), PromisedAt: promise, Assigned: true, Location: LocUnknown},
			OnTrack, []Code{LocationUnknown}},
		{"travel overrun and batched stops", Input{Status: order.PickedUp, Now: t0.Add(45 * time.Minute), PromisedAt: promise, Assigned: true,
			Location: LocFresh, PickedUpAt: at(25 * time.Minute), ExpectedDelivery: at(37 * time.Minute), StopsBefore: 1},
			Late, []Code{DeliveryTravelDelay, BatchedStopDelay}},
		{"batched stops while on track are not a delay", Input{Status: order.PickedUp, Now: t0.Add(30 * time.Minute), PromisedAt: promise, Assigned: true,
			Location: LocFresh, StopsBefore: 2, PredictedArrival: at(38 * time.Minute)},
			OnTrack, nil},
		{"late without cause", Input{Status: order.PickedUp, Now: t0.Add(41 * time.Minute), PromisedAt: promise, Assigned: true, Location: LocFresh},
			Late, []Code{InsufficientData}},
		{"delivered", Input{Status: order.Delivered, Now: t0.Add(90 * time.Minute), PromisedAt: promise}, Completed, nil},
		{"cancelled", Input{Status: order.Cancelled, Now: t0.Add(90 * time.Minute), PromisedAt: promise}, Cancelled, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Classify(c.in, Params{})
			if r.Assessment != c.assess || !eq(codes(r), c.want) {
				t.Fatalf("got %s %v, want %s %v", r.Assessment, codes(r), c.assess, c.want)
			}
			for i, x := range r.Reasons {
				if x.Primary != (i == 0) || x.Evidence == "" {
					t.Fatalf("reason %d primary/evidence wrong: %+v", i, x)
				}
			}
		})
	}
}

func TestLateArithmetic(t *testing.T) {
	r := Classify(Input{Status: order.Ready, Now: t0.Add(50 * time.Minute), PromisedAt: t0.Add(40 * time.Minute)}, Params{})
	if r.LateBySeconds == nil || *r.LateBySeconds != 600 {
		t.Fatalf("late_by = %v", r.LateBySeconds)
	}
}
