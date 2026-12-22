package property_test

import (
	"math/rand"
	"testing"
)

type state string

const (
	placed    state = "PLACED"
	accepted  state = "ACCEPTED"
	ready     state = "READY"
	picked    state = "PICKED_UP"
	delivered state = "DELIVERED"
	cancelled state = "CANCELLED"
)

type order struct {
	status                   state
	paid                     bool
	offer, claim             bool
	slot                     int
	appliedReceipts, refunds int
}
type op int

const (
	pay op = iota
	restaurantAccept
	markReady
	offerOrder
	acceptOffer
	expireOffer
	cancelOrder
	pickup
	deliver
	extraPayment
	refundExtra
)

func apply(o *order, x op) bool {
	switch x {
	case pay:
		if o.paid {
			return false
		}
		o.paid = true
		return true
	case restaurantAccept:
		if o.status != placed || !o.paid {
			return false
		}
		o.status = accepted
		return true
	case markReady:
		if o.status != accepted {
			return false
		}
		o.status = ready
		return true
	case offerOrder:
		if o.status != ready || o.offer || o.claim {
			return false
		}
		o.offer = true
		o.claim = true
		o.slot = 1
		return true
	case acceptOffer:
		if o.status != ready || !o.offer || !o.claim {
			return false
		}
		o.offer = false
		o.status = ready
		return true
	case expireOffer:
		if !o.offer || !o.claim {
			return false
		}
		o.offer = false
		o.claim = false
		o.slot = 0
		return true
	case cancelOrder:
		if o.status == picked || o.status == delivered || o.status == cancelled {
			return false
		}
		o.status = cancelled
		o.offer = false
		o.claim = false
		o.slot = 0
		return true
	case pickup:
		if o.status != ready || !o.claim || o.offer {
			return false
		}
		o.status = picked
		return true
	case deliver:
		if o.status != picked || !o.claim {
			return false
		}
		o.status = delivered
		o.claim = false
		o.slot = 0
		return true
	case extraPayment:
		if o.appliedReceipts == 0 {
			return false
		}
		o.refunds++
		return true
	case refundExtra:
		if o.refunds == 0 {
			return false
		}
		return true
	}
	return false
}
func invariant(o order) bool {
	if o.status == delivered || o.status == cancelled {
		if o.claim || o.offer || o.slot != 0 {
			return false
		}
	}
	if o.status != placed && o.status != cancelled && !o.paid {
		return false
	}
	if o.offer && !o.claim {
		return false
	}
	if o.status == picked && (!o.claim || o.offer) {
		return false
	}
	if o.appliedReceipts > 1 {
		return false
	}
	return true
}

// This is a small executable reference model, not a claim about the backend.
// It catches illegal transition acceptance and preserves the failing seed and
// sequence if the model itself is changed incorrectly.
func TestRandomLegalAndIllegalSequencesPreserveReferenceInvariants(t *testing.T) {
	const seed int64 = 20261222
	r := rand.New(rand.NewSource(seed))
	ops := []op{pay, restaurantAccept, markReady, offerOrder, acceptOffer, expireOffer, cancelOrder, pickup, deliver, extraPayment, refundExtra}
	for sequence := 0; sequence < 2000; sequence++ {
		o := order{status: placed}
		for step := 0; step < 100; step++ {
			x := ops[r.Intn(len(ops))]
			before := o
			ok := apply(&o, x)
			if !ok {
				o = before
			}
			if !invariant(o) {
				t.Fatalf("seed=%d sequence=%d step=%d op=%d state=%+v", seed, sequence, step, x, o)
			}
			if o.status == delivered || o.status == cancelled {
				break
			}
		}
	}
}

func TestReferenceModelKnownLegalLifecycle(t *testing.T) {
	o := order{status: placed}
	for _, x := range []op{pay, restaurantAccept, markReady, offerOrder, acceptOffer, pickup, deliver} {
		if !apply(&o, x) {
			t.Fatalf("operation %d rejected", x)
		}
	}
	o.appliedReceipts = 1
	if !invariant(o) || o.status != delivered {
		t.Fatalf("bad lifecycle: %+v", o)
	}
}
