package main

import (
	"time"

	h3 "github.com/uber/h3-go/v4"
)

type demandOrder struct {
	Lat, Lng float64
	Status   string
}
type supplySlot struct {
	Lat, Lng float64
	Free     bool
	LastSeen time.Time
}

// AggregateDemandSupply is deliberately independent of dispatch. It counts
// only READY demand and genuinely free, fresh rider slots in each H3 cell.
func AggregateDemandSupply(orders []demandOrder, slots []supplySlot, resolution int, now time.Time, freshness time.Duration) (map[string]int, map[string]int, error) {
	demand, supply := map[string]int{}, map[string]int{}
	for _, order := range orders {
		if order.Status != "READY" {
			continue
		}
		cell, err := h3.LatLngToCellString(order.Lat, order.Lng, resolution)
		if err != nil {
			return nil, nil, err
		}
		demand[cell]++
	}
	for _, slot := range slots {
		if !slot.Free || slot.LastSeen.IsZero() || now.Sub(slot.LastSeen) > freshness {
			continue
		}
		cell, err := h3.LatLngToCellString(slot.Lat, slot.Lng, resolution)
		if err != nil {
			return nil, nil, err
		}
		supply[cell]++
	}
	return demand, supply, nil
}
