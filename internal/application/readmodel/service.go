package readmodel

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/presence"
)

// ErrNotFound is returned by stores for a missing rider.
var ErrNotFound = errors.New("not found")

// Workspace is the store's read of one rider's own state, taken in one
// read-only REPEATABLE READ snapshot so slots, offers, assignments and the
// route plan are mutually consistent.
type Workspace struct {
	AsOf         time.Time // database clock inside the snapshot
	Capacity     int
	DurableEpoch int64
	Slots        []SlotView
	Offers       []OfferView
	Assignments  []AssignmentView
	Route        RouteView
}

// Store is the read-only persistence port (postgres.ReadStore).
type Store interface {
	// ListOrders returns at most q.Limit+1 rows newest first (the extra row
	// only signals another page) and the database clock.
	ListOrders(ctx context.Context, scope Scope, q OrderQuery) ([]OrderRow, time.Time, error)
	Workspace(ctx context.Context, riderID uuid.UUID) (Workspace, error)
	Plan(ctx context.Context, riderID uuid.UUID) (RouteView, time.Time, error)
	// Riders returns at most q.Limit+1 riders ordered by id.
	Riders(ctx context.Context, q RiderQuery) ([]RiderRow, time.Time, error)
	// RiderIDs lists up to limit rider ids (for presence counts).
	RiderIDs(ctx context.Context, cohort *uuid.UUID, limit int) ([]uuid.UUID, error)
	// Overview fills every PostgreSQL-derived section of the overview.
	Overview(ctx context.Context, q OverviewQuery) (Overview, error)
}

// Presence reads rider samples and the Redis server clock (ms).
type Presence interface {
	Samples(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error)
}

// Router draws a road route through points (self-hosted OSRM). Optional.
type Router interface {
	Geometry(ctx context.Context, points []geo.Point) (Geometry, error)
}

// DelaySummarizer classifies active orders from recorded delay evidence
// (support.Service.DelaySummary). Optional.
type DelaySummarizer interface {
	Summary(ctx context.Context, limit int) (DelayView, error)
}

// Service implements the read use cases.
type Service struct {
	Store    Store
	Presence Presence
	Router   Router          // nil: no road geometry (labelled "none")
	Delay    DelaySummarizer // nil: delay section reported unavailable
	// Features is the read-only startup configuration shown to operators
	// (flag values only; never secrets).
	Features map[string]any
	Log      *slog.Logger
	// CursorKey signs page cursors (DeriveCursorKey of a server secret).
	// Empty: a random per-process key (cursors do not survive a restart).
	CursorKey []byte

	// DelayLimit bounds one delay classification run (default 200) and
	// DelayTTL caches it (default 15 s) so polling operators do not
	// multiply the work.
	DelayLimit int
	DelayTTL   time.Duration

	mu        sync.Mutex
	delayAt   time.Time
	delayView *DelayView
}

var (
	errForbidden     = apperr.New(apperr.KindForbidden, "FORBIDDEN", "This role may not read this resource.")
	errRiderNotFound = apperr.New(apperr.KindNotFound, "NOT_FOUND", "No such rider.")
)

func roleOf(p auth.Principal) order.Role { return order.Role(p.Role) }

func (s *Service) audit(ctx context.Context, p auth.Principal, what string, args ...any) {
	if s.Log == nil || roleOf(p) != order.RoleAdmin {
		return
	}
	s.Log.InfoContext(ctx, "audit: admin read", append([]any{"actor_id", p.ID.String(), "resource", what}, args...)...)
}

// ListOrders returns the caller's orders: a customer's own, a restaurant's
// own, a rider's confirmed assignments (current and delivered), or every
// order for an operator.
func (s *Service) ListOrders(ctx context.Context, p auth.Principal, q OrderQuery) (OrderPage, error) {
	role := roleOf(p)
	switch role {
	case order.RoleCustomer, order.RoleRestaurant, order.RoleRider, order.RoleAdmin:
	default:
		return OrderPage{}, errForbidden
	}
	if q.Cohort != nil && role != order.RoleAdmin {
		return OrderPage{}, errForbidden
	}
	if q.Limit < 1 || q.Limit > MaxOrderLimit {
		return OrderPage{}, apperr.Invalid("limit", "limit out of range")
	}
	cctx := cursorContext(endpointOrders, sortOrders, p, q.filterKey())
	if q.CursorToken != "" {
		pos, err := s.openCursor(cctx, q.CursorToken)
		if err != nil {
			return OrderPage{}, err
		}
		c, err := parseOrderPosition(pos)
		if err != nil {
			return OrderPage{}, err
		}
		q.Cursor = &c
	}
	rows, asOf, err := s.Store.ListOrders(ctx, Scope{Role: role, ActorID: p.ID}, q)
	if err != nil {
		return OrderPage{}, err
	}
	page := OrderPage{Orders: make([]OrderSummary, 0, len(rows)), Limit: q.Limit, AsOf: asOf.UTC()}
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
		last := rows[len(rows)-1]
		c := s.sealCursor(cctx, orderPosition(Cursor{CreatedAt: last.CreatedAt, ID: last.ID}))
		page.NextCursor = &c
	}
	for _, r := range rows {
		page.Orders = append(page.Orders, Redact(r, role))
	}
	s.audit(ctx, p, "orders", "count", len(page.Orders))
	return page, nil
}

// Redact projects a row for a role (see OrderSummary).
func Redact(r OrderRow, role order.Role) OrderSummary {
	o := OrderSummary{ID: r.ID, Status: r.Status, PaymentStatus: r.PaymentStatus, Total: r.Total, Version: r.Version,
		RestaurantID: r.RestaurantID, RestaurantName: r.RestaurantName, Items: r.Items, Pickup: r.Pickup,
		PromisedAt: r.PromisedAt, PrepDueAt: r.PrepDueAt, CreatedAt: r.CreatedAt, PaidAt: r.PaidAt, AcceptedAt: r.AcceptedAt,
		ReadyAt: r.ReadyAt, PickedUpAt: r.PickedUpAt, DeliveredAt: r.DeliveredAt, CancelledAt: r.CancelledAt,
		CancelReason: r.CancelReason, Assignment: r.Assignment}
	for _, it := range r.Items {
		o.ItemCount += it.Quantity
	}
	switch role {
	case order.RoleCustomer:
		id := r.CustomerID
		o.CustomerID = &id
		d := r.Dropoff
		o.Dropoff = &d
	case order.RoleRestaurant:
		o.PendingOfferExpiresAt = r.PendingOfferExpiresAt
	case order.RoleRider:
		d := r.Dropoff
		o.Dropoff = &d
	case order.RoleAdmin:
		id := r.CustomerID
		o.CustomerID = &id
		d := r.Dropoff
		o.Dropoff = &d
		o.PendingOfferExpiresAt = r.PendingOfferExpiresAt
	}
	if o.Items == nil {
		o.Items = []orders.Item{}
	}
	return o
}

// presenceView classifies one sample at the Redis clock.
func presenceView(sm presence.Sample, nowMS int64) PresenceView {
	v := PresenceView{State: string(presence.Classify(sm, nowMS))}
	if sm.Known && sm.HeartbeatMS > 0 {
		a := float64(nowMS-sm.HeartbeatMS) / 1000
		v.HeartbeatAgeS = &a
		pt := Point{Lat: sm.Lat, Lng: sm.Lng}
		v.Position = &pt
		v.SeedOnly = !sm.RealPing
	}
	if sm.Known && sm.GoodMS > 0 {
		a := float64(nowMS-sm.GoodMS) / 1000
		v.GoodFixAgeS = &a
	}
	ok, reason := presence.Dispatchable(sm, nowMS)
	v.Dispatchable = ok
	v.NotDispatchableBy = string(reason)
	return v
}

func unavailablePresence() PresenceView { return PresenceView{State: "UNAVAILABLE"} }

func (s *Service) samples(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]PresenceView, bool) {
	out := make(map[uuid.UUID]PresenceView, len(ids))
	if len(ids) == 0 {
		return out, true
	}
	if s.Presence == nil {
		return out, false
	}
	const chunk = 500
	for i := 0; i < len(ids); i += chunk {
		j := min(i+chunk, len(ids))
		sm, now, err := s.Presence.Samples(ctx, ids[i:j])
		if err != nil {
			if s.Log != nil {
				s.Log.WarnContext(ctx, "presence read failed; reported as UNAVAILABLE", "err", err)
			}
			return out, false
		}
		for id, v := range sm {
			out[id] = presenceView(v, now)
		}
	}
	return out, true
}

// RiderOverview is the rider's own workspace. Only the rider named in the
// path may read it (the transport also enforces this).
func (s *Service) RiderOverview(ctx context.Context, p auth.Principal, riderID uuid.UUID) (RiderOverview, error) {
	if roleOf(p) != order.RoleRider || p.ID != riderID {
		return RiderOverview{}, errForbidden
	}
	ws, err := s.Store.Workspace(ctx, riderID)
	if errors.Is(err, ErrNotFound) {
		return RiderOverview{}, errRiderNotFound
	}
	if err != nil {
		return RiderOverview{}, err
	}
	ov := RiderOverview{RiderID: riderID, AsOf: ws.AsOf.UTC(), Capacity: ws.Capacity, Slots: ws.Slots,
		Offers: ws.Offers, Assignments: ws.Assignments, Route: ws.Route,
		Session: SessionView{DurableEpoch: ws.DurableEpoch, TokenEpoch: p.SessionEpoch, SessionAware: p.SessionEpoch != nil}}
	for _, sl := range ws.Slots {
		if sl.State == "FREE" {
			ov.FreeSlots++
		}
	}
	if ov.Slots == nil {
		ov.Slots = []SlotView{}
	}
	if ov.Offers == nil {
		ov.Offers = []OfferView{}
	}
	if ov.Assignments == nil {
		ov.Assignments = []AssignmentView{}
	}
	if ov.Route.Stops == nil {
		ov.Route.Stops = []StopView{}
	}
	pv, ok := s.samples(ctx, []uuid.UUID{riderID})
	if v, found := pv[riderID]; ok && found {
		ov.Presence = v
	} else {
		ov.Presence = unavailablePresence()
	}
	return ov, nil
}

// RiderRoute returns the rider's authoritative stop plan and, when a
// self-hosted router is configured, the road line through it. The rider
// itself or an operator may read it. The router is called after the
// read-only snapshot has closed; no lock is ever held across the call.
func (s *Service) RiderRoute(ctx context.Context, p auth.Principal, riderID uuid.UUID) (RiderRoute, error) {
	role := roleOf(p)
	if !(role == order.RoleAdmin || (role == order.RoleRider && p.ID == riderID)) {
		return RiderRoute{}, errForbidden
	}
	plan, asOf, err := s.Store.Plan(ctx, riderID)
	if errors.Is(err, ErrNotFound) {
		return RiderRoute{}, errRiderNotFound
	}
	if err != nil {
		return RiderRoute{}, err
	}
	if plan.Stops == nil {
		plan.Stops = []StopView{}
	}
	out := RiderRoute{RiderID: riderID, AsOf: asOf.UTC(), Route: plan,
		Geometry: RouteGeometry{Source: "none", Coordinates: [][2]float64{}}}
	pv, ok := s.samples(ctx, []uuid.UUID{riderID})
	var start *geo.Point
	if v, found := pv[riderID]; ok && found && v.Position != nil && v.State == string(presence.Online) && !v.SeedOnly {
		out.Position = v.Position
		start = &geo.Point{Lat: v.Position.Lat, Lng: v.Position.Lng}
	}
	s.audit(ctx, p, "rider_route", "rider_id", riderID.String())
	switch {
	case len(plan.Stops) == 0:
		out.Geometry.Reason = "NO_ACTIVE_STOPS"
		return out, nil
	case s.Router == nil:
		out.Geometry.Reason = "ROUTING_NOT_CONFIGURED"
		return out, nil
	}
	pts := make([]geo.Point, 0, len(plan.Stops)+1)
	out.Geometry.Origin = "first_stop"
	if start != nil {
		pts = append(pts, *start)
		out.Geometry.Origin = "rider_position"
	}
	for _, st := range plan.Stops {
		pts = append(pts, geo.Point{Lat: st.Lat, Lng: st.Lng})
	}
	if len(pts) < 2 {
		out.Geometry.Reason = "SINGLE_POINT"
		out.Geometry.Origin = ""
		return out, nil
	}
	g, err := s.Router.Geometry(ctx, pts)
	if err != nil {
		if s.Log != nil {
			s.Log.WarnContext(ctx, "route geometry unavailable", "err", err)
		}
		out.Geometry.Reason = "ROUTING_FAILED"
		out.Geometry.Origin = ""
		return out, nil
	}
	out.Geometry.Source = "osrm"
	out.Geometry.Coordinates = g.Coordinates
	d, t := g.DistanceM, g.DurationS
	out.Geometry.DistanceM, out.Geometry.DurationS = &d, &t
	return out, nil
}

// AdminRiders lists riders with authoritative slot use and live presence.
func (s *Service) AdminRiders(ctx context.Context, p auth.Principal, q RiderQuery) (RiderPage, error) {
	if roleOf(p) != order.RoleAdmin {
		return RiderPage{}, errForbidden
	}
	cctx := cursorContext(endpointRiders, sortRiders, p, q.filterKey())
	if q.CursorToken != "" {
		pos, err := s.openCursor(cctx, q.CursorToken)
		if err != nil {
			return RiderPage{}, err
		}
		after, err := parseRiderPosition(pos)
		if err != nil {
			return RiderPage{}, err
		}
		q.After = &after
	}
	rows, asOf, err := s.Store.Riders(ctx, q)
	if err != nil {
		return RiderPage{}, err
	}
	page := RiderPage{Riders: make([]RiderSummary, 0, len(rows)), Limit: q.Limit, AsOf: asOf.UTC()}
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
		c := s.sealCursor(cctx, rows[len(rows)-1].RiderID.String())
		page.NextCursor = &c
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.RiderID
	}
	pv, ok := s.samples(ctx, ids)
	for _, r := range rows {
		sum := RiderSummary{RiderID: r.RiderID, CohortID: r.CohortID, Capacity: r.Capacity, Reserved: r.Reserved,
			Assigned: r.Assigned, FreeSlots: r.Capacity - r.Reserved - r.Assigned, ServiceEnabled: r.ServiceEnabled,
			ActiveStops: r.ActiveStops, RouteVersion: r.RouteVersion, ActiveOrders: r.ActiveOrders, Presence: unavailablePresence()}
		if sum.ActiveOrders == nil {
			sum.ActiveOrders = []uuid.UUID{}
		}
		if v, found := pv[r.RiderID]; ok && found {
			sum.Presence = v
		}
		page.Riders = append(page.Riders, sum)
	}
	s.audit(ctx, p, "riders", "count", len(page.Riders))
	return page, nil
}

// MaxPresenceRiders bounds the presence classification of one overview.
const MaxPresenceRiders = 5000

// AdminOverview aggregates operations for a window.
func (s *Service) AdminOverview(ctx context.Context, p auth.Principal, q OverviewQuery) (Overview, error) {
	if roleOf(p) != order.RoleAdmin {
		return Overview{}, errForbidden
	}
	ov, err := s.Store.Overview(ctx, q)
	if err != nil {
		return Overview{}, err
	}
	ov.Window, ov.Cohort = q.Window, q.Cohort
	ov.Features = s.Features
	if ov.Features == nil {
		ov.Features = map[string]any{}
	}
	ov.Notes = []string{}
	ids, err := s.Store.RiderIDs(ctx, q.Cohort, MaxPresenceRiders+1)
	if err != nil {
		return Overview{}, err
	}
	if len(ids) > MaxPresenceRiders {
		ids = ids[:MaxPresenceRiders]
		ov.Riders.PresenceTruncated = true
	}
	ov.Riders.Presence = map[string]int{"ONLINE": 0, "OFFLINE": 0, "UNKNOWN": 0}
	pv, ok := s.samples(ctx, ids)
	ov.Riders.PresenceMeasured = ok
	if ok {
		for _, id := range ids {
			v := pv[id]
			ov.Riders.Presence[v.State]++
			if v.Dispatchable {
				ov.Riders.Dispatchable++
			}
		}
	} else {
		ov.Notes = append(ov.Notes, "Rider presence could not be read from Redis; presence counts are not measured.")
	}
	if s.Delay == nil {
		ov.Notes = append(ov.Notes, "Delay classification is not configured in this process.")
	} else if d, err := s.delay(ctx); err != nil {
		ov.Notes = append(ov.Notes, "Delay classification failed for this request; it is not reported.")
		if s.Log != nil {
			s.Log.WarnContext(ctx, "delay summary failed", "err", err)
		}
	} else {
		ov.Delay = d
		if q.Cohort != nil {
			ov.Notes = append(ov.Notes, "Delay classification covers all active orders, not only this cohort.")
		}
	}
	s.audit(ctx, p, "overview", "window", q.Window)
	return ov, nil
}

func (s *Service) delay(ctx context.Context) (*DelayView, error) {
	ttl := s.DelayTTL
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	limit := s.DelayLimit
	if limit <= 0 {
		limit = 200
	}
	s.mu.Lock()
	if s.delayView != nil && time.Since(s.delayAt) < ttl {
		v := s.delayView
		s.mu.Unlock()
		return v, nil
	}
	s.mu.Unlock()
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	d, err := s.Delay.Summary(dctx, limit)
	if err != nil {
		return nil, err
	}
	d.Scope = "all_active_orders"
	s.mu.Lock()
	s.delayView, s.delayAt = &d, time.Now()
	s.mu.Unlock()
	return &d, nil
}
