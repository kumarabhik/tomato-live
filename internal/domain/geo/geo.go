// Package geo holds coordinate validation and spherical helpers.
package geo

import (
	"errors"
	"math"
)

// Redis GEO supports latitudes within ±85.05112878 and longitudes within ±180.
const (
	MaxLat      = 85.05112878
	MaxLng      = 180.0
	earthRadius = 6371008.8 // metres, mean radius
)

// ErrInvalidCoordinate is returned for non-finite or out-of-range values.
var ErrInvalidCoordinate = errors.New("coordinate out of supported range")

// Point is a WGS84 coordinate pair.
type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Validate checks that p is finite and indexable by Redis GEO. There is no
// city geofence (EVAL_COMPATIBILITY A05).
func (p Point) Validate() error {
	if math.IsNaN(p.Lat) || math.IsNaN(p.Lng) || math.IsInf(p.Lat, 0) || math.IsInf(p.Lng, 0) {
		return ErrInvalidCoordinate
	}
	if p.Lat < -MaxLat || p.Lat > MaxLat || p.Lng < -MaxLng || p.Lng > MaxLng {
		return ErrInvalidCoordinate
	}
	return nil
}

func rad(d float64) float64 { return d * math.Pi / 180 }
func deg(r float64) float64 { return r * 180 / math.Pi }

// HaversineMeters returns the great-circle distance between a and b.
func HaversineMeters(a, b Point) float64 {
	dLat := rad(b.Lat - a.Lat)
	dLng := rad(b.Lng - a.Lng)
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(rad(a.Lat))*math.Cos(rad(b.Lat))*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadius * math.Asin(math.Min(1, math.Sqrt(h)))
}

// Destination returns the point reached from p travelling distance metres on
// the initial bearing (degrees clockwise from north). Longitude is wrapped to
// [-180, 180]. If the result leaves the supported latitude band, the bearing
// is reflected (north<->south) so seeded offsets stay valid near the poles.
func Destination(p Point, bearingDeg, distance float64) Point {
	out := destination(p, bearingDeg, distance)
	if out.Validate() != nil {
		out = destination(p, 180-bearingDeg, distance)
	}
	return out
}

func destination(p Point, bearingDeg, distance float64) Point {
	δ := distance / earthRadius
	θ := rad(bearingDeg)
	φ1, λ1 := rad(p.Lat), rad(p.Lng)
	φ2 := math.Asin(math.Sin(φ1)*math.Cos(δ) + math.Cos(φ1)*math.Sin(δ)*math.Cos(θ))
	λ2 := λ1 + math.Atan2(math.Sin(θ)*math.Sin(δ)*math.Cos(φ1), math.Cos(δ)-math.Sin(φ1)*math.Sin(φ2))
	lng := math.Mod(deg(λ2)+540, 360) - 180
	if lng == -180 {
		lng = 180
	}
	return Point{Lat: deg(φ2), Lng: lng}
}
