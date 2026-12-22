package order

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

var (
	cust = uuid.New()
	rest = uuid.New()
	rid  = uuid.New()
)

func snap(st Status, ps PaymentStatus) Snapshot {
	return Snapshot{ID: uuid.New(), CustomerID: cust, RestaurantID: rest, Status: st, PaymentStatus: ps}
}

func code(t *testing.T, err error) (Class, string) {
	t.Helper()
	var re *RuleError
	if !errors.As(err, &re) {
		t.Fatalf("want RuleError, got %v", err)
	}
	return re.Class, re.Code
}

func TestLegalTransitions(t *testing.T) {
	d, err := Decide(snap(Placed, PaymentPaid), Request{Target: Accepted, Role: RoleRestaurant, ActorID: rest})
	if err != nil || d.NoOp || d.To != Accepted || d.RefundApplied {
		t.Fatalf("paid accept: %+v %v", d, err)
	}
	d, err = Decide(snap(Accepted, PaymentPaid), Request{Target: Ready, Role: RoleRestaurant, ActorID: rest, DispatchAvailable: true})
	if err != nil || d.To != Ready {
		t.Fatalf("ready with dispatcher: %v", err)
	}
	s := snap(Ready, PaymentPaid)
	s.AssignedRiderID = &rid
	if d, err = Decide(s, Request{Target: PickedUp, Role: RoleRider, ActorID: rid}); err != nil || d.To != PickedUp {
		t.Fatalf("pickup: %v", err)
	}
	s.Status = PickedUp
	if d, err = Decide(s, Request{Target: Delivered, Role: RoleRider, ActorID: rid}); err != nil || d.To != Delivered {
		t.Fatalf("deliver: %v", err)
	}
}

func TestCancellationMatrix(t *testing.T) {
	for _, st := range []Status{Placed, Accepted, Ready} {
		for _, who := range []struct {
			r  Role
			id uuid.UUID
		}{{RoleCustomer, cust}, {RoleRestaurant, rest}, {RoleAdmin, uuid.New()}, {RoleSystem, uuid.Nil}} {
			for _, ps := range []PaymentStatus{PaymentPending, PaymentPaid} {
				if st != Placed && ps == PaymentPending {
					continue // unreachable: paid gate
				}
				d, err := Decide(snap(st, ps), Request{Target: Cancelled, Role: who.r, ActorID: who.id})
				if err != nil || d.To != Cancelled || d.RefundApplied != (ps == PaymentPaid) {
					t.Fatalf("%s cancel from %s/%s: %+v %v", who.r, st, ps, d, err)
				}
			}
		}
	}
	_, err := Decide(snap(PickedUp, PaymentPaid), Request{Target: Cancelled, Role: RoleCustomer, ActorID: cust})
	if _, c := code(t, err); c != "CANCEL_AFTER_PICKUP" {
		t.Fatal(c)
	}
	_, err = Decide(snap(Delivered, PaymentPaid), Request{Target: Cancelled, Role: RoleCustomer, ActorID: cust})
	if _, c := code(t, err); c != "ORDER_TERMINAL" {
		t.Fatal(c)
	}
	// Repeated cancellation is an idempotent no-op with no refund.
	d, err := Decide(snap(Cancelled, PaymentRefundPending), Request{Target: Cancelled, Role: RoleCustomer, ActorID: cust})
	if err != nil || !d.NoOp || d.RefundApplied {
		t.Fatalf("repeat cancel: %+v %v", d, err)
	}
}

func TestRejections(t *testing.T) {
	cases := []struct {
		name string
		s    Snapshot
		r    Request
		cls  Class
		code string
	}{
		{"accept unpaid", snap(Placed, PaymentPending), Request{Target: Accepted, Role: RoleRestaurant, ActorID: rest}, ClassConflict, "PAYMENT_REQUIRED"},
		{"ready without dispatcher", snap(Accepted, PaymentPaid), Request{Target: Ready, Role: RoleRestaurant, ActorID: rest}, ClassNotReady, "DISPATCH_NOT_READY"},
		{"skip to ready", snap(Placed, PaymentPaid), Request{Target: Ready, Role: RoleRestaurant, ActorID: rest, DispatchAvailable: true}, ClassConflict, "ILLEGAL_TRANSITION"},
		{"backwards", snap(Accepted, PaymentPaid), Request{Target: Accepted, Role: RoleRestaurant, ActorID: rest}, -1, ""},
		{"ready to accepted", snap(Ready, PaymentPaid), Request{Target: Accepted, Role: RoleRestaurant, ActorID: rest}, ClassConflict, "ILLEGAL_TRANSITION"},
		{"customer accepts", snap(Placed, PaymentPaid), Request{Target: Accepted, Role: RoleCustomer, ActorID: cust}, ClassForbidden, "FORBIDDEN"},
		{"admin accepts (no bypass)", snap(Placed, PaymentPaid), Request{Target: Accepted, Role: RoleAdmin, ActorID: uuid.New()}, ClassForbidden, "FORBIDDEN"},
		{"other restaurant", snap(Placed, PaymentPaid), Request{Target: Accepted, Role: RoleRestaurant, ActorID: uuid.New()}, ClassNotFound, "NOT_FOUND"},
		{"other customer", snap(Placed, PaymentPaid), Request{Target: Cancelled, Role: RoleCustomer, ActorID: uuid.New()}, ClassNotFound, "NOT_FOUND"},
		{"unassigned rider", snap(Ready, PaymentPaid), Request{Target: PickedUp, Role: RoleRider, ActorID: rid}, ClassNotFound, "NOT_FOUND"},
		{"delivered terminal", snap(Delivered, PaymentPaid), Request{Target: Accepted, Role: RoleRestaurant, ActorID: rest}, ClassConflict, "ORDER_TERMINAL"},
		{"restaurant marks pickup", snap(Ready, PaymentPaid), Request{Target: PickedUp, Role: RoleRestaurant, ActorID: rest}, ClassForbidden, "FORBIDDEN"},
	}
	for _, c := range cases {
		d, err := Decide(c.s, c.r)
		if c.cls == -1 {
			if err != nil || !d.NoOp {
				t.Fatalf("%s: same state must be a no-op: %+v %v", c.name, d, err)
			}
			continue
		}
		cls, cd := code(t, err)
		if cls != c.cls || cd != c.code {
			t.Fatalf("%s: got %d/%s want %d/%s", c.name, cls, cd, c.cls, c.code)
		}
	}
	// A rider who is assigned but not the current one cannot pick up.
	other := uuid.New()
	s := snap(Ready, PaymentPaid)
	s.AssignedRiderID = &other
	if _, err := Decide(s, Request{Target: PickedUp, Role: RoleRider, ActorID: rid}); err == nil {
		t.Fatal("non-current rider pickup")
	}
}

func TestParseTarget(t *testing.T) {
	for in, want := range map[string]Status{"accepted": Accepted, " Ready ": Ready, "picked_up": PickedUp, "CANCELLED": Cancelled} {
		if got, ok := ParseTarget(in); !ok || got != want {
			t.Fatalf("%q -> %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"PLACED", "ASSIGNED", "", "canceled", "DELIVER"} {
		if _, ok := ParseTarget(in); ok {
			t.Fatalf("%q should be invalid", in)
		}
	}
}
