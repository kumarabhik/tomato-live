// Package tracking builds the authorized live view of one order: canonical
// status and version, the current assignment, the assigned rider's latest
// trustworthy position and the stop-aware ETA (design §10, §11; ROADMAP
// P2-01, P2-02, P2-04). It is read-only and takes no business locks.
//
// Privacy fence (I11/I17): a rider position is attached only when (1) the
// order's committed view shows an ACTIVE assignment, (2) the position is read
// for exactly that rider, and (3) the rider's plan, read after the position,
// still holds an active stop of this order for exactly that claim. Claims are
// never reactivated once released, so the claim was live for the whole
// interval in which the position was read. A revoked, superseded or ended
// assignment therefore never leaks a location.
package tracking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/presence"
)

// PlanStop is one active stop with the claim it belongs to.
type PlanStop struct {
	OrderID uuid.UUID
	ClaimID uuid.UUID
	Kind    eta.StopKind
	Point   geo.Point
}

// Plan is a rider's active plan at one route_version.
type Plan struct {
	RouteVersion int64
	Stops        []PlanStop
}

// PublicEvent is a customer-visible order event, reduced to safe fields.
type PublicEvent struct {
	Version       int64     `json:"version"`
	Type          string    `json:"type"`
	Status        string    `json:"status,omitempty"`
	PaymentStatus string    `json:"payment_status,omitempty"`
	OccurredAt    time.Time `json:"occurred_at"`
}

// TimelineEvent is a committed event (any visibility) with a reduced payload.
type TimelineEvent struct {
	Seq           int64          `json:"event_seq"`
	PublicVersion *int64         `json:"public_version"`
	Type          string         `json:"type"`
	Detail        map[string]any `json:"detail"`
	OccurredAt    time.Time      `json:"occurred_at"`
}

// DispatchEvidence summarises recorded dispatch attempts.
type DispatchEvidence struct {
	OffersTotal, OffersExpired, OffersDeclined, OffersPending int
	LastOfferAt                                               *time.Time
	NoCandidate                                               bool       // current generation's latest deferral found no eligible rider
	NoCandidateAt                                             *time.Time // when that deferral was recorded
	OfflineRevokes                                            int        // claims released as OFFLINE_REVOKED
	LastRevokeAt                                              *time.Time
}

// ActiveOrder is a customer's non-terminal order (support order resolution).
type ActiveOrder struct {
	OrderID   uuid.UUID    `json:"order_id"`
	Status    order.Status `json:"status"`
	CreatedAt time.Time    `json:"created_at"`
}

// Prediction is one ETA snapshot for later evaluation (never read back by
// dispatch or the API).
type Prediction struct {
	OrderID     uuid.UUID
	Status      string
	Method      string
	ETASeconds  int64
	ArrivalAt   time.Time
	PromisedAt  time.Time
	LocationAt  *time.Time
	StopsBefore int
}

// Store is the read side in PostgreSQL.
type Store interface {
	Plan(ctx context.Context, riderID uuid.UUID) (Plan, error)
	VisibleEvents(ctx context.Context, orderID uuid.UUID, after int64, limit int) ([]PublicEvent, error)
	Timeline(ctx context.Context, orderID uuid.UUID, limit int) ([]TimelineEvent, error)
	DispatchEvidence(ctx context.Context, orderID uuid.UUID) (DispatchEvidence, error)
	Predict(ctx context.Context, p Prediction) error
	// ActiveOrders lists the customer's non-terminal orders, newest first.
	ActiveOrders(ctx context.Context, customerID uuid.UUID, limit int) ([]ActiveOrder, error)
}

// Orders authorizes and reads the canonical order (orders.Service).
type Orders interface {
	Get(ctx context.Context, p orders.Principal, id uuid.UUID) (orders.View, error)
}

// Presence reads rider samples (Redis) and the Redis server time in ms.
type Presence interface {
	Samples(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error)
}

// Router is the optional road-aware leg provider (OSRM). Errors fall back to
// the deterministic heuristic.
type Router interface {
	Name() string
	Legs(ctx context.Context, points []geo.Point) ([]int64, error)
}

// Logger is the minimal logging port.
type Logger interface {
	Warn(msg string, args ...any)
}

// Service builds tracking snapshots.
type Service struct {
	Orders   Orders
	Store    Store
	Presence Presence
	Router   Router // optional
	ETA      eta.Params
	Log      Logger
	// RecordPredictions enables best-effort prediction snapshots.
	RecordPredictions bool
	// Now is the clock for ETA arithmetic (default time.Now). Location ages
	// use the Redis server clock carried in the sample.
	Now func() time.Time
}

// OrderStatus is the canonical, customer-safe order state.
type OrderStatus struct {
	OrderID       uuid.UUID     `json:"order_id"`
	Status        order.Status  `json:"status"`
	Version       int64         `json:"version"`
	PaymentStatus string        `json:"payment_status"`
	Assignment    *AssignmentID `json:"assignment"`
	PromisedAt    time.Time     `json:"promised_at"`
	ServerTime    time.Time     `json:"server_time"`
	// ChangedAt is the DB time of the latest public change visible in the
	// view (status timestamps, assignment); never serialized (observability:
	// live-frame delivery lag).
	ChangedAt *time.Time `json:"-"`
}

// AssignmentID is the current assignment's public identity.
type AssignmentID struct {
	AssignmentID uuid.UUID `json:"assignment_id"`
	RiderID      uuid.UUID `json:"assigned_rider_id"`
	Active       bool      `json:"active"`
}

// RiderLocation is the assigned rider's last trustworthy position.
type RiderLocation struct {
	OrderID      uuid.UUID `json:"order_id"`
	AssignmentID uuid.UUID `json:"assignment_id"`
	Lat          float64   `json:"lat"`
	Lng          float64   `json:"lng"`
	ObservedAt   time.Time `json:"observed_at"`
	Stale        bool      `json:"stale"`
}

// Snapshot is one consistent authorized view.
type Snapshot struct {
	Order    OrderStatus
	Location *RiderLocation // nil unless fenced to the current assignment
	State    eta.LocationState
	ETA      eta.Result
	// RiderID is the current assignment's rider (for subscriptions); never
	// serialized.
	RiderID *uuid.UUID
	// PresenceErr is true when Redis could not be read (location UNKNOWN).
	PresenceErr bool
}

// Terminal reports whether no further updates will follow.
func (s Snapshot) Terminal() bool { return s.Order.Status.Terminal() }

// ErrUnavailable wraps a database failure: callers must not guess facts.
var ErrUnavailable = errors.New("tracking data unavailable")

// Snapshot returns the authorized live view. orders.Get enforces ownership
// (customer owner or admin; anything else is a 404 without existence leak).
func (s *Service) Snapshot(ctx context.Context, p orders.Principal, id uuid.UUID) (Snapshot, error) {
	v, err := s.Orders.Get(ctx, p, id)
	if err != nil {
		return Snapshot{}, err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	snap := Snapshot{Order: OrderStatus{OrderID: v.ID, Status: v.Status, Version: v.Version, PaymentStatus: v.PaymentStatus,
		PromisedAt: v.PromisedAt.UTC(), ServerTime: now().UTC()}, State: eta.LocationUnknown}
	if v.Assignment != nil {
		snap.Order.Assignment = &AssignmentID{AssignmentID: v.Assignment.AssignmentID, RiderID: v.Assignment.RiderID, Active: v.Assignment.Active}
	}
	snap.Order.ChangedAt = latestChange(v)
	in := eta.Input{OrderID: v.ID, Status: v.Status, Now: snap.Order.ServerTime, PromisedAt: v.PromisedAt, PrepDueAt: v.PrepDueAt,
		Pickup: geo.Point{Lat: v.Pickup.Lat, Lng: v.Pickup.Lng}, Dropoff: geo.Point{Lat: v.Dropoff.Lat, Lng: v.Dropoff.Lng},
		Location: eta.LocationUnknown}
	live := v.Assignment != nil && v.Assignment.Active && (v.Status == order.Ready || v.Status == order.PickedUp)
	if live {
		a := *v.Assignment
		rider := a.RiderID
		snap.RiderID = &rider
		smp, nowMS, perr := s.Presence.Samples(ctx, []uuid.UUID{rider})
		var state eta.LocationState = eta.LocationUnknown
		var fix *eta.Fix
		if perr != nil {
			snap.PresenceErr = true // Redis down: UNKNOWN, never offline
		} else {
			state, fix = eta.LocationFrom(smp[rider], nowMS)
		}
		plan, err := s.Store.Plan(ctx, rider) // read AFTER the position (fence)
		if err != nil {
			return Snapshot{}, fmt.Errorf("%w: plan: %v", ErrUnavailable, err)
		}
		fenced := false
		stops := make([]eta.Stop, 0, len(plan.Stops))
		for _, st := range plan.Stops {
			if st.OrderID == v.ID && st.ClaimID == a.AssignmentID {
				fenced = true
			}
			stops = append(stops, eta.Stop{OrderID: st.OrderID, Kind: st.Kind, Point: st.Point})
		}
		if fenced {
			in.Assigned, in.Location, in.Fix, in.Stops = true, state, fix, stops
			snap.State = state
			if fix != nil && (state == eta.LocationFresh || state == eta.LocationStale) {
				snap.Location = &RiderLocation{OrderID: v.ID, AssignmentID: a.AssignmentID, Lat: fix.Point.Lat, Lng: fix.Point.Lng,
					ObservedAt: fix.ObservedAt, Stale: state != eta.LocationFresh}
			}
			if state == eta.LocationFresh && s.Router != nil {
				if pts, _, _, ok := eta.Path(fix.Point, stops, v.ID, s.ETA); ok {
					if legs, err := s.Router.Legs(ctx, pts); err == nil {
						in.Legs, in.Method = legs, s.Router.Name()
					} else if s.Log != nil {
						s.Log.Warn("routing provider failed; heuristic ETA used", "provider", s.Router.Name(), "err", err)
					}
				}
			}
		} else {
			// The plan no longer holds this claim: the assignment ended
			// between the two reads. Show no position; the next status
			// event carries the new canonical state.
			snap.RiderID = nil
		}
	}
	snap.ETA = eta.Estimate(in, s.ETA)
	if s.RecordPredictions && snap.ETA.ETASeconds != nil && !snap.Order.Status.Terminal() {
		pr := Prediction{OrderID: v.ID, Status: string(v.Status), Method: snap.ETA.Method, ETASeconds: *snap.ETA.ETASeconds,
			ArrivalAt: *snap.ETA.ArrivalAt, PromisedAt: v.PromisedAt, LocationAt: snap.ETA.LocationAt, StopsBefore: snap.ETA.StopsBefore}
		if err := s.Store.Predict(ctx, pr); err != nil && s.Log != nil {
			s.Log.Warn("eta prediction snapshot not recorded", "err", err)
		}
	}
	return snap, nil
}

// Replay returns visible events after version (bounded).
func (s *Service) Replay(ctx context.Context, id uuid.UUID, after int64, limit int) ([]PublicEvent, error) {
	return s.Store.VisibleEvents(ctx, id, after, limit)
}

// Bus delivers best-effort change signals (Redis Pub/Sub via one hub per
// process). Signals carry no data and may be lost or duplicated; consumers
// always re-read the canonical state.
type Bus interface {
	Watch(orderID uuid.UUID) Watcher
	Healthy() bool
}

// Watcher is one stream's coalescing signal channel.
type Watcher interface {
	C() <-chan struct{}
	// Follow switches the followed rider (nil: none).
	Follow(rider *uuid.UUID)
	Close()
}

// latestChange is the newest status or assignment timestamp of the view.
func latestChange(v orders.View) *time.Time {
	latest := v.CreatedAt
	for _, t := range []*time.Time{v.PaidAt, v.AcceptedAt, v.ReadyAt, v.PickedUpAt, v.DeliveredAt, v.CancelledAt} {
		if t != nil && t.After(latest) {
			latest = *t
		}
	}
	if v.Assignment != nil && v.Assignment.AssignedAt.After(latest) {
		latest = v.Assignment.AssignedAt
	}
	latest = latest.UTC()
	return &latest
}
