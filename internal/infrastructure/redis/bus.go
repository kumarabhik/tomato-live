package redisx

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/relay"
	"tomatolive/internal/application/tracking"
)

// Live-tracking notification channels (best-effort Redis Pub/Sub; design
// §11, §14). They carry no customer data: only "this order/rider changed".
const (
	orderChannelPrefix = "tl:o:"
	riderChannelPrefix = "tl:r:"
)

// OrderChannel is the order's notification channel.
func OrderChannel(id uuid.UUID) string { return orderChannelPrefix + id.String() }

// RiderChannel is the rider's position-notification channel.
func RiderChannel(id uuid.UUID) string { return riderChannelPrefix + id.String() }

// Publisher publishes outbox notifications (relay.Publisher).
type Publisher struct{ Client *redis.Client }

// Publish sends {event_id, event_seq, public_version, type} to the order's
// channel. Payloads stay in PostgreSQL.
func (p *Publisher) Publish(ctx context.Context, ev relay.Event) error {
	if ev.OrderID == nil {
		return nil // no order-scoped subscribers exist for other aggregates
	}
	b, err := json.Marshal(map[string]any{"event_id": ev.EventID, "event_seq": ev.EventSeq, "public_version": ev.PublicVersion, "type": ev.Type})
	if err != nil {
		return err
	}
	return p.Client.Publish(ctx, OrderChannel(*ev.OrderID), b).Err()
}

// Hub multiplexes ONE pattern subscription per process onto many local
// watchers (tracking.Bus). Each watcher has a one-slot signal channel: a
// burst of notifications coalesces into one pending signal, so a slow
// stream never blocks the hub and memory per watcher is constant. On every
// (re)subscription after the first, all watchers are signalled so they
// reconcile against PostgreSQL (messages may have been lost meanwhile).
type Hub struct {
	Client *redis.Client

	mu      sync.Mutex
	byKey   map[string]map[*watcher]struct{}
	healthy bool
}

type watcher struct {
	h     *Hub
	c     chan struct{}
	order string
	rider string
}

// Run subscribes and dispatches until ctx ends. Reconnection is handled by
// go-redis; Run reports health through Healthy.
func (h *Hub) Run(ctx context.Context) {
	ps := h.Client.PSubscribe(ctx, orderChannelPrefix+"*", riderChannelPrefix+"*")
	defer ps.Close()
	ch := ps.ChannelWithSubscriptions(redis.WithChannelHealthCheckInterval(5*time.Second), redis.WithChannelSize(1024))
	subs := 0
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-ch:
			if !ok {
				return
			}
			switch v := m.(type) {
			case *redis.Subscription:
				if v.Kind == "psubscribe" {
					subs++
					h.setHealthy(true)
					if subs > 2 { // both patterns re-subscribed: resync everyone
						h.signalAll()
					}
				}
			case *redis.Message:
				h.signal(v.Channel)
			}
		}
	}
}

func (h *Hub) setHealthy(v bool) {
	h.mu.Lock()
	h.healthy = v
	h.mu.Unlock()
}

// Healthy reports whether the hub has an active subscription.
func (h *Hub) Healthy() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.healthy
}

func (h *Hub) signal(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for w := range h.byKey[key] {
		select {
		case w.c <- struct{}{}:
		default: // already pending: coalesce
		}
	}
}

func (h *Hub) signalAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, set := range h.byKey {
		for w := range set {
			select {
			case w.c <- struct{}{}:
			default:
			}
		}
	}
}

// Watch registers a watcher for the order's channel.
func (h *Hub) Watch(orderID uuid.UUID) tracking.Watcher {
	w := &watcher{h: h, c: make(chan struct{}, 1), order: OrderChannel(orderID)}
	h.mu.Lock()
	h.add(w.order, w)
	h.mu.Unlock()
	return w
}

func (h *Hub) add(key string, w *watcher) {
	if h.byKey == nil {
		h.byKey = map[string]map[*watcher]struct{}{}
	}
	if h.byKey[key] == nil {
		h.byKey[key] = map[*watcher]struct{}{}
	}
	h.byKey[key][w] = struct{}{}
}

func (h *Hub) remove(key string, w *watcher) {
	if set := h.byKey[key]; set != nil {
		delete(set, w)
		if len(set) == 0 {
			delete(h.byKey, key)
		}
	}
}

// Watchers counts registered watchers (tests, metrics).
func (h *Hub) Watchers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for k, set := range h.byKey {
		if strings.HasPrefix(k, orderChannelPrefix) {
			n += len(set)
		}
	}
	return n
}

func (w *watcher) C() <-chan struct{} { return w.c }

// Follow switches the rider channel (nil: none). Pending signals stay: the
// next read re-verifies everything against PostgreSQL anyway.
func (w *watcher) Follow(rider *uuid.UUID) {
	key := ""
	if rider != nil {
		key = RiderChannel(*rider)
	}
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	if key == w.rider {
		return
	}
	if w.rider != "" {
		w.h.remove(w.rider, w)
	}
	w.rider = key
	if key != "" {
		w.h.add(key, w)
	}
}

func (w *watcher) Close() {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	w.h.remove(w.order, w)
	if w.rider != "" {
		w.h.remove(w.rider, w)
	}
}
