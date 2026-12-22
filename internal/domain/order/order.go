// Package order holds the pure order state machine (design §4). It has no
// HTTP, SQL or dispatch knowledge; callers supply a locked snapshot and get a
// decision back.
package order

import (
	"strings"

	"github.com/google/uuid"
)

// Status is the public order status. OFFERED/ASSIGNED are never statuses.
type Status string

const (
	Placed    Status = "PLACED"
	Accepted  Status = "ACCEPTED"
	Ready     Status = "READY"
	PickedUp  Status = "PICKED_UP"
	Delivered Status = "DELIVERED"
	Cancelled Status = "CANCELLED"
)

// Terminal reports DELIVERED or CANCELLED.
func (s Status) Terminal() bool { return s == Delivered || s == Cancelled }

// PaymentStatus tracks the applied receipt lifecycle, independent of Status.
type PaymentStatus string

const (
	PaymentPending       PaymentStatus = "PENDING"
	PaymentPaid          PaymentStatus = "PAID"
	PaymentRefundPending PaymentStatus = "REFUND_PENDING"
	PaymentRefunded      PaymentStatus = "REFUNDED"
)

// Role of the actor requesting a change. "system" is the durable timer worker.
type Role string

const (
	RoleCustomer   Role = "customer"
	RoleRestaurant Role = "restaurant"
	RoleRider      Role = "rider"
	RoleAdmin      Role = "admin"
	RoleSystem     Role = "system"
)

// ParseTarget normalises a requested status (trim, upper-case). Only the five
// reachable targets are valid.
func ParseTarget(s string) (Status, bool) {
	t := Status(strings.ToUpper(strings.TrimSpace(s)))
	switch t {
	case Accepted, Ready, PickedUp, Delivered, Cancelled:
		return t, true
	}
	return "", false
}

// Snapshot is the order state read under the order row lock.
type Snapshot struct {
	ID            uuid.UUID
	CustomerID    uuid.UUID
	RestaurantID  uuid.UUID
	Status        Status
	PaymentStatus PaymentStatus
	// AssignedRiderID is the rider of the order's confirmed assignment: the
	// live ASSIGNED claim, or after delivery the claim released DELIVERED
	// (historical, so a delivered rider can still read and replay). Nil when
	// unassigned, cancelled or revoked.
	AssignedRiderID *uuid.UUID
	// AssignmentID and AssignedOfferID identify that claim and its offer.
	AssignmentID    *uuid.UUID
	AssignedOfferID *uuid.UUID
	// AssignmentActive is true only for a live ASSIGNED claim.
	AssignmentActive bool
}

// Request is a requested transition.
type Request struct {
	Target  Status
	Role    Role
	ActorID uuid.UUID
	// DispatchAvailable is false until the P1 dispatcher is installed; READY
	// then answers DISPATCH_NOT_READY instead of pretending dispatch works.
	DispatchAvailable bool
	// Optional rider fence (A12): when supplied, must name the current
	// assignment (claim) and/or its offer, or the request is 409
	// ASSIGNMENT_ENDED. Status-only requests (evaluator) skip the fence.
	AssignmentID *uuid.UUID
	OfferID      *uuid.UUID
}

// Class says how a rule error is surfaced.
type Class int

const (
	ClassNotFound Class = iota
	ClassForbidden
	ClassConflict
	ClassNotReady
)

// RuleError is a rejected transition with a stable code.
type RuleError struct {
	Class   Class
	Code    string
	Message string
}

func (e *RuleError) Error() string { return e.Code + ": " + e.Message }

func ruleErr(c Class, code, msg string) *RuleError {
	return &RuleError{Class: c, Code: code, Message: msg}
}

// Decision is the effect to apply atomically.
type Decision struct {
	NoOp          bool // same-state retry by an authorized actor: no effects
	From, To      Status
	RefundApplied bool   // cancelling a paid order refunds its applied receipt
	EventType     string // public timeline event type
}

// Visible reports whether the actor may see the order at all. Non-visible
// orders are reported as not found to avoid leaking existence.
func Visible(s Snapshot, role Role, actor uuid.UUID) bool {
	switch role {
	case RoleAdmin, RoleSystem:
		return true
	case RoleCustomer:
		return s.CustomerID == actor
	case RoleRestaurant:
		return s.RestaurantID == actor
	case RoleRider:
		return s.AssignedRiderID != nil && *s.AssignedRiderID == actor
	}
	return false
}

// mayTarget is the role permission matrix (design §3.3).
func mayTarget(role Role, t Status) bool {
	switch role {
	case RoleCustomer, RoleAdmin, RoleSystem:
		return t == Cancelled
	case RoleRestaurant:
		return t == Accepted || t == Ready || t == Cancelled
	case RoleRider:
		return t == PickedUp || t == Delivered
	}
	return false
}

// Decide applies the state machine to a locked snapshot.
func Decide(s Snapshot, r Request) (Decision, error) {
	if !Visible(s, r.Role, r.ActorID) {
		return Decision{}, ruleErr(ClassNotFound, "NOT_FOUND", "No such order.")
	}
	if !mayTarget(r.Role, r.Target) {
		return Decision{}, ruleErr(ClassForbidden, "FORBIDDEN", "This role may not move an order to "+string(r.Target)+".")
	}
	if r.Role == RoleRider && !fenceMatches(s, r) {
		return Decision{}, ruleErr(ClassConflict, "ASSIGNMENT_ENDED", "The assignment or offer named in the request is not the current one.")
	}
	if s.Status == r.Target {
		return Decision{NoOp: true, From: s.Status, To: s.Status}, nil
	}
	d := Decision{From: s.Status, To: r.Target, EventType: "status_" + strings.ToLower(string(r.Target))}
	switch {
	case s.Status.Terminal():
		return Decision{}, ruleErr(ClassConflict, "ORDER_TERMINAL", "The order is already "+string(s.Status)+".")
	case r.Target == Cancelled:
		if s.Status == PickedUp {
			return Decision{}, ruleErr(ClassConflict, "CANCEL_AFTER_PICKUP", "Orders cannot be cancelled after pickup.")
		}
		d.RefundApplied = s.PaymentStatus == PaymentPaid
		return d, nil
	case s.Status == Placed && r.Target == Accepted:
		if s.PaymentStatus != PaymentPaid {
			return Decision{}, ruleErr(ClassConflict, "PAYMENT_REQUIRED", "The order cannot be accepted before payment succeeds.")
		}
		return d, nil
	case s.Status == Accepted && r.Target == Ready:
		if !r.DispatchAvailable {
			return Decision{}, ruleErr(ClassNotReady, "DISPATCH_NOT_READY", "READY requires the dispatcher, which is not installed yet; the order was not changed.")
		}
		return d, nil
	case (s.Status == Ready && r.Target == PickedUp) || (s.Status == PickedUp && r.Target == Delivered):
		if !s.AssignmentActive || s.AssignedRiderID == nil || *s.AssignedRiderID != r.ActorID {
			return Decision{}, ruleErr(ClassConflict, "NO_ACTIVE_ASSIGNMENT", "Only the currently assigned rider may do this.")
		}
		return d, nil
	}
	return Decision{}, ruleErr(ClassConflict, "ILLEGAL_TRANSITION", "Cannot move an order from "+string(s.Status)+" to "+string(r.Target)+".")
}

// fenceMatches reports whether the optional ids in r name the snapshot's
// current assignment.
func fenceMatches(s Snapshot, r Request) bool {
	same := func(want, have *uuid.UUID) bool { return want == nil || (have != nil && *want == *have) }
	return same(r.AssignmentID, s.AssignmentID) && same(r.OfferID, s.AssignedOfferID)
}
