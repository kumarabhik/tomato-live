// Package vroom is the optional route-solver adapter for batching (ROADMAP
// P5-02, ADR D38; OSS matrix: VROOM, kind Engine). It sends a problem to an
// unmodified upstream VROOM v1.15.0 solver behind its upstream HTTP wrapper
// vroom-express v0.12.0 (image ghcr.io/vroom-project/vroom-docker:v1.15.0,
// BSD-2-Clause), using only features documented in that tag's docs/API.md:
//
//   - one vehicle (the rider) with start_index 0, no end (open route) and
//     capacity [free capacity];
//   - a shipment (pickup + delivery, amount [1]) per order not yet picked up;
//   - a job with delivery [1] per order already in the bag ("delivery-related
//     amounts for jobs are loaded at vehicle start");
//   - a hard time window [0, deadline] on every delivery, where the deadline
//     comes from domain/batch.Deadline (existing promises and detour bounds);
//   - priority 100 on existing orders, so VROOM never trades one away;
//   - our own directed matrices (durations in seconds, distances in metres)
//     under the "car" profile, so VROOM does no routing itself.
//
// The request/response shape follows Codex's isolated proof of concept in
// spikes/vroom/batch07 (same repository). VROOM's answer is mapped back to
// stop indices and returned as an untrusted proposal: the caller validates it
// with domain/batch.Evaluate. Never called inside a database transaction.
package vroom

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"tomatolive/internal/application/batching"
	"tomatolive/internal/domain/batch"
)

// Client is the VROOM engine.
type Client struct {
	BaseURL string // vroom-express, e.g. http://vroom:3000
	HTTP    *http.Client
}

// Name labels decisions made from this engine.
func (c *Client) Name() string { return "vroom" }

type step struct {
	ID            int        `json:"id"`
	LocationIndex int        `json:"location_index"`
	Service       int64      `json:"service,omitempty"`
	TimeWindows   [][2]int64 `json:"time_windows,omitempty"`
}

type shipment struct {
	Amount   []int `json:"amount"`
	Priority int   `json:"priority,omitempty"`
	Pickup   step  `json:"pickup"`
	Delivery step  `json:"delivery"`
}

type job struct {
	ID            int        `json:"id"`
	LocationIndex int        `json:"location_index"`
	Service       int64      `json:"service,omitempty"`
	Delivery      []int      `json:"delivery"`
	Priority      int        `json:"priority,omitempty"`
	TimeWindows   [][2]int64 `json:"time_windows,omitempty"`
}

type vehicle struct {
	ID         int    `json:"id"`
	Profile    string `json:"profile"`
	StartIndex int    `json:"start_index"`
	Capacity   []int  `json:"capacity"`
}

type matrix struct {
	Durations [][]int64 `json:"durations"`
	Distances [][]int64 `json:"distances"`
}

// Request is the VROOM input (exported for tests and benchmarks).
type Request struct {
	Vehicles  []vehicle         `json:"vehicles"`
	Jobs      []job             `json:"jobs,omitempty"`
	Shipments []shipment        `json:"shipments,omitempty"`
	Matrices  map[string]matrix `json:"matrices"`
}

type response struct {
	Code       int    `json:"code"`
	Error      string `json:"error"`
	Unassigned []struct {
		ID int `json:"id"`
	} `json:"unassigned"`
	Routes []struct {
		Steps []struct {
			Type string `json:"type"`
			ID   *int   `json:"id"`
		} `json:"steps"`
	} `json:"routes"`
}

// BuildRequest maps a problem to a VROOM request. Task ids are stop index+1
// (unique across all steps), so the answer maps back without ambiguity.
func BuildRequest(p batch.Problem) (Request, error) {
	base, err := p.BaselinePlan()
	if err != nil {
		return Request{}, err
	}
	pickup := map[string]int{}
	for i, s := range p.Stops {
		pickup[s.OrderID.String()+string(s.Kind)] = i
	}
	req := Request{
		Vehicles: []vehicle{{ID: 1, Profile: "car", StartIndex: 0, Capacity: []int{p.Capacity}}},
		Matrices: map[string]matrix{"car": {Durations: p.Durations, Distances: p.Distances}},
	}
	for _, id := range p.SortedOrders() {
		info := p.Orders[id]
		deadline := int64(p.Deadline(id, base).Sub(p.Now) / time.Second)
		if deadline < 0 {
			return Request{}, fmt.Errorf("vroom: deadline already passed for an order")
		}
		tw := [][2]int64{{0, deadline}}
		prio := 100
		if info.New {
			prio = 0
		}
		d := pickup[id.String()+string(batch.Dropoff)]
		if info.PickedUp {
			req.Jobs = append(req.Jobs, job{ID: d + 1, LocationIndex: d + 1, Service: secs(p.Stops[d].Service),
				Delivery: []int{1}, Priority: prio, TimeWindows: tw})
			continue
		}
		pi := pickup[id.String()+string(batch.Pickup)]
		req.Shipments = append(req.Shipments, shipment{Amount: []int{1}, Priority: prio,
			Pickup:   step{ID: pi + 1, LocationIndex: pi + 1, Service: secs(p.Stops[pi].Service)},
			Delivery: step{ID: d + 1, LocationIndex: d + 1, Service: secs(p.Stops[d].Service), TimeWindows: tw}})
	}
	return req, nil
}

func secs(d time.Duration) int64 { return int64(d / time.Second) }

// Solve posts the problem and maps VROOM's route back to stop indices.
// Unassigned tasks mean VROOM found no route meeting the hard windows and
// capacity: batching.ErrInfeasible. Malformed answers are errors.
func (c *Client) Solve(ctx context.Context, p batch.Problem) ([]int, error) {
	req, err := BuildRequest(p)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(hr)
	if err != nil {
		return nil, fmt.Errorf("vroom: %w", err)
	}
	defer resp.Body.Close()
	var out response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("vroom: decode (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || out.Code != 0 {
		return nil, fmt.Errorf("vroom: HTTP %d code %d: %.200s", resp.StatusCode, out.Code, out.Error)
	}
	if len(out.Unassigned) > 0 {
		return nil, batching.ErrInfeasible
	}
	if len(out.Routes) != 1 {
		return nil, fmt.Errorf("vroom: %d routes for one vehicle", len(out.Routes))
	}
	seq := make([]int, 0, len(p.Stops))
	for _, s := range out.Routes[0].Steps {
		switch s.Type {
		case "start", "end":
			continue
		case "pickup", "delivery", "job":
		default:
			return nil, fmt.Errorf("vroom: unexpected step type %q", s.Type)
		}
		if s.ID == nil || *s.ID < 1 || *s.ID > len(p.Stops) {
			return nil, fmt.Errorf("vroom: step id out of range")
		}
		i := *s.ID - 1
		want := batch.Dropoff
		if s.Type == "pickup" {
			want = batch.Pickup
		}
		if p.Stops[i].Kind != want {
			return nil, fmt.Errorf("vroom: step %d type %s does not match stop kind %s", *s.ID, s.Type, p.Stops[i].Kind)
		}
		seq = append(seq, i)
	}
	return seq, nil
}

var _ batching.Engine = (*Client)(nil)
