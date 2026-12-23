// Package batchtest builds deterministic batching problems for tests and
// benchmarks (no production use).
package batchtest

import (
	"math"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/batch"
	"tomatolive/internal/domain/geo"
)

// Now is the fixed planning time.
var Now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

// At is dx metres east and dy metres north of a Delhi origin.
func At(dx, dy float64) geo.Point {
	const lat0, lng0 = 28.6139, 77.2090
	return geo.Point{Lat: lat0 + dy/111320, Lng: lng0 + dx/(111320*math.Cos(lat0*math.Pi/180))}
}

// Order is one order of a fixture.
type Order struct {
	ID              uuid.UUID
	Pickup, Dropoff geo.Point
	Promise         time.Duration // from Now
	PickedUp        bool
}

// NewOrder returns an order with a fresh id.
func NewOrder(pickup, dropoff geo.Point, promise time.Duration) Order {
	return Order{ID: uuid.New(), Pickup: pickup, Dropoff: dropoff, Promise: promise}
}

// Problem builds existing orders' stops in FIFO plan order followed by the
// new order, with 60 s dwell and the heuristic matrix at 10 m/s, factor 1.
func Problem(start geo.Point, capacity int, existing []Order, nw Order) (batch.Problem, geo.Point) {
	p := batch.Problem{Now: Now, Capacity: capacity, Orders: map[uuid.UUID]batch.OrderInfo{}, Params: batch.DefaultParams()}
	ready := Now.Add(-time.Minute)
	for _, o := range existing {
		p.Orders[o.ID] = batch.OrderInfo{Promise: Now.Add(o.Promise), PickedUp: o.PickedUp, ReadyAt: &ready}
		if !o.PickedUp {
			p.Stops = append(p.Stops, batch.Stop{OrderID: o.ID, Kind: batch.Pickup, Point: o.Pickup, Service: time.Minute})
		}
		p.Stops = append(p.Stops, batch.Stop{OrderID: o.ID, Kind: batch.Dropoff, Point: o.Dropoff, Service: time.Minute})
	}
	p.Orders[nw.ID] = batch.OrderInfo{Promise: Now.Add(nw.Promise), New: true, ReadyAt: &ready}
	p.Stops = append(p.Stops,
		batch.Stop{OrderID: nw.ID, Kind: batch.Pickup, Point: nw.Pickup, Service: time.Minute},
		batch.Stop{OrderID: nw.ID, Kind: batch.Dropoff, Point: nw.Dropoff, Service: time.Minute})
	p.Durations, p.Distances = batch.HeuristicMatrix(batch.Points(start, p.Stops), 1, 10)
	return p, start
}

// Random returns a random 1-existing-order + new-order problem in a 6 km
// square (existing order picked up with probability 1/3).
func Random(rng *rand.Rand) (batch.Problem, geo.Point) {
	pt := func() geo.Point { return At(rng.Float64()*6000-3000, rng.Float64()*6000-3000) }
	a := NewOrder(pt(), pt(), time.Duration(10+rng.IntN(40))*time.Minute)
	a.PickedUp = rng.IntN(3) == 0
	b := NewOrder(pt(), pt(), time.Duration(10+rng.IntN(40))*time.Minute)
	return Problem(pt(), 2, []Order{a}, b)
}

// Compatible returns the canonical batchable pair: neighbouring restaurants,
// neighbouring customers in the same direction.
func Compatible() (batch.Problem, geo.Point, Order, Order) {
	a := NewOrder(At(300, 0), At(3000, 0), 40*time.Minute)
	b := NewOrder(At(350, 50), At(3100, 80), 40*time.Minute)
	p, s := Problem(At(0, 0), 2, []Order{a}, b)
	return p, s, a, b
}
