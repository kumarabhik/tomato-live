package geo

import (
	"math"
	"testing"
)

func TestValidate(t *testing.T) {
	good := []Point{{12.9716, 77.5946}, {28.6139, 77.2090}, {51.5074, -0.1278}, {-33.86, 151.2}, {85.05112878, -180}, {-85.05112878, 180}}
	for _, p := range good {
		if err := p.Validate(); err != nil {
			t.Fatalf("%v: %v", p, err)
		}
	}
	bad := []Point{{85.06, 0}, {-90, 0}, {0, 180.0001}, {math.NaN(), 0}, {0, math.Inf(1)}}
	for _, p := range bad {
		if p.Validate() == nil {
			t.Fatalf("%v should be invalid", p)
		}
	}
}

func TestHaversineAndDestination(t *testing.T) {
	origin := Point{12.9716, 77.5946}
	for _, d := range []float64{300, 1000, 1500} {
		for _, b := range []float64{0, 45, 137, 270, 359} {
			q := Destination(origin, b, d)
			got := HaversineMeters(origin, q)
			if math.Abs(got-d) > 0.5 {
				t.Fatalf("bearing %v distance %v: round trip %v", b, d, got)
			}
		}
	}
}

func TestDestinationWrapsAndReflects(t *testing.T) {
	q := Destination(Point{0, 179.999}, 90, 1000)
	if q.Validate() != nil || q.Lng > -179 {
		t.Fatalf("expected wrap to negative longitude, got %v", q)
	}
	q = Destination(Point{85.05, 10}, 0, 1500)
	if q.Validate() != nil {
		t.Fatalf("expected reflection inside band, got %v", q)
	}
	if math.Abs(HaversineMeters(Point{85.05, 10}, q)-1500) > 0.5 {
		t.Fatal("reflected distance wrong")
	}
}
