package osrm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tomatolive/internal/domain/geo"
	"tomatolive/internal/observability"
)

// Table returns the directed travel-time (seconds) and distance (metres)
// matrices between every pair of points from OSRM's documented Table service
// (`GET /table/v1/{profile}/{coords}?annotations=duration,distance`), used by
// the optional batching planner (P5, ADR D38). Same conventions as Legs:
// longitude first, a bounded snap radius so out-of-extract points fail, a
// hard timeout and bounded decoding. Any failure is an error; the caller then
// uses the heuristic matrix. Never called inside a database transaction.
func (c *Client) Table(ctx context.Context, points []geo.Point) (dur, dist [][]int64, err error) {
	defer func() {
		switch {
		case err == nil:
			observability.ETAProvider("osrm_table", "ok")
		case errors.Is(err, context.DeadlineExceeded):
			observability.ETAProvider("osrm_table", "timeout")
		default:
			observability.ETAProvider("osrm_table", "error")
		}
	}()
	if len(points) < 2 {
		return nil, nil, errors.New("osrm: table needs at least two points")
	}
	if len(points) > MaxWaypoints {
		return nil, nil, fmt.Errorf("osrm: %d table points exceeds %d", len(points), MaxWaypoints)
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	profile := c.Profile
	if profile == "" {
		profile = "driving"
	}
	u := strings.TrimRight(c.BaseURL, "/") + "/table/v1/" + url.PathEscape(profile) + "/" +
		url.PathEscape(coordinatePath(points)) + "?annotations=duration,distance&radiuses=" +
		url.QueryEscape(radiuses(len(points), c.SnapRadiusMeters))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, err
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("osrm: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		Code      string       `json:"code"`
		Durations [][]*float64 `json:"durations"`
		Distances [][]*float64 `json:"distances"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return nil, nil, fmt.Errorf("osrm: decode table (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || out.Code != "Ok" {
		return nil, nil, fmt.Errorf("osrm: table HTTP %d code %q", resp.StatusCode, out.Code)
	}
	if dur, err = squareMatrix(out.Durations, len(points)); err != nil {
		return nil, nil, fmt.Errorf("osrm: durations: %w", err)
	}
	if dist, err = squareMatrix(out.Distances, len(points)); err != nil {
		return nil, nil, fmt.Errorf("osrm: distances: %w", err)
	}
	return dur, dist, nil
}

// squareMatrix converts an n×n matrix of nullable floats (null = unroutable)
// to rounded-up integers, rejecting any missing, negative or non-finite cell.
func squareMatrix(m [][]*float64, n int) ([][]int64, error) {
	if len(m) != n {
		return nil, fmt.Errorf("%d rows, want %d", len(m), n)
	}
	out := make([][]int64, n)
	for i, row := range m {
		if len(row) != n {
			return nil, fmt.Errorf("row %d has %d cells, want %d", i, len(row), n)
		}
		out[i] = make([]int64, n)
		for j, v := range row {
			if v == nil || *v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
				return nil, fmt.Errorf("cell %d,%d unroutable", i, j)
			}
			out[i][j] = int64(math.Ceil(*v))
		}
	}
	return out, nil
}
