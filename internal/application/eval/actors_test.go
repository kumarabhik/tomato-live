package eval

import (
	"testing"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/domain/geo"
)

func TestParseExactShape(t *testing.T) {
	r, err := ParseRequest([]byte(`{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Riders != 100 || r.Restaurants != 10 || r.Customers != 200 || r.RiderCapacity != 2 || r.Near != (geo.Point{Lat: 12.9716, Lng: 77.5946}) {
		t.Fatalf("%+v", r)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]apperr.Kind{
		`{}`:                                    apperr.KindInvalid,
		`{"riders":1,"near":{"lat":1,"lng":1}}`: apperr.KindInvalid, // capacity missing
		`{"riders":-1,"near":{"lat":1,"lng":1},"rider_capacity":2}`:   apperr.KindInvalid,
		`{"riders":1.5,"near":{"lat":1,"lng":1},"rider_capacity":2}`:  apperr.KindInvalid,
		`{"riders":2001,"near":{"lat":1,"lng":1},"rider_capacity":2}`: apperr.KindInvalid,
		`{"riders":1,"near":{"lat":1,"lng":1},"rider_capacity":0}`:    apperr.KindInvalid,
		`{"riders":1,"near":{"lat":1,"lng":1},"rider_capacity":11}`:   apperr.KindInvalid,
		`{"riders":1,"near":{"lat":"1","lng":1},"rider_capacity":2}`:  apperr.KindInvalid,
		`{"riders":1,"near":{"lat":86,"lng":1},"rider_capacity":2}`:   apperr.KindUnprocessable,
		`{"riders":1,"near":{"lat":1,"lng":-181},"rider_capacity":2}`: apperr.KindUnprocessable,
		`[]`: apperr.KindInvalid,
	}
	for body, kind := range cases {
		_, err := ParseRequest([]byte(body))
		e, ok := apperr.As(err)
		if !ok || e.Kind != kind {
			t.Fatalf("%s: want kind %d, got %v", body, kind, err)
		}
	}
	if _, err := ParseRequest([]byte(`{"customers":3,"near":{"lat":51.5,"lng":-0.12}}`)); err != nil {
		t.Fatalf("zero riders without capacity should be valid: %v", err)
	}
}

func TestSeededPositionsDeterministicAndBounded(t *testing.T) {
	cohort := uuid.MustParse("11111111-2222-4333-8444-555555555555")
	for _, near := range []geo.Point{{Lat: 12.9716, Lng: 77.5946}, {Lat: 28.6139, Lng: 77.209}, {Lat: 51.5074, Lng: -0.1278}, {Lat: 0, Lng: 179.999}, {Lat: 85.05, Lng: 0}} {
		for i := 0; i < 200; i++ {
			p := RiderOffset(cohort, i, near)
			if p != RiderOffset(cohort, i, near) {
				t.Fatal("not deterministic")
			}
			if p.Validate() != nil {
				t.Fatalf("invalid seeded point %v near %v", p, near)
			}
			d := geo.HaversineMeters(near, p)
			if d < 299.5 || d > 1500.5 {
				t.Fatalf("rider offset %v m outside 300-1500 near %v", d, near)
			}
			c := CustomerDropoff(cohort, i, near)
			if c.Validate() != nil {
				t.Fatalf("invalid customer point %v", c)
			}
		}
	}
	c := BuildCohort(cohort, Request{Riders: 3, Restaurants: 2, Customers: 4, Near: geo.Point{Lat: 12.9716, Lng: 77.5946}, RiderCapacity: 2})
	for _, r := range c.Restaurants {
		if r.Pickup != (geo.Point{Lat: 12.9716, Lng: 77.5946}) {
			t.Fatal("restaurants must be exactly at near")
		}
	}
	if len(c.Riders) != 3 || len(c.Customers) != 4 || c.Riders[0].Capacity != 2 {
		t.Fatalf("%+v", c)
	}
}
