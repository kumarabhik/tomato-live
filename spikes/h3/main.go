package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/uber/h3-go/v4"
)

type point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

func main() {
	points := []point{{12.9716, 77.5946}, {12.9718, 77.5949}, {51.5074, -.1278}, {-33.8688, 151.2093}}
	cells := map[string]int{}
	for _, p := range points {
		cell, err := h3.LatLngToCellString(p.Lat, p.Lng, 8)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		cells[cell]++
	}
	out, _ := json.MarshalIndent(map[string]any{"release": "h3-go/v4@v4.6.0", "resolution": 8, "cells": cells}, "", "  ")
	fmt.Println(string(out))
}
