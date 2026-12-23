package simulator

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"sync"
	"time"
)

type riderState struct {
	actor    Actor
	mu       sync.Mutex
	lat, lng float64
	offline  bool
}

// OrderSpec is the deterministic, backend-independent input to one order.
// The HTTP runner consumes these specs; it never derives IDs from server state.
type OrderSpec struct {
	Index                          int
	Key                            string
	Total                          float64
	Lat, Lng                       float64
	CustomerIndex, RestaurantIndex int
}

func GenerateOrderSpecs(c Config) []OrderSpec {
	out := make([]OrderSpec, c.Orders)
	for i := range out {
		out[i] = OrderSpec{Index: i, Key: fmt.Sprintf("sim-%d-order-%06d", c.Seed, i), Total: float64(499 + i%7),
			Lat: 12.9761 + float64(i%c.GeoClusters)*.001, Lng: 77.6012 + float64(i%c.GeoClusters)*.001,
			CustomerIndex: i % max(1, c.Customers), RestaurantIndex: i % max(1, c.Restaurants)}
	}
	return out
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type Runner struct {
	Config  Config
	Client  *Client
	Metrics *Metrics
	rng     *rand.Rand
	rngMu   sync.Mutex
	riders  []riderState
	actors  ActorResponse
	mu      sync.Mutex
	orders  map[string]Order
}

func (r *Runner) random() float64 { r.rngMu.Lock(); defer r.rngMu.Unlock(); return r.rng.Float64() }

func NewRunner(cfg Config, client *Client, metrics *Metrics) *Runner {
	return &Runner{Config: cfg, Client: client, Metrics: metrics, rng: cfg.RNG(), orders: map[string]Order{}}
}

func (r *Runner) Run(ctx context.Context) error {
	if err := r.Config.Validate(); err != nil {
		return err
	}
	actors, err := r.Client.Actors(ctx, r.Config.Riders, r.Config.Restaurants, r.Config.Customers, r.Config.Capacity, 12.9716, 77.5946)
	if err != nil {
		return err
	}
	r.actors = actors
	for i, a := range actors.Riders {
		r.riders = append(r.riders, riderState{actor: a, lat: 12.9716 + float64(i%10)*.001, lng: 77.5946 + float64(i/10)*.001})
	}
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var orderWG sync.WaitGroup
	for i := range r.riders {
		wg.Add(1)
		go func(i int) { defer wg.Done(); r.moveRider(workCtx, i) }(i)
	}
	for i := range actors.Riders {
		wg.Add(1)
		go func(i int) { defer wg.Done(); r.pollRider(workCtx, i) }(i)
	}
	r.Metrics.SetRequestedOrders(r.Config.Orders)
	r.generateOrders(workCtx, &wg, &orderWG)
	// Do not cancel in-flight order creation when a no-delivery workload has
	// finished issuing requests. The workload must account for every requested
	// operation before stopping background polling.
	orderWG.Wait()
	r.Metrics.FinishOrderArrival()
	if r.Config.NoDelivery {
		r.Metrics.MarkShutdown()
		cancel()
	}
	if !r.Config.NoDelivery && r.Config.DrainTimeout > 0 {
		r.drain(ctx)
	} else {
		select {
		case <-ctx.Done():
		case <-time.After(r.Config.DeliveryDuration + 2*time.Second):
		}
	}
	r.Metrics.MarkShutdown()
	cancel()
	wg.Wait()
	r.Metrics.Finish()
	return nil
}

// drain waits until every created order has been delivered (simulator view)
// or the drain timeout passes. It never treats a timeout as success: orders
// still open are reported as waiting / assigned_not_delivered.
func (r *Runner) drain(ctx context.Context) {
	deadline := time.NewTimer(r.Config.DrainTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		r.Metrics.mu.Lock()
		done := r.Metrics.OrdersCreated > 0 && r.Metrics.DeliveredOrders+r.Metrics.CancelledOrders >= r.Metrics.OrdersCreated
		r.Metrics.mu.Unlock()
		if done {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-tick.C:
		}
	}
}

func (r *Runner) generateOrders(ctx context.Context, wg, orderWG *sync.WaitGroup) {
	if r.Config.Orders == 0 {
		return
	}
	delay := r.Config.Duration / time.Duration(r.Config.Orders/r.Config.Burst+1)
	if delay < time.Millisecond {
		delay = time.Millisecond
	}
	for i, spec := range GenerateOrderSpecs(r.Config) {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		customer := r.actors.Customers[spec.CustomerIndex]
		restaurant := r.actors.Restaurants[spec.RestaurantIndex]
		wg.Add(1)
		orderWG.Add(1)
		go func(customer, restaurant Actor, key string, total, lat, lng float64) {
			defer wg.Done()
			defer orderWG.Done()
			r.createOrder(ctx, customer, restaurant, key, total, lat, lng)
		}(customer, restaurant, spec.Key, spec.Total, spec.Lat, spec.Lng)
	}
}
func (r *Runner) createOrder(ctx context.Context, customer, restaurant Actor, key string, total, lat, lng float64) {
	order, err := r.Client.CreateOrder(ctx, customer.Token, key, restaurant.ID, total, lat, lng)
	if err != nil {
		return
	}
	r.mu.Lock()
	r.orders[order.ID] = order
	r.mu.Unlock()
	r.Metrics.RecordCreated(order.ID, time.Now().UTC())
	for retry := 0; retry <= r.Config.DuplicateRetries; retry++ {
		if retry == 0 {
			continue
		}
		_, _ = r.Client.CreateOrder(ctx, customer.Token, key, restaurant.ID, total, lat, lng)
	}
	if err = r.Client.Webhook(ctx, r.Config.WebhookSecret, order.ID, total); err != nil {
		return
	}
	r.Metrics.RecordPaid(order.ID, time.Now().UTC())
	if err = r.Client.Status(ctx, order.ID, "ACCEPTED", restaurant.Token); err != nil {
		return
	}
	r.Metrics.RecordAccepted(order.ID, time.Now().UTC())
	if err = r.Client.Status(ctx, order.ID, "READY", restaurant.Token); err != nil {
		return
	}
	r.Metrics.RecordReady(order.ID, time.Now().UTC())
}
func (r *Runner) moveRider(ctx context.Context, i int) {
	t := time.NewTicker(r.Config.LocationInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			rs := &r.riders[i]
			rs.mu.Lock()
			if r.random() < r.Config.OfflineRate {
				rs.offline = !rs.offline
			}
			offline, lat, lng := rs.offline, rs.lat, rs.lng
			rs.lat += .0001
			rs.lng += .0001
			rs.mu.Unlock()
			if !offline {
				_ = r.Client.Location(ctx, rs.actor, lat, lng)
			}
		}
	}
}

// pollRider polls one rider's offers every second. Each distinct offer gets
// exactly one simulated decision (ignore / decline / accept), made from the
// freshest poll: an ignored offer is never revisited, so it really expires,
// and a delivery runs in its own goroutine so the rider keeps polling (a
// capacity-2 rider can hold a second order while delivering the first).
func (r *Runner) pollRider(ctx context.Context, i int) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	seen := map[string]bool{}
	var deliveries sync.WaitGroup
	defer deliveries.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			offers, err := r.Client.Offers(ctx, r.riders[i].actor)
			if err != nil {
				continue
			}
			for _, offer := range offers {
				now := time.Now().UTC()
				r.Metrics.RecordOffered(offer.OrderID, now)
				r.Metrics.RecordOfferObserved(offer.OrderID, now)
				if seen[offer.OfferID] {
					continue
				}
				seen[offer.OfferID] = true
				p := r.random()
				if p < r.Config.TimeoutRate {
					r.Metrics.mu.Lock()
					r.Metrics.ExpiredOffers++
					r.Metrics.mu.Unlock()
					r.Metrics.RecordOfferDecision("ignored")
					continue
				}
				if p < r.Config.TimeoutRate+r.Config.DeclineRate {
					if r.Client.Decline(ctx, r.riders[i].actor, offer) == nil {
						r.Metrics.RecordOfferDecision("declined")
					}
					continue
				}
				if p > r.Config.TimeoutRate+r.Config.DeclineRate+r.Config.AcceptRate {
					r.Metrics.RecordOfferDecision("ignored")
					continue
				}
				if err := r.Client.Accept(ctx, r.riders[i].actor, offer); err != nil {
					var he *HTTPError
					if errors.As(err, &he) && he.Status == http.StatusConflict {
						r.Metrics.RecordOfferDecision("accept_conflict")
					}
					continue
				}
				r.Metrics.RecordAssigned(offer.OrderID, time.Now().UTC())
				if r.Config.NoDelivery {
					continue
				}
				deliveries.Add(1)
				go func(orderID string) {
					defer deliveries.Done()
					r.deliver(ctx, i, orderID)
				}(offer.OrderID)
			}
		}
	}
}

func (r *Runner) deliver(ctx context.Context, i int, orderID string) {
	if err := r.StatusWithRecovery(ctx, orderID, "PICKED_UP", r.riders[i].actor.Token); err != nil {
		return
	}
	r.Metrics.RecordPickedUp(orderID, time.Now().UTC())
	timer := time.NewTimer(r.Config.DeliveryDuration)
	select {
	case <-ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}
	if err := r.StatusWithRecovery(ctx, orderID, "DELIVERED", r.riders[i].actor.Token); err == nil {
		r.Metrics.RecordDelivered(orderID, time.Now().UTC())
	}
}

func retryable(err error) bool {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.Status == http.StatusTooManyRequests || he.Status == http.StatusBadGateway || he.Status == http.StatusServiceUnavailable || he.Status == http.StatusGatewayTimeout
	}
	switch FailureReason(err, 0) {
	case "client_timeout", "connection_refused", "connection_reset", "connection_eof", "transport_other":
		return true
	default:
		return false
	}
}

// StatusWithRecovery retries only transient status-write failures and
// reconciles the authoritative order after an ambiguous response. It is
// exported for black-box simulator tests; the backend remains the authority.
func (r *Runner) StatusWithRecovery(ctx context.Context, orderID, target, token string) error {
	if err := r.Client.Status(ctx, orderID, target, token); err == nil {
		return nil
	} else if !retryable(err) {
		return err
	}
	for attempt := 0; attempt < r.Config.TransientRetries; attempt++ {
		if current, err := r.Client.Order(ctx, orderID, token); err == nil && current.Status == target {
			return nil
		}
		if err := waitRetry(ctx, r.Config.RetryBackoff, attempt); err != nil {
			return err
		}
		if err := r.Client.Status(ctx, orderID, target, token); err == nil {
			return nil
		} else if !retryable(err) {
			return err
		}
	}
	if current, err := r.Client.Order(ctx, orderID, token); err == nil && current.Status == target {
		return nil
	}
	return fmt.Errorf("status %s for order %s not confirmed after %d retries", target, orderID, r.Config.TransientRetries)
}

func waitRetry(ctx context.Context, base time.Duration, attempt int) error {
	d := base * time.Duration(1<<attempt)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
