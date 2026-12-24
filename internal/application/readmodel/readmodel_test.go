package readmodel

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/presence"
)

func code(err error) string {
	if ae, ok := apperr.As(err); ok {
		return ae.Code
	}
	if err == nil {
		return ""
	}
	return "OTHER"
}

func TestParseOrderQueryValidation(t *testing.T) {
	cases := []struct {
		q    string
		role order.Role
		want string
	}{
		{"", order.RoleCustomer, ""},
		{"limit=100", order.RoleCustomer, ""},
		{"limit=0", order.RoleCustomer, "INVALID_REQUEST"},
		{"limit=101", order.RoleCustomer, "INVALID_REQUEST"},
		{"limit=abc", order.RoleCustomer, "INVALID_REQUEST"},
		{"limit=1&limit=2", order.RoleCustomer, "INVALID_REQUEST"},
		{"token=abc", order.RoleCustomer, "INVALID_REQUEST"},
		{"status=READY,PICKED_UP", order.RoleRestaurant, ""},
		{"status=READY,EATEN", order.RoleRestaurant, "INVALID_REQUEST"},
		{"active=true", order.RoleRider, ""},
		{"active=yes", order.RoleRider, "INVALID_REQUEST"},
		{"since=2026-12-24T00:00:00Z", order.RoleAdmin, ""},
		{"since=yesterday", order.RoleAdmin, "INVALID_REQUEST"},
		{"cursor=%%%", order.RoleAdmin, "INVALID_REQUEST"},
		{"cursor=bm90LWEtY3Vyc29y", order.RoleAdmin, "INVALID_REQUEST"},
		{"cohort=" + uuid.NewString(), order.RoleAdmin, ""},
		{"cohort=" + uuid.NewString(), order.RoleCustomer, "FORBIDDEN"},
		{"cohort=" + uuid.NewString(), order.RoleRestaurant, "FORBIDDEN"},
		{"cohort=not-a-uuid", order.RoleAdmin, "INVALID_REQUEST"},
	}
	for _, c := range cases {
		v, err := url.ParseQuery(c.q)
		if err != nil {
			v = url.Values{"cursor": {"%%%"}}
		}
		_, err = ParseOrderQuery(v, c.role)
		if got := code(err); got != c.want {
			t.Errorf("%q as %s: got %q want %q (%v)", c.q, c.role, got, c.want, err)
		}
	}
}

func TestParseKeepsCursorForServiceVerification(t *testing.T) {
	s := &Service{}
	tok := s.sealCursor("ctx", "pos")
	q, err := ParseOrderQuery(url.Values{"cursor": {tok}, "status": {"READY,READY"}}, order.RoleRestaurant)
	if err != nil || q.CursorToken != tok || q.Cursor != nil || len(q.Statuses) != 1 {
		t.Fatalf("parse must keep the raw token and leave the position to the service: %+v %v", q, err)
	}
}

func TestParseRiderAndOverviewQueries(t *testing.T) {
	if _, err := ParseRiderQuery(url.Values{"limit": {"201"}}); code(err) != "INVALID_REQUEST" {
		t.Fatal("rider limit over 200 accepted")
	}
	q, err := ParseRiderQuery(url.Values{"cursor": {(&Service{}).sealCursor("ctx", uuid.Nil.String())}})
	if err != nil || q.CursorToken == "" || q.After != nil || q.Limit != DefaultRiderLimit {
		t.Fatalf("rider cursor: %+v %v", q, err)
	}
	if _, err := ParseOverviewQuery(url.Values{"window": {"7d"}}); code(err) != "INVALID_REQUEST" {
		t.Fatal("unsupported window accepted")
	}
	o, err := ParseOverviewQuery(url.Values{})
	if err != nil || o.Window != "1h" || o.Duration != time.Hour {
		t.Fatalf("default window: %+v %v", o, err)
	}
}

func row() OrderRow {
	exp := time.Now().Add(20 * time.Second)
	total, _ := money.Parse("249.50")
	return OrderRow{ID: uuid.New(), Status: order.Ready, PaymentStatus: "PAID", Total: total, CustomerID: uuid.New(),
		RestaurantID: uuid.New(), RestaurantName: "Kitchen", Pickup: Point{Lat: 1, Lng: 2}, Dropoff: Point{Lat: 3, Lng: 4},
		Items: []orders.Item{{Name: "a", Quantity: 2}, {Name: "b", Quantity: 1}}, PendingOfferExpiresAt: &exp}
}

func TestRedactPerRole(t *testing.T) {
	r := row()
	cust := Redact(r, order.RoleCustomer)
	if cust.CustomerID == nil || cust.Dropoff == nil || cust.PendingOfferExpiresAt != nil || cust.ItemCount != 3 {
		t.Fatalf("customer view: %+v", cust)
	}
	rest := Redact(r, order.RoleRestaurant)
	if rest.CustomerID != nil || rest.Dropoff != nil || rest.PendingOfferExpiresAt == nil {
		t.Fatalf("restaurant must not see customer or drop-off: %+v", rest)
	}
	rider := Redact(r, order.RoleRider)
	if rider.CustomerID != nil || rider.Dropoff == nil || rider.PendingOfferExpiresAt != nil {
		t.Fatalf("rider view: %+v", rider)
	}
	adm := Redact(r, order.RoleAdmin)
	if adm.CustomerID == nil || adm.Dropoff == nil || adm.PendingOfferExpiresAt == nil {
		t.Fatalf("admin view: %+v", adm)
	}
	r.Items = nil
	if v := Redact(r, order.RoleCustomer); v.Items == nil || len(v.Items) != 0 {
		t.Fatal("items must be [] not null")
	}
}

type fakeStore struct {
	rows      []OrderRow
	gotScope  Scope
	gotQuery  OrderQuery
	gotRiders RiderQuery
	ws        Workspace
	plan      RouteView
	riders    []RiderRow
	planErr   error
	overview  Overview
	riderIDs  []uuid.UUID
	listCalls int
}

func (f *fakeStore) ListOrders(_ context.Context, sc Scope, q OrderQuery) ([]OrderRow, time.Time, error) {
	f.listCalls++
	f.gotScope = sc
	f.gotQuery = q
	rows := f.rows // newest first, like (created_at, id) desc
	if q.Cursor != nil {
		rows = nil
		for _, r := range f.rows {
			if r.CreatedAt.Before(q.Cursor.CreatedAt) || r.CreatedAt.Equal(q.Cursor.CreatedAt) && r.ID.String() < q.Cursor.ID.String() {
				rows = append(rows, r)
			}
		}
	}
	n := min(len(rows), q.Limit+1)
	return rows[:n], time.Now(), nil
}
func (f *fakeStore) Workspace(context.Context, uuid.UUID) (Workspace, error) { return f.ws, nil }
func (f *fakeStore) Plan(context.Context, uuid.UUID) (RouteView, time.Time, error) {
	return f.plan, time.Now(), f.planErr
}
func (f *fakeStore) Riders(_ context.Context, q RiderQuery) ([]RiderRow, time.Time, error) {
	f.gotRiders = q
	rows := f.riders // ordered by id
	if q.After != nil {
		rows = nil
		for _, r := range f.riders {
			if r.RiderID.String() > q.After.String() {
				rows = append(rows, r)
			}
		}
	}
	return rows[:min(len(rows), q.Limit+1)], time.Now(), nil
}
func (f *fakeStore) RiderIDs(context.Context, *uuid.UUID, int) ([]uuid.UUID, error) {
	return f.riderIDs, nil
}
func (f *fakeStore) Overview(context.Context, OverviewQuery) (Overview, error) {
	return f.overview, nil
}

type fakePresence struct {
	s   map[uuid.UUID]presence.Sample
	now int64
	err error
}

func (f fakePresence) Samples(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	if f.err != nil {
		return nil, 0, f.err
	}
	out := map[uuid.UUID]presence.Sample{}
	for _, id := range ids {
		out[id] = f.s[id]
	}
	return out, f.now, nil
}

type fakeRouter struct {
	pts []geo.Point
	err error
}

func (f *fakeRouter) Geometry(_ context.Context, pts []geo.Point) (Geometry, error) {
	f.pts = pts
	if f.err != nil {
		return Geometry{}, f.err
	}
	return Geometry{Coordinates: [][2]float64{{2, 1}, {4, 3}}, DistanceM: 1200, DurationS: 240}, nil
}

func principal(role auth.Role) auth.Principal { return auth.Principal{ID: uuid.New(), Role: role} }

func TestListOrdersScopesAndPaginates(t *testing.T) {
	st := &fakeStore{}
	for i := 0; i < 3; i++ {
		r := row()
		r.CreatedAt = time.Now().Add(-time.Duration(i) * time.Minute)
		st.rows = append(st.rows, r)
	}
	s := &Service{Store: st}
	p := principal(auth.RoleRestaurant)
	page, err := s.ListOrders(context.Background(), p, OrderQuery{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if st.gotScope.Role != order.RoleRestaurant || st.gotScope.ActorID != p.ID {
		t.Fatalf("scope must come from the principal: %+v", st.gotScope)
	}
	if len(page.Orders) != 2 || page.NextCursor == nil {
		t.Fatalf("page of 2 with next cursor expected: %d %v", len(page.Orders), page.NextCursor)
	}
	next, err := s.ListOrders(context.Background(), p, OrderQuery{Limit: 2, CursorToken: *page.NextCursor})
	if err != nil || st.gotQuery.Cursor == nil || st.gotQuery.Cursor.ID != st.rows[1].ID || len(next.Orders) != 1 || next.Orders[0].ID != st.rows[2].ID {
		t.Fatalf("cursor must continue after the last returned row: %+v %v", next, err)
	}
	page, _ = s.ListOrders(context.Background(), p, OrderQuery{Limit: 3})
	if page.NextCursor != nil || len(page.Orders) != 3 {
		t.Fatal("last page must have no cursor")
	}
	cid := uuid.New()
	if _, err := s.ListOrders(context.Background(), principal(auth.RoleCustomer), OrderQuery{Limit: 5, Cohort: &cid}); code(err) != "FORBIDDEN" {
		t.Fatalf("cohort filter for a customer: %v", err)
	}
}

func TestAuthorizationMatrix(t *testing.T) {
	ctx := context.Background()
	s := &Service{Store: &fakeStore{}, Presence: fakePresence{}}
	rider := principal(auth.RoleRider)
	other := uuid.New()
	if _, err := s.RiderOverview(ctx, rider, other); code(err) != "FORBIDDEN" {
		t.Fatalf("rider reading another rider's overview: %v", err)
	}
	for _, r := range []auth.Role{auth.RoleCustomer, auth.RoleRestaurant, auth.RoleAdmin} {
		p := principal(r)
		if _, err := s.RiderOverview(ctx, p, p.ID); code(err) != "FORBIDDEN" {
			t.Fatalf("%s reading a rider overview: %v", r, err)
		}
	}
	for _, r := range []auth.Role{auth.RoleCustomer, auth.RoleRestaurant} {
		if _, err := s.RiderRoute(ctx, principal(r), other); code(err) != "FORBIDDEN" {
			t.Fatalf("%s reading a rider route: %v", r, err)
		}
	}
	if _, err := s.RiderRoute(ctx, rider, other); code(err) != "FORBIDDEN" {
		t.Fatal("rider reading another rider's route")
	}
	if _, err := s.RiderRoute(ctx, principal(auth.RoleAdmin), other); err != nil {
		t.Fatalf("admin reading a rider route: %v", err)
	}
	for _, r := range []auth.Role{auth.RoleCustomer, auth.RoleRestaurant, auth.RoleRider} {
		p := principal(r)
		if _, err := s.AdminRiders(ctx, p, RiderQuery{Limit: 10}); code(err) != "FORBIDDEN" {
			t.Fatalf("%s listing riders: %v", r, err)
		}
		if _, err := s.AdminOverview(ctx, p, OverviewQuery{Window: "1h", Duration: time.Hour}); code(err) != "FORBIDDEN" {
			t.Fatalf("%s reading the overview: %v", r, err)
		}
	}
}

func TestRiderOverviewPresenceAndSlots(t *testing.T) {
	ctx := context.Background()
	rider := principal(auth.RoleRider)
	ep := int64(7)
	rider.SessionEpoch = &ep
	st := &fakeStore{ws: Workspace{Capacity: 2, DurableEpoch: 7, Slots: []SlotView{{SlotNo: 1, State: "ASSIGNED"}, {SlotNo: 2, State: "FREE"}}}}
	now := int64(10_000_000)
	pres := fakePresence{now: now, s: map[uuid.UUID]presence.Sample{rider.ID: {Known: true, HeartbeatMS: now - 5000, GoodMS: now - 5000, Lat: 1, Lng: 2, RealPing: true}}}
	s := &Service{Store: st, Presence: pres}
	ov, err := s.RiderOverview(ctx, rider, rider.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ov.FreeSlots != 1 || ov.Presence.State != "ONLINE" || !ov.Presence.Dispatchable || *ov.Presence.HeartbeatAgeS != 5 {
		t.Fatalf("overview: %+v", ov)
	}
	if !ov.Session.SessionAware || *ov.Session.TokenEpoch != 7 || ov.Offers == nil || ov.Route.Stops == nil {
		t.Fatalf("session/empty arrays: %+v", ov)
	}
	s.Presence = fakePresence{err: errors.New("redis down")}
	ov, _ = s.RiderOverview(ctx, rider, rider.ID)
	if ov.Presence.State != "UNAVAILABLE" {
		t.Fatalf("a Redis failure must be UNAVAILABLE, never OFFLINE: %+v", ov.Presence)
	}
	s.Presence = fakePresence{now: now, s: map[uuid.UUID]presence.Sample{}}
	ov, _ = s.RiderOverview(ctx, rider, rider.ID)
	if ov.Presence.State != "UNKNOWN" || ov.Presence.Position != nil {
		t.Fatalf("no sample must be UNKNOWN: %+v", ov.Presence)
	}
}

func TestRiderRouteGeometryLabels(t *testing.T) {
	ctx := context.Background()
	rider := principal(auth.RoleRider)
	stops := []StopView{{Position: 0, Type: "PICKUP", Lat: 1, Lng: 2}, {Position: 1, Type: "DROPOFF", Lat: 3, Lng: 4}}
	now := int64(10_000_000)
	online := fakePresence{now: now, s: map[uuid.UUID]presence.Sample{rider.ID: {Known: true, HeartbeatMS: now - 1000, GoodMS: now - 1000, Lat: 0.5, Lng: 1.5, RealPing: true}}}

	s := &Service{Store: &fakeStore{plan: RouteView{Version: 3}}, Presence: online}
	rt, _ := s.RiderRoute(ctx, rider, rider.ID)
	if rt.Geometry.Source != "none" || rt.Geometry.Reason != "NO_ACTIVE_STOPS" || rt.Route.Stops == nil {
		t.Fatalf("no stops: %+v", rt.Geometry)
	}
	s.Store = &fakeStore{plan: RouteView{Version: 3, Stops: stops}}
	rt, _ = s.RiderRoute(ctx, rider, rider.ID)
	if rt.Geometry.Source != "none" || rt.Geometry.Reason != "ROUTING_NOT_CONFIGURED" || len(rt.Geometry.Coordinates) != 0 {
		t.Fatalf("no router must never claim a road route: %+v", rt.Geometry)
	}
	fr := &fakeRouter{err: errors.New("osrm down")}
	s.Router = fr
	rt, _ = s.RiderRoute(ctx, rider, rider.ID)
	if rt.Geometry.Source != "none" || rt.Geometry.Reason != "ROUTING_FAILED" {
		t.Fatalf("router failure: %+v", rt.Geometry)
	}
	fr.err = nil
	rt, _ = s.RiderRoute(ctx, rider, rider.ID)
	if rt.Geometry.Source != "osrm" || rt.Geometry.Origin != "rider_position" || len(fr.pts) != 3 || *rt.Geometry.DistanceM != 1200 {
		t.Fatalf("osrm route from the rider position: %+v pts=%d", rt.Geometry, len(fr.pts))
	}
	s.Presence = fakePresence{now: now, s: map[uuid.UUID]presence.Sample{rider.ID: {Known: true, HeartbeatMS: now - 1000, Lat: 9, Lng: 9}}}
	rt, _ = s.RiderRoute(ctx, rider, rider.ID)
	if rt.Geometry.Origin != "first_stop" || len(fr.pts) != 2 || rt.Position != nil {
		t.Fatalf("a seed-only position must not start the route: %+v", rt.Geometry)
	}
}

func TestAdminOverviewCountsPresenceAndNotes(t *testing.T) {
	ctx := context.Background()
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	now := int64(10_000_000)
	pres := fakePresence{now: now, s: map[uuid.UUID]presence.Sample{
		a: {Known: true, HeartbeatMS: now - 1000, GoodMS: now - 1000, RealPing: true},
		b: {Known: true, HeartbeatMS: now - 61_000},
	}}
	s := &Service{Store: &fakeStore{riderIDs: []uuid.UUID{a, b, c}}, Presence: pres}
	ov, err := s.AdminOverview(ctx, principal(auth.RoleAdmin), OverviewQuery{Window: "1h", Duration: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if ov.Riders.Presence["ONLINE"] != 1 || ov.Riders.Presence["OFFLINE"] != 1 || ov.Riders.Presence["UNKNOWN"] != 1 || ov.Riders.Dispatchable != 1 {
		t.Fatalf("presence counts: %+v", ov.Riders)
	}
	if ov.Delay != nil || len(ov.Notes) == 0 {
		t.Fatal("an unconfigured delay classifier must be reported, not zero-filled")
	}
	s.Presence = fakePresence{err: errors.New("down")}
	ov, _ = s.AdminOverview(ctx, principal(auth.RoleAdmin), OverviewQuery{Window: "1h", Duration: time.Hour})
	if ov.Riders.PresenceMeasured {
		t.Fatal("presence must be reported as not measured when Redis fails")
	}
}
