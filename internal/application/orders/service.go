package orders

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/domain/order"
)

// Point is the JSON shape of a coordinate.
type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// View is the order representation returned by create, get and status. The
// evaluator requires id, status and total; the rest is documented in OpenAPI.
type View struct {
	ID                  uuid.UUID    `json:"id"`
	Status              order.Status `json:"status"`
	Total               money.Amount `json:"total"`
	PaymentStatus       string       `json:"payment_status"`
	Assignment          *Assignment  `json:"assignment"` // null unless a confirmed assignment exists
	Version             int64        `json:"version"`
	CustomerID          uuid.UUID    `json:"customer_id"`
	RestaurantID        uuid.UUID    `json:"restaurant_id"`
	Pickup              Point        `json:"pickup"`
	Dropoff             Point        `json:"dropoff"`
	DropoffSource       string       `json:"dropoff_source"`
	Items               []Item       `json:"items"`
	PrepEstimateSeconds int          `json:"prep_estimate_seconds"`
	PromisedAt          time.Time    `json:"promised_at"`
	PrepDueAt           *time.Time   `json:"prep_due_at"`
	CreatedAt           time.Time    `json:"created_at"`
	PaidAt              *time.Time   `json:"paid_at"`
	AcceptedAt          *time.Time   `json:"accepted_at"`
	ReadyAt             *time.Time   `json:"ready_at"`
	PickedUpAt          *time.Time   `json:"picked_up_at"`
	DeliveredAt         *time.Time   `json:"delivered_at"`
	CancelledAt         *time.Time   `json:"cancelled_at"`
	CancelReason        *string      `json:"cancel_reason"`
	snapshot            order.Snapshot
}

// Snapshot returns the authorization-relevant state the view was built from.
func (v View) Snapshot() order.Snapshot { return v.snapshot }

// WithSnapshot is used by store adapters to attach the authorization state.
func (v View) WithSnapshot(s order.Snapshot) View { v.snapshot = s; return v }

// Assignment is the order's confirmed rider assignment (P1-11). Active is
// false after delivery (historical); cancelled or revoked assignments are not
// shown (null).
type Assignment struct {
	AssignmentID uuid.UUID `json:"assignment_id"`
	OfferID      uuid.UUID `json:"offer_id"`
	RiderID      uuid.UUID `json:"rider_id"`
	AssignedAt   time.Time `json:"assigned_at"`
	Active       bool      `json:"active"`
}

// CreateInput is everything the store needs to create an order atomically.
type CreateInput struct {
	OrderID      uuid.UUID
	CustomerID   uuid.UUID
	IdemKey      string
	Hash         string
	Order        Normalized
	PrepEstimate time.Duration
	// Promise computes promised_at from the DB clock read inside the tx.
	Promise func(created time.Time) time.Time
	// AutoCancelUnpaidAfter > 0 enqueues the durable unpaid-expiry job.
	AutoCancelUnpaidAfter time.Duration
	// Render produces the stored 201 body from the created view.
	Render func(View) ([]byte, error)
}

// CreateResult is the (possibly replayed) create response.
type CreateResult struct {
	Status   int
	Body     []byte
	Replayed bool
}

// TransitionMeta describes who asked and why (event payload, cancel reason).
type TransitionMeta struct {
	Role   order.Role
	Reason string
	// AutoCancelUnacceptedAfter is not used by transitions; payments own it.
}

// ErrIdempotencyConflict means the key was used with a different payload.
var ErrIdempotencyConflict = errors.New("idempotency key reused with a different request")

// ErrNotFound is returned by stores for a missing order/restaurant.
var ErrNotFound = errors.New("not found")

// DecideFunc evaluates a locked snapshot.
type DecideFunc func(order.Snapshot) (order.Decision, error)

// Store is the persistence port for orders (implemented in postgres).
type Store interface {
	// CreateContext loads trusted server data for normalization.
	CreateContext(ctx context.Context, customerID, restaurantID uuid.UUID) (Context, error)
	Create(ctx context.Context, in CreateInput) (CreateResult, error)
	Get(ctx context.Context, id uuid.UUID) (View, error)
	// Transition locks the order row, calls decide and applies the decision
	// (state, timestamps, events, refund + job) in one transaction.
	Transition(ctx context.Context, id uuid.UUID, decide DecideFunc, meta TransitionMeta) (View, order.Decision, error)
}

// Config holds order policy.
type Config struct {
	EvalMode              bool
	ETA                   eta.Params
	AutoCancelUnpaidAfter time.Duration // 0 = disabled
	// DispatchAvailable is false until the P1 dispatcher is wired.
	DispatchAvailable bool
}

// Principal is the authenticated caller.
type Principal struct {
	ID   uuid.UUID
	Role order.Role
}

// Service implements the order use cases.
type Service struct {
	Store Store
	Cfg   Config
	Log   *slog.Logger
}

// ValidIdempotencyKey checks the Idempotency-Key header value: 1..255 visible
// ASCII characters (space allowed inside).
func ValidIdempotencyKey(k string) bool {
	if len(k) == 0 || len(k) > 255 || strings.TrimSpace(k) != k {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x20 || k[i] > 0x7e {
			return false
		}
	}
	return true
}

// Create validates and creates an order, or replays the stored response for a
// repeated (customer, key, canonical payload).
func (s *Service) Create(ctx context.Context, customerID uuid.UUID, key string, body []byte) (CreateResult, error) {
	if !ValidIdempotencyKey(key) {
		return CreateResult{}, apperr.New(apperr.KindInvalid, "IDEMPOTENCY_KEY_REQUIRED",
			"Idempotency-Key header is required: 1-255 printable ASCII characters.")
	}
	parsed, err := Parse(body, s.Cfg.EvalMode)
	if err != nil {
		return CreateResult{}, err
	}
	octx, err := s.Store.CreateContext(ctx, customerID, parsed.RestaurantID)
	if errors.Is(err, ErrNotFound) {
		return CreateResult{}, apperr.New(apperr.KindUnprocessable, "UNKNOWN_RESTAURANT", "restaurant_id does not identify a restaurant.").
			WithDetails(map[string]any{"field": "restaurant_id"})
	}
	if err != nil {
		return CreateResult{}, err
	}
	n, err := Resolve(parsed, octx, s.Cfg.EvalMode)
	if err != nil {
		return CreateResult{}, err
	}
	if n.ItemsDiscrepant && s.Log != nil {
		// Aggregate signal only; no amounts or identities logged.
		s.Log.InfoContext(ctx, "order total differs from priced items (eval: supplied total authoritative)")
	}
	params := s.Cfg.ETA
	res, err := s.Store.Create(ctx, CreateInput{
		OrderID: uuid.New(), CustomerID: customerID, IdemKey: key, Hash: n.Hash(), Order: n,
		PrepEstimate:          params.PrepEstimate,
		Promise:               func(created time.Time) time.Time { return eta.Promise(created, n.Pickup, n.Dropoff, params) },
		AutoCancelUnpaidAfter: s.Cfg.AutoCancelUnpaidAfter,
		Render:                func(v View) ([]byte, error) { return json.Marshal(v) },
	})
	if errors.Is(err, ErrIdempotencyConflict) {
		return CreateResult{}, apperr.New(apperr.KindConflict, "IDEMPOTENCY_KEY_CONFLICT",
			"This Idempotency-Key was already used with a different request.")
	}
	return res, err
}

var errOrderNotFound = apperr.New(apperr.KindNotFound, "NOT_FOUND", "No such order.")

// Get returns the order if the principal may see it; otherwise 404 (no
// existence leak).
func (s *Service) Get(ctx context.Context, p Principal, id uuid.UUID) (View, error) {
	v, err := s.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return View{}, errOrderNotFound
	}
	if err != nil {
		return View{}, err
	}
	if !order.Visible(v.Snapshot(), p.Role, p.ID) {
		return View{}, errOrderNotFound
	}
	if p.Role == order.RoleAdmin && s.Log != nil {
		s.Log.InfoContext(ctx, "audit: admin order read", "actor_id", p.ID.String(), "order_id", id.String())
	}
	return v, nil
}

// StatusRequest is a parsed status-change body.
type StatusRequest struct {
	Target       order.Status
	Reason       string
	AssignmentID *uuid.UUID
	OfferID      *uuid.UUID
}

// ParseStatus parses {"status": "..."}; in eval mode new_status/newStatus are
// accepted aliases and must agree (A11).
func ParseStatus(body []byte, evalMode bool) (StatusRequest, error) {
	m, err := decodeObject(body)
	if err != nil {
		return StatusRequest{}, err
	}
	known := map[string]bool{"status": true, "reason": true, "assignment_id": true, "offer_id": true}
	keys := []string{"status"}
	if evalMode {
		keys = append(keys, "new_status", "newStatus")
	} else {
		for k := range m {
			if !known[k] {
				return StatusRequest{}, apperr.Invalid(k, "unknown field "+k)
			}
		}
	}
	parseStr := func(field string, raw json.RawMessage) (string, error) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", apperr.Invalid(field, field+" must be a string")
		}
		return s, nil
	}
	tgt, _, err := pick(m, keys, func(f string, raw json.RawMessage) (order.Status, error) {
		s, err := parseStr(f, raw)
		if err != nil {
			return "", err
		}
		t, ok := order.ParseTarget(s)
		if !ok {
			return "", apperr.New(apperr.KindInvalid, "INVALID_STATUS",
				"status must be one of ACCEPTED, READY, PICKED_UP, DELIVERED, CANCELLED").WithDetails(map[string]any{"field": f})
		}
		return t, nil
	}, func(a, b order.Status) bool { return a == b })
	if err != nil {
		return StatusRequest{}, err
	}
	if tgt == nil {
		return StatusRequest{}, apperr.Invalid("status", "status is required")
	}
	out := StatusRequest{Target: *tgt}
	if raw, ok := m["reason"]; ok && !isNull(raw) {
		r, err := parseStr("reason", raw)
		if err != nil {
			return StatusRequest{}, err
		}
		if len(r) > 200 {
			return StatusRequest{}, apperr.Invalid("reason", "reason must be at most 200 characters")
		}
		out.Reason = r
	}
	for _, f := range []string{"assignment_id", "offer_id"} {
		if raw, ok := m[f]; ok && !isNull(raw) {
			id, err := parseUUID(f, raw)
			if err != nil {
				return StatusRequest{}, err
			}
			if f == "assignment_id" {
				out.AssignmentID = &id
			} else {
				out.OfferID = &id
			}
		}
	}
	return out, nil
}

// MapRuleError converts a domain rule error into the API error.
func MapRuleError(err error) error {
	var re *order.RuleError
	if !errors.As(err, &re) {
		return err
	}
	kind := apperr.KindConflict
	switch re.Class {
	case order.ClassNotFound:
		kind = apperr.KindNotFound
	case order.ClassForbidden:
		kind = apperr.KindForbidden
	case order.ClassNotReady:
		kind = apperr.KindNotImplemented
	}
	e := apperr.New(kind, re.Code, re.Message)
	if re.Class == order.ClassNotReady {
		e = e.WithDetails(map[string]any{"roadmap_ticket": "P1-04"})
	}
	return e
}

// Transition applies a status change requested by a principal.
func (s *Service) Transition(ctx context.Context, p Principal, id uuid.UUID, req StatusRequest) (View, error) {
	reason := req.Reason
	if req.Target == order.Cancelled && reason == "" {
		reason = "cancelled_by_" + string(p.Role)
	}
	v, _, err := s.Store.Transition(ctx, id, func(snap order.Snapshot) (order.Decision, error) {
		return order.Decide(snap, order.Request{Target: req.Target, Role: p.Role, ActorID: p.ID, DispatchAvailable: s.Cfg.DispatchAvailable,
			AssignmentID: req.AssignmentID, OfferID: req.OfferID})
	}, TransitionMeta{Role: p.Role, Reason: reason})
	if errors.Is(err, ErrNotFound) {
		return View{}, errOrderNotFound
	}
	if err != nil {
		return View{}, MapRuleError(err)
	}
	if p.Role == order.RoleAdmin && s.Log != nil {
		s.Log.InfoContext(ctx, "audit: admin status change", "actor_id", p.ID.String(), "order_id", id.String(), "target", string(req.Target))
	}
	return v, nil
}

// AutoCancelKind selects the guarded system cancellation policy.
type AutoCancelKind int

const (
	AutoCancelUnpaid AutoCancelKind = iota
	AutoCancelUnaccepted
)

// AutoCancel is the durable timer handler. It only cancels when the guard
// still holds under the order lock: unpaid = PLACED + PENDING; unaccepted =
// PLACED + PAID. Otherwise it is a no-op (the order moved on).
func (s *Service) AutoCancel(ctx context.Context, id uuid.UUID, kind AutoCancelKind) error {
	reason := "auto_cancel_unpaid"
	if kind == AutoCancelUnaccepted {
		reason = "auto_cancel_unaccepted"
	}
	_, _, err := s.Store.Transition(ctx, id, func(snap order.Snapshot) (order.Decision, error) {
		guard := snap.Status == order.Placed && snap.PaymentStatus == order.PaymentPending
		if kind == AutoCancelUnaccepted {
			guard = snap.Status == order.Placed && snap.PaymentStatus == order.PaymentPaid
		}
		if !guard {
			return order.Decision{NoOp: true, From: snap.Status, To: snap.Status}, nil
		}
		return order.Decide(snap, order.Request{Target: order.Cancelled, Role: order.RoleSystem})
	}, TransitionMeta{Role: order.RoleSystem, Reason: reason})
	if errors.Is(err, ErrNotFound) {
		return nil // nothing to cancel
	}
	return err
}

// PointOf converts a domain point.
func PointOf(p geo.Point) Point { return Point{Lat: p.Lat, Lng: p.Lng} }
