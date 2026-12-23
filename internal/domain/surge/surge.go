// Package surge is the optional H3 zone demand/supply model (P4-02/P4-03,
// design §13.2, ADR D36). It is pure: callers supply orders, rider samples and
// the Redis clock. Zones are cells of the upstream uber/h3-go/v4 library
// (pure Go since v4.6.0); this package never implements H3 indexing itself
// and never uses H3 for the mandatory nearest-rider search.
//
// The aggregation is adapted from Codex's tested spikes/h3/aggregation.go
// (AggregateDemandSupply): only READY demand counts, and only genuinely free
// slots of riders with a fresh location count as supply. Changes: zones are
// keyed by location scope (cohort isolation), freshness is the dispatch rule
// itself (presence.Dispatchable: ONLINE and a trustworthy fix < 55 s, so
// OFFLINE, STALE_POSITION and UNKNOWN riders are never supply), and riders
// carry a free-slot count instead of one row per slot.
package surge

import (
	"errors"
	"math"
	"sort"

	h3 "github.com/uber/h3-go/v4"

	"tomatolive/internal/domain/presence"
)

// DefaultResolution is the frozen design's initial zone size (§13.2).
const DefaultResolution = 8

// ValidResolution bounds the configurable resolution to city-scale cells
// (res 5 ≈ 250 km², res 10 ≈ 0.015 km²).
func ValidResolution(r int) bool { return r >= 5 && r <= 10 }

// ErrResolution is returned for an out-of-range resolution.
var ErrResolution = errors.New("surge: H3 resolution must be 5..10")

// Cell maps a coordinate to its H3 cell string at resolution res.
func Cell(lat, lng float64, res int) (string, error) {
	if !ValidResolution(res) {
		return "", ErrResolution
	}
	return h3.LatLngToCellString(lat, lng, res)
}

// CellCenter returns a cell's centre (for the heatmap).
func CellCenter(cell string) (lat, lng float64, err error) {
	c := h3.CellFromString(cell)
	if !c.IsValid() {
		return 0, 0, errors.New("surge: invalid cell")
	}
	ll, err := c.LatLng()
	return ll.Lat, ll.Lng, err
}

// DemandOrder is one order snapshot (Codex: demandOrder).
type DemandOrder struct {
	Scope    string
	Lat, Lng float64
	Status   string
	// Waiting is false when a live claim (pending offer or assignment)
	// already holds a rider slot for it: that slot is no longer supply, so
	// counting the order as demand too would double count.
	Waiting bool
}

// SupplyRider is one enabled rider with its free slots and latest sample.
type SupplyRider struct {
	Scope     string
	FreeSlots int // capacity minus live (RESERVED/ASSIGNED) claims
	Sample    presence.Sample
}

// ZoneKey identifies a zone within one location scope (cohort isolation:
// two cohorts sharing a cell are different zones).
type ZoneKey struct {
	Scope string `json:"scope"`
	Cell  string `json:"cell"`
}

// Count is the raw demand and free supply of one zone.
type Count struct {
	Demand int `json:"demand"`
	Free   int `json:"free_slots"`
}

// Skipped explains what the aggregation did not count.
type Skipped struct {
	NotWaiting    int `json:"demand_not_waiting"` // not READY, or already holding a live claim
	Full          int `json:"supply_full"`        // no free slot
	Unknown       int `json:"supply_unknown"`     // no presence evidence (never assumed available)
	Offline       int `json:"supply_offline"`
	StalePosition int `json:"supply_stale_position"`
}

// Aggregate counts waiting READY demand and genuinely available supply per
// zone at nowMS (Redis server clock).
func Aggregate(orders []DemandOrder, riders []SupplyRider, res int, nowMS int64) (map[ZoneKey]Count, Skipped, error) {
	var sk Skipped
	if !ValidResolution(res) {
		return nil, sk, ErrResolution
	}
	out := map[ZoneKey]Count{}
	for _, o := range orders {
		if o.Status != "READY" || !o.Waiting {
			sk.NotWaiting++
			continue
		}
		cell, err := h3.LatLngToCellString(o.Lat, o.Lng, res)
		if err != nil {
			return nil, sk, err
		}
		k := ZoneKey{o.Scope, cell}
		c := out[k]
		c.Demand++
		out[k] = c
	}
	for _, r := range riders {
		if r.FreeSlots <= 0 {
			sk.Full++
			continue
		}
		if ok, why := presence.Dispatchable(r.Sample, nowMS); !ok {
			switch why {
			case presence.ReasonUnknown:
				sk.Unknown++
			case presence.ReasonOffline:
				sk.Offline++
			default:
				sk.StalePosition++
			}
			continue
		}
		cell, err := h3.LatLngToCellString(r.Sample.Lat, r.Sample.Lng, res)
		if err != nil {
			return nil, sk, err
		}
		k := ZoneKey{r.Scope, cell}
		c := out[k]
		c.Free += r.FreeSlots
		out[k] = c
	}
	return out, sk, nil
}

// Ratio is demand / max(free, 1) (design §13.2). A zone with demand and no
// free slot is reported separately as zero-supply; the ratio stays finite.
func Ratio(c Count) float64 {
	return float64(c.Demand) / math.Max(float64(c.Free), 1)
}

// Params configure smoothing.
type Params struct {
	Resolution int
	Alpha      float64 // EWMA weight of the newest observation, (0, 1]
	Cap        float64 // ratios are clamped to [0, Cap] before smoothing
	Hysteresis float64 // level-down margin below a threshold
	MaxZones   int     // bound on zones kept per snapshot
}

// DefaultParams are the initial values (ADR D36); not calibrated.
func DefaultParams() Params {
	return Params{Resolution: DefaultResolution, Alpha: 0.5, Cap: 10, Hysteresis: 0.2, MaxZones: 2000}
}

// Thresholds are the smoothed-ratio boundaries of levels 1, 2 and 3.
var Thresholds = [3]float64{1.0, 1.5, 2.5}

// Zone is one smoothed zone in a snapshot.
type Zone struct {
	ZoneKey
	Count
	Ratio      float64 `json:"ratio"`
	Smoothed   float64 `json:"smoothed_ratio"`
	Level      int     `json:"level"`
	ZeroSupply bool    `json:"zero_supply"`
}

// Smooth folds the current counts into the previous zones: EWMA of the
// clamped ratio, levels with hysteresis, decay of zones that disappeared,
// and removal once a decayed zone is negligible. Output is sorted by
// smoothed ratio (desc) then key, and truncated to MaxZones.
func Smooth(prev []Zone, cur map[ZoneKey]Count, p Params) (zones []Zone, truncated bool) {
	old := make(map[ZoneKey]Zone, len(prev))
	for _, z := range prev {
		old[z.ZoneKey] = z
	}
	keys := make(map[ZoneKey]bool, len(cur)+len(prev))
	for k := range cur {
		keys[k] = true
	}
	for k := range old {
		keys[k] = true
	}
	for k := range keys {
		c := cur[k]
		raw := math.Min(Ratio(c), p.Cap)
		z := Zone{ZoneKey: k, Count: c, Ratio: raw, ZeroSupply: c.Demand > 0 && c.Free == 0}
		if o, ok := old[k]; ok {
			z.Smoothed = p.Alpha*raw + (1-p.Alpha)*o.Smoothed
			z.Level = level(z.Smoothed, o.Level, p.Hysteresis)
		} else {
			z.Smoothed = raw
			z.Level = level(raw, 0, p.Hysteresis)
		}
		if c == (Count{}) && z.Smoothed < 0.05 {
			continue // decayed away
		}
		z.Smoothed = math.Round(z.Smoothed*1000) / 1000
		zones = append(zones, z)
	}
	sort.Slice(zones, func(i, j int) bool {
		if zones[i].Smoothed != zones[j].Smoothed {
			return zones[i].Smoothed > zones[j].Smoothed
		}
		if zones[i].Scope != zones[j].Scope {
			return zones[i].Scope < zones[j].Scope
		}
		return zones[i].Cell < zones[j].Cell
	})
	if p.MaxZones > 0 && len(zones) > p.MaxZones {
		zones, truncated = zones[:p.MaxZones], true
	}
	return zones, truncated
}

// level moves up as soon as a threshold is reached and down only once the
// value falls Hysteresis below it, so a ratio oscillating around a boundary
// does not flap.
func level(v float64, prev int, hys float64) int {
	up := 0
	for i, t := range Thresholds {
		if v >= t {
			up = i + 1
		}
	}
	if up >= prev {
		return up
	}
	l := prev
	for l > 0 && v < Thresholds[l-1]-hys {
		l--
	}
	return l
}
