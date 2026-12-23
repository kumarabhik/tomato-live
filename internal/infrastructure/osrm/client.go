// Package osrm is the optional road-aware routing adapter for the live ETA
// (design §10.1 "optional route provider"; ROADMAP P2-02; OSS matrix: OSRM,
// kind Engine). It talks to a SELF-HOSTED, unmodified upstream OSRM engine
// (Project-OSRM/osrm-backend, BSD-2-Clause) over its documented HTTP API
// (`GET /route/v1/{profile}/{lng,lat;...}`; durations in seconds, distances in
// metres). It never calls the public demo server.
//
// The request/decoding code is adapted from Codex's isolated proof of concept
// in spikes/osrm (same repository): coordinate formatting with longitude
// first, bounded response decoding and the code=="Ok" check. This adapter
// adds per-leg durations for multi-stop plans, a bounded TTL cache and a hard
// timeout. Every failure returns an error so the caller falls back to the
// deterministic heuristic; nothing here runs inside a database transaction.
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
	"strconv"
	"strings"
	"sync"
	"time"

	"tomatolive/internal/domain/geo"
	"tomatolive/internal/observability"
)

// MaxWaypoints bounds one request (rider position plus plan stops).
const MaxWaypoints = 26

// Client is the OSRM routing provider.
type Client struct {
	BaseURL string        // e.g. http://osrm:5000 (self-hosted)
	Profile string        // default "driving"
	Timeout time.Duration // per request, default 300 ms
	HTTP    *http.Client
	// CacheTTL and CacheSize bound the leg cache (defaults 60 s, 1024
	// entries). Keys are coordinates rounded to 1e-4 degrees (~11 m).
	CacheTTL  time.Duration
	CacheSize int
	// SnapRadiusMeters bounds how far OSRM may move each input point to the
	// nearest road (OSRM "radiuses"; default 1000 m). Without it OSRM snaps
	// any coordinate, even one outside the loaded extract, to its nearest
	// road and returns a plausible-looking but invented route; with it such
	// a request fails (NoSegment) and the caller falls back to the labelled
	// heuristic.
	SnapRadiusMeters float64

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// DefaultSnapRadiusMeters is the default per-point snap radius.
const DefaultSnapRadiusMeters = 1000

type cacheEntry struct {
	legs []int64
	at   time.Time
}

type routeResponse struct {
	Code   string `json:"code"`
	Routes []struct {
		Legs []struct {
			Duration *float64 `json:"duration"`
		} `json:"legs"`
	} `json:"routes"`
}

// Name labels estimates produced from this provider.
func (c *Client) Name() string { return "osrm" }

// Legs returns travel seconds for each consecutive pair of points and records
// the provider outcome (ok, cache_hit, timeout, error).
func (c *Client) Legs(ctx context.Context, points []geo.Point) ([]int64, error) {
	var hit bool
	legs, err := c.fetch(ctx, points, &hit)
	switch {
	case err == nil && hit:
		observability.ETAProvider("osrm", "cache_hit")
	case err == nil:
		observability.ETAProvider("osrm", "ok")
	case errors.Is(err, context.DeadlineExceeded):
		observability.ETAProvider("osrm", "timeout")
	default:
		observability.ETAProvider("osrm", "error")
	}
	return legs, err
}

func (c *Client) fetch(ctx context.Context, points []geo.Point, hit *bool) ([]int64, error) {
	if len(points) < 2 {
		return nil, errors.New("osrm: need at least two points")
	}
	if len(points) > MaxWaypoints {
		return nil, fmt.Errorf("osrm: %d waypoints exceeds %d", len(points), MaxWaypoints)
	}
	key := cacheKey(points)
	if legs, ok := c.cached(key); ok {
		*hit = true
		return legs, nil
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
	u := strings.TrimRight(c.BaseURL, "/") + "/route/v1/" + url.PathEscape(profile) + "/" +
		url.PathEscape(coordinatePath(points)) + "?overview=false&steps=false&radiuses=" +
		url.QueryEscape(radiuses(len(points), c.SnapRadiusMeters))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("osrm: %w", err)
	}
	defer resp.Body.Close()
	var out routeResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("osrm: decode (HTTP %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || out.Code != "Ok" || len(out.Routes) == 0 {
		return nil, fmt.Errorf("osrm: HTTP %d code %q", resp.StatusCode, out.Code)
	}
	legs := out.Routes[0].Legs
	if len(legs) != len(points)-1 {
		return nil, fmt.Errorf("osrm: %d legs for %d points", len(legs), len(points))
	}
	res := make([]int64, len(legs))
	for i, l := range legs {
		if l.Duration == nil || *l.Duration < 0 || math.IsNaN(*l.Duration) || math.IsInf(*l.Duration, 0) {
			return nil, fmt.Errorf("osrm: leg %d has no usable duration", i)
		}
		res[i] = int64(math.Ceil(*l.Duration))
	}
	c.store(key, res)
	return res, nil
}

// coordinatePath is "lng,lat;lng,lat" with 6 decimals (OSRM order).
func coordinatePath(points []geo.Point) string {
	v := make([]string, len(points))
	for i, p := range points {
		v[i] = strconv.FormatFloat(p.Lng, 'f', 6, 64) + "," + strconv.FormatFloat(p.Lat, 'f', 6, 64)
	}
	return strings.Join(v, ";")
}

// radiuses is "r;r;..." with one snap radius per point.
func radiuses(n int, r float64) string {
	if r <= 0 {
		r = DefaultSnapRadiusMeters
	}
	v := strconv.FormatFloat(r, 'f', 0, 64)
	return strings.TrimSuffix(strings.Repeat(v+";", n), ";")
}

func cacheKey(points []geo.Point) string {
	var b strings.Builder
	for _, p := range points {
		fmt.Fprintf(&b, "%.4f,%.4f;", p.Lat, p.Lng)
	}
	return b.String()
}

func (c *Client) cached(key string) ([]int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.cache[key]
	if !ok || time.Since(e.at) > c.ttl() {
		return nil, false
	}
	return append([]int64(nil), e.legs...), true
}

func (c *Client) store(key string, legs []int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cache == nil {
		c.cache = map[string]cacheEntry{}
	}
	size := c.CacheSize
	if size <= 0 {
		size = 1024
	}
	if len(c.cache) >= size { // bounded: drop expired entries, then everything
		for k, e := range c.cache {
			if time.Since(e.at) > c.ttl() {
				delete(c.cache, k)
			}
		}
		if len(c.cache) >= size {
			c.cache = map[string]cacheEntry{}
		}
	}
	c.cache[key] = cacheEntry{legs: append([]int64(nil), legs...), at: time.Now()}
}

func (c *Client) ttl() time.Duration {
	if c.CacheTTL > 0 {
		return c.CacheTTL
	}
	return 60 * time.Second
}
