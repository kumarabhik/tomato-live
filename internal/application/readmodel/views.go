package readmodel

import (
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/domain/order"
)

// OrderRow is everything a store reads for one listed order. The service
// redacts it per role into an OrderSummary.
type OrderRow struct {
	ID             uuid.UUID
	Status         order.Status
	PaymentStatus  string
	Total          money.Amount
	Version        int64
	CustomerID     uuid.UUID
	RestaurantID   uuid.UUID
	RestaurantName string
	Pickup         orders.Point
	Dropoff        orders.Point
	Items          []orders.Item
	PromisedAt     time.Time
	PrepDueAt      *time.Time
	CreatedAt      time.Time
	PaidAt         *time.Time
	AcceptedAt     *time.Time
	ReadyAt        *time.Time
	PickedUpAt     *time.Time
	DeliveredAt    *time.Time
	CancelledAt    *time.Time
	CancelReason   *string
	// Assignment is the confirmed assignment (live ASSIGNED claim or the
	// claim released DELIVERED), as on GET /api/orders/{id}.
	Assignment *orders.Assignment
	// PendingOfferExpiresAt is set while a PENDING offer exists.
	PendingOfferExpiresAt *time.Time
}

// OrderSummary is one element of GET /api/orders. Fields a role has no need
// for are omitted (null): a restaurant never sees the customer id or the
// drop-off; a rider never sees the customer id; only restaurants and
// operators see whether an offer is pending.
type OrderSummary struct {
	ID                    uuid.UUID          `json:"id"`
	Status                order.Status       `json:"status"`
	PaymentStatus         string             `json:"payment_status"`
	Total                 money.Amount       `json:"total"`
	Version               int64              `json:"version"`
	RestaurantID          uuid.UUID          `json:"restaurant_id"`
	RestaurantName        string             `json:"restaurant_name"`
	CustomerID            *uuid.UUID         `json:"customer_id"`
	Items                 []orders.Item      `json:"items"`
	ItemCount             int                `json:"item_count"`
	Pickup                orders.Point       `json:"pickup"`
	Dropoff               *orders.Point      `json:"dropoff"`
	PromisedAt            time.Time          `json:"promised_at"`
	PrepDueAt             *time.Time         `json:"prep_due_at"`
	CreatedAt             time.Time          `json:"created_at"`
	PaidAt                *time.Time         `json:"paid_at"`
	AcceptedAt            *time.Time         `json:"accepted_at"`
	ReadyAt               *time.Time         `json:"ready_at"`
	PickedUpAt            *time.Time         `json:"picked_up_at"`
	DeliveredAt           *time.Time         `json:"delivered_at"`
	CancelledAt           *time.Time         `json:"cancelled_at"`
	CancelReason          *string            `json:"cancel_reason"`
	Assignment            *orders.Assignment `json:"assignment"`
	PendingOfferExpiresAt *time.Time         `json:"pending_offer_expires_at"`
}

// OrderPage is the GET /api/orders response.
type OrderPage struct {
	Orders     []OrderSummary `json:"orders"`
	NextCursor *string        `json:"next_cursor"`
	Limit      int            `json:"limit"`
	AsOf       time.Time      `json:"as_of"`
}

// Scope is the store-level filter derived from the verified principal.
type Scope struct {
	Role    order.Role
	ActorID uuid.UUID
}

// Point is a coordinate in API JSON.
type Point = orders.Point

// PresenceView is a rider's liveness from the latest Redis sample, judged
// against the Redis server clock (presence.Classify). UNKNOWN means there is
// no evidence (never pinged, or Redis lost it); it is never shown as offline.
type PresenceView struct {
	State             string   `json:"state"` // ONLINE, OFFLINE, UNKNOWN, UNAVAILABLE (Redis read failed)
	HeartbeatAgeS     *float64 `json:"heartbeat_age_seconds"`
	GoodFixAgeS       *float64 `json:"good_fix_age_seconds"`
	Position          *Point   `json:"position"`
	Dispatchable      bool     `json:"dispatchable"`
	NotDispatchableBy string   `json:"not_dispatchable_reason,omitempty"`
	SeedOnly          bool     `json:"seed_only"` // position is the evaluator seed, not a real ping
}

// SlotView is one physical capacity slot.
type SlotView struct {
	SlotNo  int        `json:"slot_no"`
	State   string     `json:"state"` // FREE, RESERVED (offer pending), ASSIGNED
	OrderID *uuid.UUID `json:"order_id"`
	ClaimID *uuid.UUID `json:"claim_id"`
}

// OfferView is a pending offer with its authoritative deadline.
type OfferView struct {
	OfferID        uuid.UUID `json:"offer_id"`
	OrderID        uuid.UUID `json:"order_id"`
	SlotNo         int       `json:"slot_no"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at"`
	ExpiresInS     float64   `json:"expires_in_seconds"` // from the database clock at as_of; <= 0 means expired
	RestaurantName string    `json:"restaurant_name"`
	Pickup         Point     `json:"pickup"`
	Dropoff        Point     `json:"dropoff"`
	ItemCount      int       `json:"item_count"`
	OrderStatus    string    `json:"order_status"`
}

// PlanInfo describes how the order entered the rider's route (P5).
type PlanInfo struct {
	Planner string         `json:"planner"` // baseline_fifo, or the proposal engine (exact, vroom)
	Outcome string         `json:"outcome"` // BASELINE, APPLIED, STALE_FIFO, INVALID_FIFO, PENDING
	Metrics map[string]any `json:"metrics,omitempty"`
}

// AssignmentView is one of the rider's live assignments.
type AssignmentView struct {
	OrderID        uuid.UUID  `json:"order_id"`
	AssignmentID   uuid.UUID  `json:"assignment_id"`
	OfferID        uuid.UUID  `json:"offer_id"`
	SlotNo         int        `json:"slot_no"`
	Status         string     `json:"status"`
	RestaurantName string     `json:"restaurant_name"`
	Pickup         Point      `json:"pickup"`
	Dropoff        Point      `json:"dropoff"`
	ItemCount      int        `json:"item_count"`
	AssignedAt     time.Time  `json:"assigned_at"`
	ReadyAt        *time.Time `json:"ready_at"`
	PickedUpAt     *time.Time `json:"picked_up_at"`
	PromisedAt     time.Time  `json:"promised_at"`
	Plan           PlanInfo   `json:"plan"`
}

// StopView is one active stop of the rider's authoritative plan.
type StopView struct {
	Position int       `json:"position"`
	Type     string    `json:"type"` // PICKUP, DROPOFF
	OrderID  uuid.UUID `json:"order_id"`
	Lat      float64   `json:"lat"`
	Lng      float64   `json:"lng"`
}

// RouteView is the rider's plan at one route_version.
type RouteView struct {
	Version int64      `json:"route_version"`
	Stops   []StopView `json:"stops"`
}

// SessionView is the rider's location session.
type SessionView struct {
	DurableEpoch int64  `json:"durable_epoch"`
	TokenEpoch   *int64 `json:"token_epoch"`   // epoch the caller's token is bound to; null for a legacy token
	SessionAware bool   `json:"session_aware"` // pings must carry seq when true
}

// RiderOverview is GET /api/riders/{id}/overview: the rider's own workspace.
type RiderOverview struct {
	RiderID     uuid.UUID        `json:"rider_id"`
	AsOf        time.Time        `json:"as_of"`
	Capacity    int              `json:"capacity"`
	FreeSlots   int              `json:"free_slots"`
	Presence    PresenceView     `json:"presence"`
	Session     SessionView      `json:"session"`
	Slots       []SlotView       `json:"slots"`
	Offers      []OfferView      `json:"offers"`
	Assignments []AssignmentView `json:"assignments"`
	Route       RouteView        `json:"route"`
}

// Geometry is a road route line, when a self-hosted routing engine exists.
type Geometry struct {
	Coordinates [][2]float64 // [lng, lat]
	DistanceM   float64
	DurationS   float64
}

// RouteGeometry labels the route line truthfully.
type RouteGeometry struct {
	Source      string       `json:"source"` // osrm, or none
	Reason      string       `json:"reason,omitempty"`
	Origin      string       `json:"origin,omitempty"` // rider_position or first_stop
	Coordinates [][2]float64 `json:"coordinates"`
	DistanceM   *float64     `json:"distance_m"`
	DurationS   *float64     `json:"duration_s"`
}

// RiderRoute is GET /api/riders/{id}/route.
type RiderRoute struct {
	RiderID  uuid.UUID     `json:"rider_id"`
	AsOf     time.Time     `json:"as_of"`
	Route    RouteView     `json:"route"`
	Position *Point        `json:"position"`
	Geometry RouteGeometry `json:"geometry"`
}

// RiderRow is what a store reads for one rider summary.
type RiderRow struct {
	RiderID        uuid.UUID
	CohortID       *uuid.UUID
	Capacity       int
	ServiceEnabled bool
	Reserved       int
	Assigned       int
	ActiveStops    int
	RouteVersion   int64
	ActiveOrders   []uuid.UUID
}

// RiderSummary is one element of GET /api/admin/riders.
type RiderSummary struct {
	RiderID        uuid.UUID    `json:"rider_id"`
	CohortID       *uuid.UUID   `json:"cohort_id"`
	Capacity       int          `json:"capacity"`
	Reserved       int          `json:"reserved_slots"`
	Assigned       int          `json:"assigned_slots"`
	FreeSlots      int          `json:"free_slots"`
	ServiceEnabled bool         `json:"service_enabled"`
	ActiveStops    int          `json:"active_stops"`
	RouteVersion   int64        `json:"route_version"`
	ActiveOrders   []uuid.UUID  `json:"active_order_ids"`
	Presence       PresenceView `json:"presence"`
}

// RiderPage is the GET /api/admin/riders response.
type RiderPage struct {
	Riders     []RiderSummary `json:"riders"`
	NextCursor *string        `json:"next_cursor"`
	Limit      int            `json:"limit"`
	AsOf       time.Time      `json:"as_of"`
}
