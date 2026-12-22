//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"tomatolive/internal/application/location"
	"tomatolive/internal/domain/geo"
)

type cohortActors struct {
	riders     []actor
	restaurant actor
	customer   actor
	scope      string
}

func (s *stack) cohort(t *testing.T, riders int, near geo.Point) cohortActors {
	t.Helper()
	out := provision(t, s, fmt.Sprintf(`{"riders":%d,"restaurants":1,"customers":1,"near":{"lat":%v,"lng":%v},"rider_capacity":2}`,
		riders, near.Lat, near.Lng))
	c := cohortActors{restaurant: actor{ID: out.Restaurants[0].ID, Token: out.Restaurants[0].Token},
		customer: actor{ID: out.Customers[0].ID, Token: out.Customers[0].Token}}
	c.scope = location.ScopeFor(ptrUUID(cohortOf(t, s, c.restaurant.ID)))
	for _, r := range out.Riders {
		c.riders = append(c.riders, actor{ID: r.ID, Token: r.Token})
		s.cleanupRider(t, r.ID, c.scope)
	}
	return c
}

func ptrUUID(u uuid.UUID) *uuid.UUID { return &u }

// evalReadyOrder runs the evaluator flow for a cohort's restaurant/customer.
func (s *stack) evalReadyOrder(t *testing.T, c cohortActors) uuid.UUID {
	t.Helper()
	r := s.callH(t, "POST", "/api/orders", c.customer.Token,
		fmt.Sprintf(`{"restaurant_id":"%s","total":499.00}`, c.restaurant.ID), map[string]string{"Idempotency-Key": uuid.NewString()})
	expect(t, r, 201, "")
	id := decodeOrder(t, r).ID
	expect(t, s.pay(t, "evt_"+uuid.NewString(), id, "499.00"), 200, "")
	expect(t, s.call(t, "POST", "/api/orders/"+id.String()+"/status", c.restaurant.Token, `{"status":"ACCEPTED"}`), 200, "")
	expect(t, s.call(t, "POST", "/api/orders/"+id.String()+"/status", c.restaurant.Token, `{"status":"READY"}`), 200, "")
	return id
}

// P1-08/D08: two eval cohorts provisioned at the same point never see each
// other's riders, even when the other cohort's rider is much nearer.
func TestCohortIsolationGhostRiders(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	near := geo.Point{Lat: 19.0760, Lng: 72.8777}
	a := s.cohort(t, 1, near)
	b := s.cohort(t, 1, near)
	s.mustPing(t, b.riders[0], geo.Destination(near, 0, 50))   // ghost: nearer, other cohort
	s.mustPing(t, a.riders[0], geo.Destination(near, 0, 1400)) // own cohort, farther
	id := s.evalReadyOrder(t, a)
	s.drainJobs(t)
	if o := offersOf(t, s, id); len(o) != 1 || o[0].RiderID != a.riders[0].ID {
		t.Fatalf("cohort isolation violated: %+v", o)
	}
	exactEmptyOffers(t, s.call(t, "GET", "/api/riders/"+b.riders[0].ID.String()+"/offers", b.riders[0].Token, nil))
	assertP1Invariants(t, s)
}

// D08: a cohort with zero riders falls back only to genuinely pinging fresh
// riders; seed-only riders (never pinged) are not used.
func TestZeroRiderCohortFallbackGenuinePingOnly(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	near := geo.Point{Lat: 48.8566, Lng: 2.3522}
	donor := s.cohort(t, 2, near) // both riders have seed samples in their own scope
	empty := s.cohort(t, 0, near)
	// Rider 0 stays seed-only; rider 1 pings genuinely (farther than the
	// nearest seed offset is irrelevant: seed riders are not in the global index).
	s.mustPing(t, donor.riders[1], geo.Destination(near, 180, 1800))
	id := s.evalReadyOrder(t, empty)
	s.drainJobs(t)
	o := offersOf(t, s, id)
	if len(o) != 1 || o[0].RiderID != donor.riders[1].ID {
		t.Fatalf("fallback must pick the genuinely pinging rider: %+v", o)
	}
	var fallback bool
	if err := s.pool.QueryRow(context.Background(), `SELECT (payload->>'fallback')::bool FROM order_events WHERE order_id=$1 AND type='offer_created'`, id).Scan(&fallback); err != nil || !fallback {
		t.Fatalf("evidence must record the fallback: %v %v", fallback, err)
	}
	// A cohort that HAS riders never falls back, even if none is fresh.
	donorOrder := s.evalReadyOrder(t, donor)
	s.setSample(t, donor.riders[0].ID, donor.scope, 0, 0)
	s.drainJobs(t)
	for _, off := range offersOf(t, s, donorOrder) {
		if off.RiderID != donor.riders[0].ID && off.RiderID != donor.riders[1].ID {
			t.Fatalf("non-empty cohort used a foreign rider: %+v", off)
		}
	}
	assertP1Invariants(t, s)
}

// A05/P1-08: dispatch works at global coordinates (negative longitude,
// southern hemisphere, near the antimeridian) with no geofence.
func TestDispatchGlobalCoordinates(t *testing.T) {
	for _, near := range []geo.Point{{Lat: 51.5074, Lng: -0.1278}, {Lat: -33.8688, Lng: 151.2093}, {Lat: -17.7134, Lng: 179.9}} {
		t.Run(fmt.Sprintf("%v,%v", near.Lat, near.Lng), func(t *testing.T) {
			s := newStack(t, stackOpts{evalMode: true})
			c := s.cohort(t, 2, near)
			s.mustPing(t, c.riders[0], geo.Destination(near, 270, 900))
			s.mustPing(t, c.riders[1], geo.Destination(near, 90, 400))
			id := s.evalReadyOrder(t, c)
			s.drainJobs(t)
			if o := offersOf(t, s, id); len(o) != 1 || o[0].RiderID != c.riders[1].ID {
				t.Fatalf("nearest at %v: %+v", near, o)
			}
			assertP1Invariants(t, s)
		})
	}
}
