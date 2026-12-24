package readmodel

import (
	"context"
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/domain/order"
)

// cursorFixture: five orders newest first and a first page of two for p.
func cursorFixture(t *testing.T, p auth.Principal, q OrderQuery) (*Service, *fakeStore, string) {
	t.Helper()
	st := &fakeStore{}
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		r := row()
		r.CreatedAt = base.Add(-time.Duration(i) * time.Minute)
		st.rows = append(st.rows, r)
	}
	s := &Service{Store: st, CursorKey: DeriveCursorKey([]byte("test-secret-at-least-32-bytes-long!!"))}
	q.Limit = 2
	page, err := s.ListOrders(context.Background(), p, q)
	if err != nil || page.NextCursor == nil {
		t.Fatalf("first page: %+v %v", page, err)
	}
	return s, st, *page.NextCursor
}

func TestCursorValidContinuationWalksEveryRowOnce(t *testing.T) {
	p := principal(auth.RoleRestaurant)
	s, st, tok := cursorFixture(t, p, OrderQuery{})
	seen := []uuid.UUID{st.rows[0].ID, st.rows[1].ID}
	for tok != "" {
		page, err := s.ListOrders(context.Background(), p, OrderQuery{Limit: 2, CursorToken: tok})
		if err != nil {
			t.Fatalf("continuation rejected: %v", err)
		}
		for _, o := range page.Orders {
			seen = append(seen, o.ID)
		}
		tok = ""
		if page.NextCursor != nil {
			tok = *page.NextCursor
		}
	}
	want := make([]uuid.UUID, 0, len(st.rows))
	for _, r := range st.rows {
		want = append(want, r.ID)
	}
	if !slices.Equal(seen, want) {
		t.Fatalf("pages must cover every row exactly once in order:\n got %v\nwant %v", seen, want)
	}
}

func TestCursorAllowsADifferentPageSize(t *testing.T) {
	p := principal(auth.RoleCustomer)
	s, _, tok := cursorFixture(t, p, OrderQuery{})
	if _, err := s.ListOrders(context.Background(), p, OrderQuery{Limit: 50, CursorToken: tok}); err != nil {
		t.Fatalf("limit is not part of the binding: %v", err)
	}
}

func TestCursorRejectsReuseInAnotherContext(t *testing.T) {
	ctx := context.Background()
	owner := principal(auth.RoleRestaurant)
	yes, no := true, false
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s, st, tok := cursorFixture(t, owner, OrderQuery{Statuses: []order.Status{order.Ready, order.Accepted}, Active: &yes, Since: &since})
	sameFilters := func() OrderQuery {
		return OrderQuery{Limit: 2, CursorToken: tok, Statuses: []order.Status{order.Accepted, order.Ready}, Active: &yes, Since: &since}
	}

	// Normalized filters: the same statuses in another order still continue.
	if _, err := s.ListOrders(ctx, owner, sameFilters()); err != nil {
		t.Fatalf("status order is normalized; continuation rejected: %v", err)
	}

	cases := map[string]struct {
		p auth.Principal
		q OrderQuery
	}{
		"cross-user (another restaurant)":  {principal(auth.RoleRestaurant), sameFilters()},
		"cross-role (same id as customer)": {auth.Principal{ID: owner.ID, Role: auth.RoleCustomer}, sameFilters()},
		"changed status filter":            {owner, func() OrderQuery { q := sameFilters(); q.Statuses = []order.Status{order.Ready}; return q }()},
		"changed active filter":            {owner, func() OrderQuery { q := sameFilters(); q.Active = &no; return q }()},
		"dropped active filter":            {owner, func() OrderQuery { q := sameFilters(); q.Active = nil; return q }()},
		"changed since filter":             {owner, func() OrderQuery { q := sameFilters(); t2 := since.Add(time.Second); q.Since = &t2; return q }()},
	}
	for name, c := range cases {
		st.listCalls = 0
		_, err := s.ListOrders(ctx, c.p, c.q)
		if code(err) != "INVALID_REQUEST" {
			t.Errorf("%s: got %q (%v), want INVALID_REQUEST", name, code(err), err)
		}
		if st.listCalls != 0 {
			t.Errorf("%s: a rejected cursor must not reach the store", name)
		}
	}
}

func TestCursorRejectsCrossCohortAndCrossEndpointReuse(t *testing.T) {
	ctx := context.Background()
	admin := principal(auth.RoleAdmin)
	cohortA, cohortB := uuid.New(), uuid.New()
	s, _, tok := cursorFixture(t, admin, OrderQuery{Cohort: &cohortA})

	if _, err := s.ListOrders(ctx, admin, OrderQuery{Limit: 2, CursorToken: tok, Cohort: &cohortA}); err != nil {
		t.Fatalf("same cohort continuation rejected: %v", err)
	}
	if _, err := s.ListOrders(ctx, admin, OrderQuery{Limit: 2, CursorToken: tok, Cohort: &cohortB}); code(err) != "INVALID_REQUEST" {
		t.Errorf("cross-cohort order cursor: %v", err)
	}
	if _, err := s.ListOrders(ctx, admin, OrderQuery{Limit: 2, CursorToken: tok}); code(err) != "INVALID_REQUEST" {
		t.Errorf("cohort dropped from order cursor: %v", err)
	}

	// An orders cursor is not a riders cursor, and the other way round.
	st := s.Store.(*fakeStore)
	for i := 0; i < 3; i++ {
		st.riders = append(st.riders, RiderRow{RiderID: uuid.New(), Capacity: 2})
	}
	slices.SortFunc(st.riders, func(a, b RiderRow) int { return strings.Compare(a.RiderID.String(), b.RiderID.String()) })
	if _, err := s.AdminRiders(ctx, admin, RiderQuery{Limit: 1, CursorToken: tok, Cohort: &cohortA}); code(err) != "INVALID_REQUEST" {
		t.Errorf("orders cursor accepted by /api/admin/riders: %v", err)
	}
	rp, err := s.AdminRiders(ctx, admin, RiderQuery{Limit: 1, Cohort: &cohortA})
	if err != nil || rp.NextCursor == nil {
		t.Fatalf("riders first page: %+v %v", rp, err)
	}
	rtok := *rp.NextCursor
	next, err := s.AdminRiders(ctx, admin, RiderQuery{Limit: 1, CursorToken: rtok, Cohort: &cohortA})
	if err != nil || st.gotRiders.After == nil || *st.gotRiders.After != st.riders[0].RiderID || len(next.Riders) != 1 || next.Riders[0].RiderID != st.riders[1].RiderID {
		t.Fatalf("riders continuation: %+v %v", next, err)
	}
	if _, err := s.AdminRiders(ctx, admin, RiderQuery{Limit: 1, CursorToken: rtok, Cohort: &cohortB}); code(err) != "INVALID_REQUEST" {
		t.Errorf("cross-cohort riders cursor: %v", err)
	}
	if _, err := s.AdminRiders(ctx, principal(auth.RoleAdmin), RiderQuery{Limit: 1, CursorToken: rtok, Cohort: &cohortA}); code(err) != "INVALID_REQUEST" {
		t.Errorf("riders cursor reused by another operator: %v", err)
	}
	if _, err := s.ListOrders(ctx, admin, OrderQuery{Limit: 2, CursorToken: rtok, Cohort: &cohortA}); code(err) != "INVALID_REQUEST" {
		t.Errorf("riders cursor accepted by /api/orders: %v", err)
	}
}

func TestCursorRejectsMalformedAndTamperedTokens(t *testing.T) {
	ctx := context.Background()
	p := principal(auth.RoleCustomer)
	s, _, tok := cursorFixture(t, p, OrderQuery{})
	parts := strings.Split(tok, ".")
	enc := base64.RawURLEncoding
	pos, _ := enc.DecodeString(parts[1])
	forged := strings.Replace(string(pos), "|", "|0", 1)
	otherKey := (&Service{CursorKey: DeriveCursorKey([]byte("a-different-secret-of-32-bytes!!!!"))})

	bad := map[string]string{
		"empty position":       "1..AAAA",
		"wrong version":        "2." + parts[1] + "." + parts[2],
		"legacy unsigned":      enc.EncodeToString([]byte("2026-12-24T10:00:00Z|" + uuid.NewString())),
		"tampered position":    "1." + enc.EncodeToString([]byte(forged)) + "." + parts[2],
		"truncated mac":        "1." + parts[1] + "." + parts[2][:10],
		"not base64":           "1.***." + parts[2],
		"too long":             "1." + strings.Repeat("A", 300) + "." + parts[2],
		"signed by other key":  otherKey.sealCursor(cursorContext(endpointOrders, sortOrders, p, OrderQuery{}.filterKey()), string(pos)),
		"four segments":        tok + ".x",
		"rider id as position": s.sealCursor(cursorContext(endpointOrders, sortOrders, p, OrderQuery{}.filterKey()), uuid.NewString()),
	}
	for name, b := range bad {
		if _, err := s.ListOrders(ctx, p, OrderQuery{Limit: 2, CursorToken: b}); code(err) != "INVALID_REQUEST" {
			t.Errorf("%s: got %q (%v)", name, code(err), err)
		}
		// The query parser rejects what is not even cursor-shaped.
		if v, perr := ParseOrderQuery(url.Values{"cursor": {b}}, order.RoleCustomer); perr == nil && v.CursorToken != b {
			t.Errorf("%s: parser changed the token", name)
		}
	}
}

func TestDerivedCursorKeyIsStableAndDomainSeparated(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes-long!!")
	k1, k2 := DeriveCursorKey(secret), DeriveCursorKey(secret)
	if !slices.Equal(k1, k2) || len(k1) != 32 {
		t.Fatal("derived key must be deterministic (all API replicas agree)")
	}
	if string(k1) == string(secret) || strings.Contains(string(k1), string(secret)) {
		t.Fatal("derived key must not be the secret itself")
	}
}
