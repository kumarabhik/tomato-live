package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Point struct{ Lng, Lat float64 }
type routeResponse struct {
	Code   string `json:"code"`
	Routes []struct {
		Distance float64 `json:"distance"`
		Duration float64 `json:"duration"`
	} `json:"routes"`
}
type tableResponse struct {
	Code      string       `json:"code"`
	Distances [][]*float64 `json:"distances"`
	Durations [][]*float64 `json:"durations"`
}
type Result struct {
	Source          string   `json:"source"`
	Code            string   `json:"code"`
	DistanceMeters  *float64 `json:"distance_meters,omitempty"`
	DurationSeconds *float64 `json:"duration_seconds,omitempty"`
	Fallback        bool     `json:"fallback"`
	Error           string   `json:"error,omitempty"`
}

type Client struct {
	BaseURL                 string
	HTTP                    *http.Client
	FallbackMetersPerSecond float64
}

func (c Client) coordinatePath(points []Point) string {
	v := make([]string, len(points))
	for i, p := range points {
		v[i] = strconv.FormatFloat(p.Lng, 'f', 6, 64) + "," + strconv.FormatFloat(p.Lat, 'f', 6, 64)
	}
	return strings.Join(v, ";")
}
func (c Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}
func (c Client) Route(ctx context.Context, points []Point) Result {
	var out routeResponse
	err := c.get(ctx, "/route/v1/driving/"+url.PathEscape(c.coordinatePath(points))+"?overview=false", &out)
	if err == nil && out.Code == "Ok" && len(out.Routes) > 0 {
		return Result{Source: "route", Code: out.Code, DistanceMeters: &out.Routes[0].Distance, DurationSeconds: &out.Routes[0].Duration}
	}
	return c.fallback("route", out.Code, err, points[0], points[len(points)-1])
}
func (c Client) Table(ctx context.Context, points []Point) Result {
	var out tableResponse
	err := c.get(ctx, "/table/v1/driving/"+url.PathEscape(c.coordinatePath(points))+"?annotations=duration,distance", &out)
	if err == nil && out.Code == "Ok" && len(out.Distances) > 0 && len(out.Distances[0]) > 1 && out.Distances[0][1] != nil && out.Durations[0][1] != nil {
		return Result{Source: "table", Code: out.Code, DistanceMeters: out.Distances[0][1], DurationSeconds: out.Durations[0][1]}
	}
	return c.fallback("table", out.Code, err, points[0], points[len(points)-1])
}
func (c Client) fallback(source, code string, err error, a, b Point) Result {
	if c.FallbackMetersPerSecond <= 0 {
		return Result{Source: source, Code: code, Error: errString(err)}
	}
	d := haversine(a, b)
	t := d / c.FallbackMetersPerSecond
	return Result{Source: source, Code: code, DistanceMeters: &d, DurationSeconds: &t, Fallback: true, Error: errString(err)}
}
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
func haversine(a, b Point) float64 {
	const r = 6371008.8
	rad := func(x float64) float64 { return x * math.Pi / 180 }
	dlat := rad(b.Lat - a.Lat)
	dlng := rad(b.Lng - a.Lng)
	h := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(rad(a.Lat))*math.Cos(rad(b.Lat))*math.Sin(dlng/2)*math.Sin(dlng/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

func main() {
	base := flag.String("url", os.Getenv("OSRM_URL"), "OSRM base URL")
	timeout := flag.Duration("timeout", 500*time.Millisecond, "request timeout")
	flag.Parse()
	if *base == "" {
		fmt.Fprintln(os.Stderr, "--url or OSRM_URL required")
		os.Exit(2)
	}
	c := Client{BaseURL: *base, HTTP: &http.Client{}, FallbackMetersPerSecond: 5}
	p := []Point{{13.388860, 52.517037}, {13.397634, 52.529407}}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	r := c.Route(ctx, p)
	t := c.Table(ctx, p)
	b, _ := json.MarshalIndent([]Result{r, t}, "", "  ")
	fmt.Println(string(b))
}
