package eta

import (
	"testing"
	"time"

	"tomatolive/internal/domain/geo"
)

func TestTravelSecondsDesignExample(t *testing.T) {
	a := geo.Point{Lat: 12.9716, Lng: 77.5946}
	b := geo.Destination(a, 90, 1000)
	if got := TravelSeconds(a, b, 1.3, 5); got < 259 || got > 261 {
		t.Fatalf("1km*1.3@5m/s want ~260s, got %d", got)
	}
	if TravelSeconds(a, a, 1.3, 5) != 0 {
		t.Fatal("zero distance")
	}
}

func TestPromiseComposition(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	a := geo.Point{Lat: 12.9716, Lng: 77.5946}
	b := geo.Destination(a, 0, 1000)
	p := Params{PrepEstimate: 900 * time.Second, DispatchAllowance: 120 * time.Second, PickupDwell: 60 * time.Second, PromiseBuffer: 300 * time.Second, RoadFactor: 1.3, SpeedMPS: 5}
	got := Promise(created, a, b, p)
	travel := time.Duration(TravelSeconds(a, b, 1.3, 5)) * time.Second
	want := created.Add(1380*time.Second + travel)
	if !got.Equal(want) {
		t.Fatalf("want %v got %v", want, got)
	}
}
