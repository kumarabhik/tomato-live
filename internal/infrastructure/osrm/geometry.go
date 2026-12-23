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

	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/domain/geo"
)

// MaxGeometryPoints bounds the decoded line of one route.
const MaxGeometryPoints = 20000

type geometryResponse struct {
	Code   string `json:"code"`
	Routes []struct {
		Distance *float64 `json:"distance"`
		Duration *float64 `json:"duration"`
		Geometry struct {
			Type        string       `json:"type"`
			Coordinates [][2]float64 `json:"coordinates"`
		} `json:"geometry"`
	} `json:"routes"`
}

// Geometry returns the road line through points in order (OSRM route
// service, overview=full, GeoJSON), for drawing the rider's plan on a map
// (frontend F2-05, ADR D40). Like Legs it enforces the snap radius, so a
// point outside the loaded extract is an error rather than an invented
// line. It is read-only, bounded and never called inside a transaction.
func (c *Client) Geometry(ctx context.Context, points []geo.Point) (readmodel.Geometry, error) {
	if len(points) < 2 {
		return readmodel.Geometry{}, errors.New("osrm: need at least two points")
	}
	if len(points) > MaxWaypoints {
		return readmodel.Geometry{}, fmt.Errorf("osrm: %d waypoints exceeds %d", len(points), MaxWaypoints)
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	// A full line is larger than a legs-only answer; allow a little longer.
	ctx, cancel := context.WithTimeout(ctx, 2*timeout)
	defer cancel()
	profile := c.Profile
	if profile == "" {
		profile = "driving"
	}
	u := strings.TrimRight(c.BaseURL, "/") + "/route/v1/" + url.PathEscape(profile) + "/" +
		url.PathEscape(coordinatePath(points)) + "?overview=full&geometries=geojson&steps=false&radiuses=" +
		url.QueryEscape(radiuses(len(points), c.SnapRadiusMeters))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return readmodel.Geometry{}, err
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return readmodel.Geometry{}, fmt.Errorf("osrm: %w", err)
	}
	defer resp.Body.Close()
	var out geometryResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return readmodel.Geometry{}, fmt.Errorf("osrm: decode (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || out.Code != "Ok" || len(out.Routes) == 0 {
		return readmodel.Geometry{}, fmt.Errorf("osrm: HTTP %d code %q", resp.StatusCode, out.Code)
	}
	r := out.Routes[0]
	if r.Geometry.Type != "LineString" || len(r.Geometry.Coordinates) < 2 || len(r.Geometry.Coordinates) > MaxGeometryPoints {
		return readmodel.Geometry{}, fmt.Errorf("osrm: unusable geometry (%s, %d points)", r.Geometry.Type, len(r.Geometry.Coordinates))
	}
	for _, p := range r.Geometry.Coordinates {
		if math.IsNaN(p[0]) || math.IsNaN(p[1]) || p[0] < -180 || p[0] > 180 || p[1] < -90 || p[1] > 90 {
			return readmodel.Geometry{}, errors.New("osrm: geometry has an invalid coordinate")
		}
	}
	if r.Distance == nil || r.Duration == nil || *r.Distance < 0 || *r.Duration < 0 {
		return readmodel.Geometry{}, errors.New("osrm: route has no usable distance or duration")
	}
	return readmodel.Geometry{Coordinates: r.Geometry.Coordinates, DistanceM: *r.Distance, DurationS: *r.Duration}, nil
}
