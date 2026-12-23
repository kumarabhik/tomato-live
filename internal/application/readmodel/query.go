// Package readmodel serves the role-scoped, read-only views that the optional
// web workspaces need and the evaluator contract does not provide (frontend
// F2-02, ADR D40): order lists per role, a rider's own workspace (slots,
// offers with their authoritative deadlines, assignments and route plan), the
// rider route geometry, and admin summaries of riders and operations.
//
// Nothing here writes, locks or changes an existing route. Every list is a
// bounded keyset page and every aggregate is bounded by a time window and a
// row cap. Authorization is decided here from the verified principal (role,
// ownership, rider self-scope); stores receive an explicit scope and never a
// caller-supplied actor id.
package readmodel

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/domain/order"
)

// Page size bounds (GET /api/orders, GET /api/admin/riders).
const (
	DefaultLimit      = 25
	MaxOrderLimit     = 100
	MaxRiderLimit     = 200
	DefaultRiderLimit = 100
)

// Cursor is a keyset position: the last row of the previous page.
type Cursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// Encode returns the opaque cursor string.
func (c Cursor) Encode() string {
	raw := c.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeCursor parses an opaque cursor; any malformed value is INVALID_REQUEST.
func DecodeCursor(s string) (Cursor, error) {
	bad := apperr.Invalid("cursor", "cursor is not a value returned by this API")
	if len(s) == 0 || len(s) > 200 {
		return Cursor{}, bad
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, bad
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, bad
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return Cursor{}, bad
	}
	u, err := uuid.Parse(id)
	if err != nil || len(id) != 36 {
		return Cursor{}, bad
	}
	return Cursor{CreatedAt: t.UTC(), ID: u}, nil
}

// OrderQuery is a validated GET /api/orders query.
type OrderQuery struct {
	Limit    int
	Cursor   *Cursor
	Statuses []order.Status // empty: all
	Active   *bool          // true: non-terminal only; false: terminal only
	Since    *time.Time     // created_at >= Since
	Cohort   *uuid.UUID     // admin only: restaurant's eval cohort
}

var allStatuses = map[string]order.Status{
	"PLACED": order.Placed, "ACCEPTED": order.Accepted, "READY": order.Ready,
	"PICKED_UP": order.PickedUp, "DELIVERED": order.Delivered, "CANCELLED": order.Cancelled,
}

func onlyKnown(v url.Values, known ...string) error {
	ok := map[string]bool{}
	for _, k := range known {
		ok[k] = true
	}
	for k, vals := range v {
		if !ok[k] {
			return apperr.Invalid(k, "unknown query parameter "+k)
		}
		if len(vals) != 1 {
			return apperr.Invalid(k, k+" must be given once")
		}
	}
	return nil
}

func parseLimit(v url.Values, def, max int) (int, error) {
	s := v.Get("limit")
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > max {
		return 0, apperr.Invalid("limit", fmt.Sprintf("limit must be an integer from 1 to %d", max))
	}
	return n, nil
}

func parseUUIDParam(v url.Values, k string) (*uuid.UUID, error) {
	s := v.Get(k)
	if s == "" {
		return nil, nil
	}
	u, err := uuid.Parse(s)
	if err != nil || len(s) != 36 {
		return nil, apperr.Invalid(k, k+" must be a UUID")
	}
	return &u, nil
}

// ParseOrderQuery validates GET /api/orders parameters for the caller's role.
// cohort is an admin-only filter; other roles are already scoped to their own
// orders, so it is rejected rather than silently ignored.
func ParseOrderQuery(v url.Values, role order.Role) (OrderQuery, error) {
	if err := onlyKnown(v, "limit", "cursor", "status", "active", "since", "cohort"); err != nil {
		return OrderQuery{}, err
	}
	q := OrderQuery{}
	var err error
	if q.Limit, err = parseLimit(v, DefaultLimit, MaxOrderLimit); err != nil {
		return q, err
	}
	if s := v.Get("cursor"); s != "" {
		c, err := DecodeCursor(s)
		if err != nil {
			return q, err
		}
		q.Cursor = &c
	}
	if s := v.Get("status"); s != "" {
		seen := map[order.Status]bool{}
		for _, part := range strings.Split(s, ",") {
			st, ok := allStatuses[strings.TrimSpace(part)]
			if !ok {
				return q, apperr.Invalid("status", "status must be a comma-separated list of PLACED, ACCEPTED, READY, PICKED_UP, DELIVERED, CANCELLED")
			}
			if !seen[st] {
				seen[st] = true
				q.Statuses = append(q.Statuses, st)
			}
		}
	}
	switch v.Get("active") {
	case "":
	case "true":
		t := true
		q.Active = &t
	case "false":
		f := false
		q.Active = &f
	default:
		return q, apperr.Invalid("active", "active must be true or false")
	}
	if s := v.Get("since"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return q, apperr.Invalid("since", "since must be an RFC 3339 timestamp")
		}
		t = t.UTC()
		q.Since = &t
	}
	if q.Cohort, err = parseUUIDParam(v, "cohort"); err != nil {
		return q, err
	}
	if q.Cohort != nil && role != order.RoleAdmin {
		return q, apperr.New(apperr.KindForbidden, "FORBIDDEN", "Only operators may filter by cohort.")
	}
	return q, nil
}

// RiderQuery is a validated GET /api/admin/riders query.
type RiderQuery struct {
	Limit  int
	After  *uuid.UUID // keyset: rider ids greater than After
	Cohort *uuid.UUID
}

// ParseRiderQuery validates GET /api/admin/riders parameters.
func ParseRiderQuery(v url.Values) (RiderQuery, error) {
	if err := onlyKnown(v, "limit", "cursor", "cohort"); err != nil {
		return RiderQuery{}, err
	}
	q := RiderQuery{}
	var err error
	if q.Limit, err = parseLimit(v, DefaultRiderLimit, MaxRiderLimit); err != nil {
		return q, err
	}
	if s := v.Get("cursor"); s != "" {
		raw, derr := base64.RawURLEncoding.DecodeString(s)
		u, perr := uuid.Parse(string(raw))
		if derr != nil || perr != nil || len(raw) != 36 {
			return q, apperr.Invalid("cursor", "cursor is not a value returned by this API")
		}
		q.After = &u
	}
	if q.Cohort, err = parseUUIDParam(v, "cohort"); err != nil {
		return q, err
	}
	return q, nil
}

func riderCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(id.String()))
}

// Windows accepted by the operations overview.
var Windows = map[string]time.Duration{"15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour}

// OverviewQuery is a validated GET /api/admin/overview query.
type OverviewQuery struct {
	Window   string
	Duration time.Duration
	Cohort   *uuid.UUID
}

// ParseOverviewQuery validates GET /api/admin/overview parameters.
func ParseOverviewQuery(v url.Values) (OverviewQuery, error) {
	if err := onlyKnown(v, "window", "cohort"); err != nil {
		return OverviewQuery{}, err
	}
	q := OverviewQuery{Window: v.Get("window")}
	if q.Window == "" {
		q.Window = "1h"
	}
	d, ok := Windows[q.Window]
	if !ok {
		return q, apperr.Invalid("window", "window must be one of 15m, 1h, 6h, 24h")
	}
	q.Duration = d
	var err error
	if q.Cohort, err = parseUUIDParam(v, "cohort"); err != nil {
		return q, err
	}
	return q, nil
}
