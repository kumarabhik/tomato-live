// Package eta holds the deterministic heuristic travel and promise model.
// All parameters are configured assumptions, not measured data (design §10.1).
package eta

import (
	"math"
	"time"

	"tomatolive/internal/domain/geo"
)

// Params are the configurable heuristic inputs.
type Params struct {
	PrepEstimate      time.Duration
	DispatchAllowance time.Duration
	PickupDwell       time.Duration
	DropoffDwell      time.Duration // service time at another customer's dropoff (live ETA)
	PromiseBuffer     time.Duration
	RoadFactor        float64
	SpeedMPS          float64
}

// TravelSeconds = distance_m * road_factor / speed, rounded up.
// Example: 1 km, k=1.3, 5 m/s -> 260 s.
func TravelSeconds(a, b geo.Point, roadFactor, speedMPS float64) int64 {
	if speedMPS <= 0 {
		return 0
	}
	return int64(math.Ceil(geo.HaversineMeters(a, b) * roadFactor / speedMPS))
}

// Promise computes the stable promised delivery time stored at creation:
// created + prep + dispatch allowance + pickup dwell + travel + buffer.
// It is never overwritten by live ETA updates.
func Promise(created time.Time, pickup, dropoff geo.Point, p Params) time.Time {
	travel := time.Duration(TravelSeconds(pickup, dropoff, p.RoadFactor, p.SpeedMPS)) * time.Second
	return created.Add(p.PrepEstimate + p.DispatchAllowance + p.PickupDwell + travel + p.PromiseBuffer).UTC()
}
