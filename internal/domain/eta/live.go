package eta

import (
	"math"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/presence"
)

// Live stop-aware ETA (design §10, §10.1; ROADMAP P2-02). Pure functions: the
// caller supplies the authorized order facts, the rider's current plan and,
// optionally, leg durations from a routing provider. Nothing here reads a
// clock, Redis or the database.

// StopKind is a plan stop type.
type StopKind string

const (
	Pickup  StopKind = "PICKUP"
	Dropoff StopKind = "DROPOFF"
)

// Stop is one active stop of the rider's plan, in plan order.
type Stop struct {
	OrderID uuid.UUID
	Kind    StopKind
	Point   geo.Point
}

// LocationState is how much the rider's position can be trusted for an ETA.
type LocationState string

const (
	LocationFresh   LocationState = "FRESH"   // heartbeat and trustworthy fix within 60 s
	LocationStale   LocationState = "STALE"   // alive, but no trustworthy fix within 60 s
	LocationOffline LocationState = "OFFLINE" // known heartbeat >= 60 s old
	LocationUnknown LocationState = "UNKNOWN" // no record (never pinged, flush, Redis down)
)

// Fix is the last trustworthy rider position.
type Fix struct {
	Point      geo.Point
	ObservedAt time.Time
}

// LocationFrom classifies a presence sample at nowMS (Redis TIME) and returns
// the trustworthy fix when one exists. A fix is used for an ETA only while it
// is younger than the 60 s offline window.
func LocationFrom(s presence.Sample, nowMS int64) (LocationState, *Fix) {
	var fix *Fix
	if s.Known && s.GoodMS > 0 {
		fix = &Fix{Point: geo.Point{Lat: s.Lat, Lng: s.Lng}, ObservedAt: time.UnixMilli(s.GoodMS).UTC()}
	}
	switch presence.Classify(s, nowMS) {
	case presence.Unknown:
		return LocationUnknown, nil
	case presence.Offline:
		return LocationOffline, fix
	}
	if fix == nil || nowMS-s.GoodMS >= presence.OfflineAfter.Milliseconds() {
		return LocationStale, fix
	}
	return LocationFresh, fix
}

// Path returns the points from the rider's fix through every remaining stop
// up to and including the target order's DROPOFF, and the service time spent
// at the stops strictly before that dropoff (pickup dwell at each pickup,
// dropoff dwell at each other customer's dropoff). before counts only stops
// of OTHER orders (the target's own pickup is service time, not a stop
// "before yours"). ok is false when the plan has no dropoff for the target
// (no ETA can be derived from it).
func Path(from geo.Point, stops []Stop, target uuid.UUID, p Params) (points []geo.Point, dwell time.Duration, before int, ok bool) {
	points = append(points, from)
	for _, st := range stops {
		points = append(points, st.Point)
		if st.OrderID == target && st.Kind == Dropoff {
			return points, dwell, before, true
		}
		if st.OrderID != target {
			before++
		}
		if st.Kind == Pickup {
			dwell += p.PickupDwell
		} else {
			dwell += p.DropoffDwell
		}
	}
	return nil, 0, 0, false
}

// HeuristicLegs is the deterministic leg model: Haversine * road factor at
// the configured speed, per consecutive pair of points.
func HeuristicLegs(points []geo.Point, p Params) []int64 {
	legs := make([]int64, 0, len(points))
	for i := 1; i < len(points); i++ {
		legs = append(legs, TravelSeconds(points[i-1], points[i], p.RoadFactor, p.SpeedMPS))
	}
	return legs
}

// Input is everything the estimator needs, read by the caller.
type Input struct {
	OrderID    uuid.UUID
	Status     order.Status
	Now        time.Time
	PromisedAt time.Time
	PrepDueAt  *time.Time
	Pickup     geo.Point
	Dropoff    geo.Point
	// Assigned is true only for the order's current active assignment.
	Assigned bool
	Location LocationState
	Fix      *Fix
	Stops    []Stop // the assigned rider's active plan, in order
	// Legs are travel seconds for each leg of Path(...) when a routing
	// provider answered; nil means use HeuristicLegs. Method names the source.
	Legs   []int64
	Method string
}

// Result is the live estimate. ETASeconds is nil whenever no honest estimate
// exists; Reason then says why. Stale marks an estimate withheld because the
// rider's location cannot be trusted.
type Result struct {
	ETASeconds   *int64     `json:"eta_seconds"`
	ArrivalAt    *time.Time `json:"estimated_delivery_at"`
	RangeSeconds *[2]int64  `json:"eta_range_seconds"`
	Method       string     `json:"eta_method"`
	Confidence   string     `json:"confidence"`
	Stale        bool       `json:"stale"`
	Reason       string     `json:"reason,omitempty"`
	StopsBefore  int        `json:"stops_before"`
	PromisedAt   time.Time  `json:"promised_at"`
	AtRisk       bool       `json:"at_risk"`
	GeneratedAt  time.Time  `json:"generated_at"`
	LocationAt   *time.Time `json:"location_observed_at"`
}

// Reasons for a missing or rough estimate.
const (
	ReasonRoughPreDispatch = "ROUGH_PRE_DISPATCH"
	ReasonAwaitingRider    = "AWAITING_RIDER"
	ReasonLocationUnknown  = "RIDER_LOCATION_UNKNOWN"
	ReasonLocationStale    = "RIDER_LOCATION_STALE"
	ReasonRiderOffline     = "RIDER_OFFLINE"
	ReasonPlanUnavailable  = "ROUTE_PLAN_UNAVAILABLE"
	ReasonDelivered        = "DELIVERED"
	ReasonCancelled        = "CANCELLED"
)

// Estimate applies the stage table of design §10.1. Live estimates are never
// forced to decrease; they are recomputed from current inputs every time.
func Estimate(in Input, p Params) Result {
	r := Result{PromisedAt: in.PromisedAt, GeneratedAt: in.Now, Method: "heuristic", Confidence: "none"}
	if in.Fix != nil {
		t := in.Fix.ObservedAt
		r.LocationAt = &t
	}
	switch in.Status {
	case order.Delivered:
		r.Reason = ReasonDelivered
		return r
	case order.Cancelled:
		r.Reason = ReasonCancelled
		return r
	case order.Placed, order.Accepted:
		prep := p.PrepEstimate
		if in.Status == order.Accepted && in.PrepDueAt != nil {
			prep = max(0, in.PrepDueAt.Sub(in.Now))
		}
		travel := time.Duration(TravelSeconds(in.Pickup, in.Dropoff, p.RoadFactor, p.SpeedMPS)) * time.Second
		return finish(r, in, prep+p.DispatchAllowance+p.PickupDwell+travel, "low", ReasonRoughPreDispatch)
	}
	// READY or PICKED_UP.
	if !in.Assigned {
		r.Reason = ReasonAwaitingRider
		return r
	}
	switch in.Location {
	case LocationUnknown:
		r.Stale, r.Reason = true, ReasonLocationUnknown
		return r
	case LocationOffline:
		r.Stale, r.Reason = true, ReasonRiderOffline
		return r
	case LocationStale:
		r.Stale, r.Reason = true, ReasonLocationStale
		return r
	}
	points, dwell, before, ok := Path(in.Fix.Point, in.Stops, in.OrderID, p)
	if !ok {
		r.Reason = ReasonPlanUnavailable
		return r
	}
	legs := in.Legs
	if len(legs) != len(points)-1 {
		legs = HeuristicLegs(points, p)
	} else if in.Method != "" {
		r.Method = in.Method
	}
	var travel int64
	for _, l := range legs {
		travel += l
	}
	r.StopsBefore = before
	conf := "low"
	if in.Now.Sub(in.Fix.ObservedAt) <= 15*time.Second {
		conf = "medium" // never "high": the model is uncalibrated (design §10.1)
	}
	return finish(r, in, time.Duration(travel)*time.Second+dwell, conf, "")
}

func finish(r Result, in Input, d time.Duration, conf, reason string) Result {
	secs := int64(math.Ceil(d.Seconds()))
	at := in.Now.Add(time.Duration(secs) * time.Second).UTC()
	lo, hi := int64(math.Floor(float64(secs)*0.8)), int64(math.Ceil(float64(secs)*1.5))
	r.ETASeconds, r.ArrivalAt, r.RangeSeconds = &secs, &at, &[2]int64{lo, hi}
	r.Confidence, r.Reason = conf, reason
	r.AtRisk = at.After(in.PromisedAt)
	return r
}
