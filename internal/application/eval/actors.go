// Package eval implements the EVAL_MODE-gated actor provisioning hook
// (POST /api/eval/actors). Design §3.2, EVAL_COMPATIBILITY A02-A06.
package eval

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/jsonx"
)

// Bounds on a single invocation; generous for the 100/10/200 evaluator shape.
const (
	MaxRiders      = 2000
	MaxRestaurants = 500
	MaxCustomers   = 5000
	MaxCapacity    = 10
)

func bad(msg string) error            { return apperr.New(apperr.KindInvalid, "INVALID_REQUEST", msg) }
func semantic(code, msg string) error { return apperr.New(apperr.KindUnprocessable, code, msg) }

// Request is the exact hook body.
type Request struct {
	Riders        int
	Restaurants   int
	Customers     int
	Near          geo.Point
	RiderCapacity int
}

type rawRequest struct {
	Riders      *jsonx.Number `json:"riders"`
	Restaurants *jsonx.Number `json:"restaurants"`
	Customers   *jsonx.Number `json:"customers"`
	Near        *struct {
		Lat *jsonx.Number `json:"lat"`
		Lng *jsonx.Number `json:"lng"`
	} `json:"near"`
	RiderCapacity *jsonx.Number `json:"rider_capacity"`
}

func count(n *jsonx.Number, field string, max int) (int, error) {
	if n == nil {
		return 0, nil // absent count means zero actors of that role
	}
	v, err := n.Int64()
	if err != nil || v < 0 || v > int64(max) {
		return 0, bad(fmt.Sprintf("%s must be an integer between 0 and %d", field, max))
	}
	return int(v), nil
}

// ParseRequest decodes and validates the hook body. Unknown fields are
// ignored (eval compatibility); required semantics are strict.
func ParseRequest(body []byte) (Request, error) {
	var raw rawRequest
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return Request{}, bad("body must be a JSON object")
	}
	if dec.More() {
		return Request{}, bad("body must contain a single JSON object")
	}
	var r Request
	var err error
	if r.Riders, err = count(raw.Riders, "riders", MaxRiders); err != nil {
		return Request{}, err
	}
	if r.Restaurants, err = count(raw.Restaurants, "restaurants", MaxRestaurants); err != nil {
		return Request{}, err
	}
	if r.Customers, err = count(raw.Customers, "customers", MaxCustomers); err != nil {
		return Request{}, err
	}
	if raw.Near == nil || raw.Near.Lat == nil || raw.Near.Lng == nil {
		return Request{}, bad("near.lat and near.lng are required")
	}
	lat, err1 := raw.Near.Lat.Float64()
	lng, err2 := raw.Near.Lng.Float64()
	if err1 != nil || err2 != nil {
		return Request{}, bad("near.lat and near.lng must be numbers")
	}
	r.Near = geo.Point{Lat: lat, Lng: lng}
	if r.Near.Validate() != nil {
		return Request{}, semantic("INVALID_LOCATION", "near must be within latitude ±85.05112878 and longitude ±180")
	}
	if raw.RiderCapacity == nil {
		if r.Riders > 0 {
			return Request{}, bad("rider_capacity is required when riders > 0")
		}
	} else {
		c, err := raw.RiderCapacity.Int64()
		if err != nil || c < 1 || c > MaxCapacity {
			return Request{}, bad(fmt.Sprintf("rider_capacity must be an integer between 1 and %d", MaxCapacity))
		}
		r.RiderCapacity = int(c)
	}
	return r, nil
}

// RiderSeed is a seeded rider with its initial (seed, not real-ping) position.
type RiderSeed struct {
	ID       uuid.UUID
	Capacity int
	Position geo.Point
}

// CustomerSeed is a seeded customer with a deterministic default dropoff.
type CustomerSeed struct {
	ID      uuid.UUID
	Dropoff geo.Point
}

// RestaurantSeed is a seeded restaurant located exactly at near.
type RestaurantSeed struct {
	ID     uuid.UUID
	Name   string
	Pickup geo.Point
}

// Cohort is everything one invocation creates.
type Cohort struct {
	ID          uuid.UUID
	Near        geo.Point
	Capacity    int
	Riders      []RiderSeed
	Restaurants []RestaurantSeed
	Customers   []CustomerSeed
}

// Store persists cohorts. CreateCohort must be atomic and leave the cohort in
// SEEDING; MarkReady flips it to READY; Discard removes a non-READY cohort.
type Store interface {
	CreateCohort(ctx context.Context, c Cohort) error
	MarkReady(ctx context.Context, id uuid.UUID) error
	Discard(ctx context.Context, id uuid.UUID) error
}

// Presence initialises ephemeral rider presence (seed samples, not real pings).
type Presence interface {
	SeedRiders(ctx context.Context, scope string, riders []RiderSeed) error
	RemoveRiders(ctx context.Context, scope string, ids []uuid.UUID) error
}

// ScopeForCohort is the location scope key for a cohort.
func ScopeForCohort(id uuid.UUID) string { return "c:" + id.String() }

// ActorToken is one returned actor.
type ActorToken struct {
	ID       uuid.UUID `json:"id"`
	Token    string    `json:"token"`
	Capacity *int      `json:"capacity,omitempty"`
}

// Response is the exact hook response shape.
type Response struct {
	Riders      []ActorToken `json:"riders"`
	Restaurants []ActorToken `json:"restaurants"`
	Customers   []ActorToken `json:"customers"`
}

// ErrSeedFailed means provisioning did not complete and nothing was reported.
var ErrSeedFailed = errors.New("actor seeding failed")

// Service provisions eval cohorts.
type Service struct {
	Store    Store
	Presence Presence
	Tokens   *auth.Tokens
	TokenTTL time.Duration
	Log      *slog.Logger
}

func seedBytes(cohort uuid.UUID, role byte, i int) [32]byte {
	var buf [21]byte
	copy(buf[:16], cohort[:])
	buf[16] = role
	binary.BigEndian.PutUint32(buf[17:], uint32(i))
	return sha256.Sum256(buf[:])
}

// RiderOffset returns the deterministic seeded rider position: 300-1500 m from
// near at a hash-derived bearing (EVAL_COMPATIBILITY A04).
func RiderOffset(cohort uuid.UUID, i int, near geo.Point) geo.Point {
	h := seedBytes(cohort, 'r', i)
	dist := 300 + float64(binary.BigEndian.Uint16(h[0:2])%1201)
	bearing := float64(binary.BigEndian.Uint16(h[2:4])%36000) / 100
	return geo.Destination(near, bearing, dist)
}

// CustomerDropoff returns the deterministic seeded dropoff: 500-3000 m.
func CustomerDropoff(cohort uuid.UUID, i int, near geo.Point) geo.Point {
	h := seedBytes(cohort, 'c', i)
	dist := 500 + float64(binary.BigEndian.Uint16(h[0:2])%2501)
	bearing := float64(binary.BigEndian.Uint16(h[2:4])%36000) / 100
	return geo.Destination(near, bearing, dist)
}

// BuildCohort deterministically lays out a cohort for a request.
func BuildCohort(id uuid.UUID, r Request) Cohort {
	c := Cohort{ID: id, Near: r.Near, Capacity: r.RiderCapacity}
	for i := 0; i < r.Riders; i++ {
		c.Riders = append(c.Riders, RiderSeed{ID: uuid.New(), Capacity: r.RiderCapacity, Position: RiderOffset(id, i, r.Near)})
	}
	for i := 0; i < r.Restaurants; i++ {
		c.Restaurants = append(c.Restaurants, RestaurantSeed{ID: uuid.New(), Name: fmt.Sprintf("Eval Restaurant %d", i+1), Pickup: r.Near})
	}
	for i := 0; i < r.Customers; i++ {
		c.Customers = append(c.Customers, CustomerSeed{ID: uuid.New(), Dropoff: CustomerDropoff(id, i, r.Near)})
	}
	return c
}

// Provision creates the cohort atomically in PostgreSQL, initialises Redis
// presence, marks the cohort READY and only then returns tokens. On any
// failure after the DB commit, it removes Redis entries and discards the
// cohort so no half-seeded actors are reported or usable.
func (s *Service) Provision(ctx context.Context, r Request) (Response, error) {
	c := BuildCohort(uuid.New(), r)

	// Tokens are signed before any write so signing failure has no effects.
	resp := Response{Riders: []ActorToken{}, Restaurants: []ActorToken{}, Customers: []ActorToken{}}
	for _, rd := range c.Riders {
		tok, _, err := s.Tokens.Issue(rd.ID, auth.RoleRider, 1, s.TokenTTL)
		if err != nil {
			return Response{}, err
		}
		capacity := rd.Capacity
		resp.Riders = append(resp.Riders, ActorToken{ID: rd.ID, Token: tok, Capacity: &capacity})
	}
	for _, rs := range c.Restaurants {
		tok, _, err := s.Tokens.Issue(rs.ID, auth.RoleRestaurant, 1, s.TokenTTL)
		if err != nil {
			return Response{}, err
		}
		resp.Restaurants = append(resp.Restaurants, ActorToken{ID: rs.ID, Token: tok})
	}
	for _, cu := range c.Customers {
		tok, _, err := s.Tokens.Issue(cu.ID, auth.RoleCustomer, 1, s.TokenTTL)
		if err != nil {
			return Response{}, err
		}
		resp.Customers = append(resp.Customers, ActorToken{ID: cu.ID, Token: tok})
	}

	if err := s.Store.CreateCohort(ctx, c); err != nil {
		return Response{}, fmt.Errorf("%w: create cohort: %v", ErrSeedFailed, err)
	}
	scope := ScopeForCohort(c.ID)
	fail := func(stage string, cause error) (Response, error) {
		// Cleanup uses a detached context: the request may already be cancelled.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		ids := make([]uuid.UUID, len(c.Riders))
		for i, rd := range c.Riders {
			ids[i] = rd.ID
		}
		if len(ids) > 0 {
			if err := s.Presence.RemoveRiders(cctx, scope, ids); err != nil {
				s.Log.Warn("eval seed cleanup: redis removal failed", "cohort_id", c.ID, "err", err)
			}
		}
		if err := s.Store.Discard(cctx, c.ID); err != nil {
			// The cohort stays SEEDING: its actors cannot authenticate and are
			// not dispatch-eligible, so this is safe, but worth an alert.
			s.Log.Error("eval seed cleanup: discard failed; cohort left in SEEDING", "cohort_id", c.ID, "err", err)
		}
		return Response{}, fmt.Errorf("%w: %s: %v", ErrSeedFailed, stage, cause)
	}
	if len(c.Riders) > 0 {
		if err := s.Presence.SeedRiders(ctx, scope, c.Riders); err != nil {
			return fail("seed presence", err)
		}
	}
	if err := s.Store.MarkReady(ctx, c.ID); err != nil {
		return fail("mark ready", err)
	}
	s.Log.Info("eval cohort provisioned", "cohort_id", c.ID, "riders", len(c.Riders),
		"restaurants", len(c.Restaurants), "customers", len(c.Customers), "capacity", c.Capacity)
	return resp, nil
}
