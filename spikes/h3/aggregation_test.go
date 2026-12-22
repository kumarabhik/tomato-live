package main

import (
	"testing"
	"time"
)

func TestAggregateDemandSupplyUsesReadyAndFreshFreeSlots(t *testing.T) {
	now := time.Unix(100, 0)
	d, s, err := AggregateDemandSupply([]demandOrder{{12.9716, 77.5946, "READY"}, {12.9716, 77.5946, "PICKED_UP"}}, []supplySlot{{12.9716, 77.5946, true, now.Add(-time.Second)}, {12.9716, 77.5946, false, now}, {12.9716, 77.5946, true, now.Add(-2 * time.Minute)}}, 8, now, time.Minute)
	if err != nil || len(d) != 1 || len(s) != 1 {
		t.Fatalf("demand=%v supply=%v err=%v", d, s, err)
	}
	for _, n := range d {
		if n != 1 {
			t.Fatalf("demand=%v", d)
		}
	}
	for _, n := range s {
		if n != 1 {
			t.Fatalf("supply=%v", s)
		}
	}
}
