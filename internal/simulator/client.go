package simulator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// uuidSegment collapses entity IDs so endpoint statistics are per route, not
// per order/rider (bounded output, comparable across runs).
var uuidSegment = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// EndpointTemplate maps a request path to its route template.
func EndpointTemplate(path string) string { return uuidSegment.ReplaceAllString(path, "{id}") }

// FailureReason classifies a failed request without hiding it: every failure
// is still counted in failed_operations; the reason says where it came from.
func FailureReason(err error, status int) string {
	switch {
	case status != 0:
		return fmt.Sprintf("http_%d", status)
	case errors.Is(err, context.Canceled):
		return "client_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "client_timeout"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "client_timeout"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "refused"):
		return "connection_refused"
	case strings.Contains(msg, "reset") || strings.Contains(msg, "forcibly closed") || strings.Contains(msg, "broken pipe"):
		return "connection_reset"
	case strings.Contains(msg, "only one usage of each socket address") || strings.Contains(msg, "can't assign requested address") || strings.Contains(msg, "cannot assign requested address"):
		return "client_port_exhaustion"
	case strings.Contains(msg, "eof"):
		return "connection_eof"
	}
	return "transport_other"
}

type Actor struct {
	ID       string `json:"id"`
	Token    string `json:"token"`
	Capacity int    `json:"capacity,omitempty"`
}
type ActorResponse struct {
	Riders      []Actor `json:"riders"`
	Restaurants []Actor `json:"restaurants"`
	Customers   []Actor `json:"customers"`
}
type Order struct {
	ID     string      `json:"id"`
	Status string      `json:"status"`
	Total  json.Number `json:"total"`
}
type Offer struct {
	OfferID string `json:"offer_id"`
	OrderID string `json:"order_id"`
}

// HTTPError is a non-2xx response; callers can distinguish expected business
// outcomes (for example 409 OFFER_EXPIRED) from transport failures.
type HTTPError struct {
	Status int
	Err    error
}

func (e *HTTPError) Error() string { return e.Err.Error() }

type Client struct {
	base    string
	http    *http.Client
	metrics *Metrics
}

func NewClient(base string, timeout time.Duration, metrics *Metrics) *Client {
	// A pooled transport: Go's default keeps only 2 idle connections per host,
	// so hundreds of concurrent riders would open (and TIME_WAIT) a new TCP
	// connection for most requests, which measures the client host, not the API.
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns, tr.MaxIdleConnsPerHost = 1024, 1024
	return &Client{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: timeout, Transport: tr}, metrics: metrics}
}
func (c *Client) do(ctx context.Context, method, path string, body []byte, token, idem, signature string, out any) error {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	if signature != "" {
		req.Header.Set("X-Signature", signature)
	}
	endpoint := method + " " + EndpointTemplate(path)
	if c.metrics != nil {
		c.metrics.inflight.Add(1)
		defer c.metrics.inflight.Add(-1)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if c.metrics != nil {
			c.metrics.RecordFailure(endpoint, FailureReason(err, 0), err)
		}
		return err
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(resp.Body)
	if c.metrics != nil {
		c.metrics.Record(endpoint, resp.StatusCode, time.Since(start))
	}
	if readErr != nil {
		if c.metrics != nil {
			c.metrics.RecordFailure(endpoint, "read_error", readErr)
		}
		return readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		herr := fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
		if c.metrics != nil {
			c.metrics.RecordFailure(endpoint, FailureReason(herr, resp.StatusCode), herr)
		}
		return &HTTPError{Status: resp.StatusCode, Err: herr}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			if c.metrics != nil {
				c.metrics.RecordFailure(endpoint, "decode_error", err)
			}
			return err
		}
	}
	return nil
}
func (c *Client) Actors(ctx context.Context, nR, nRest, nCust, capacity int, nearLat, nearLng float64) (ActorResponse, error) {
	body, _ := json.Marshal(map[string]any{"riders": nR, "restaurants": nRest, "customers": nCust, "near": map[string]float64{"lat": nearLat, "lng": nearLng}, "rider_capacity": capacity})
	var out ActorResponse
	err := c.do(ctx, http.MethodPost, "/api/eval/actors", body, "", "", "", &out)
	return out, err
}
func (c *Client) CreateOrder(ctx context.Context, customer, idem string, restaurant string, total float64, lat, lng float64) (Order, error) {
	body, _ := json.Marshal(map[string]any{"restaurant_id": restaurant, "total": total, "dropoff": map[string]float64{"lat": lat, "lng": lng}, "items": []map[string]any{{"name": "Simulator meal", "quantity": 1, "price": total}}})
	var out Order
	err := c.do(ctx, http.MethodPost, "/api/orders", body, customer, idem, "", &out)
	return out, err
}
func (c *Client) Webhook(ctx context.Context, secret, orderID string, total float64) error {
	body := []byte(fmt.Sprintf(`{"id":"%s","type":"payment.succeeded","data":{"order_id":"%s","amount":%.2f}}`, orderID, orderID, total))
	return c.do(ctx, http.MethodPost, "/api/payments/webhook", body, "", "", SignWebhook(secret, body, time.Now()), nil)
}
func (c *Client) Status(ctx context.Context, orderID, status, token string) error {
	body, _ := json.Marshal(map[string]string{"status": status})
	return c.do(ctx, http.MethodPost, "/api/orders/"+orderID+"/status", body, token, "", "", nil)
}
func (c *Client) Order(ctx context.Context, orderID, token string) (Order, error) {
	var out Order
	err := c.do(ctx, http.MethodGet, "/api/orders/"+orderID, nil, token, "", "", &out)
	return out, err
}
func (c *Client) Location(ctx context.Context, rider Actor, lat, lng float64) error {
	body, _ := json.Marshal(map[string]float64{"lat": lat, "lng": lng})
	return c.do(ctx, http.MethodPost, "/api/riders/"+rider.ID+"/location", body, rider.Token, "", "", nil)
}
func (c *Client) Offers(ctx context.Context, rider Actor) ([]Offer, error) {
	var out struct {
		Offers []Offer `json:"offers"`
	}
	err := c.do(ctx, http.MethodGet, "/api/riders/"+rider.ID+"/offers", nil, rider.Token, "", "", &out)
	return out.Offers, err
}
func (c *Client) Decline(ctx context.Context, rider Actor, offer Offer) error {
	return c.do(ctx, http.MethodPost, "/api/riders/"+rider.ID+"/offers/"+offer.OfferID+"/decline", []byte(`{}`), rider.Token, "", "", nil)
}
func (c *Client) Accept(ctx context.Context, rider Actor, offer Offer) error {
	return c.do(ctx, http.MethodPost, "/api/riders/"+rider.ID+"/offers/"+offer.OfferID+"/accept", []byte(`{}`), rider.Token, "", "", nil)
}
