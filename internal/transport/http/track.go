package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/tracking"
	"tomatolive/internal/observability"
)

// TrackConfig bounds live-tracking streams (design §11). Zero values use the
// defaults in parentheses.
type TrackConfig struct {
	MaxStreams         int           // process-wide concurrent streams (2000)
	MaxStreamsPerActor int           // per authenticated actor (20)
	MaxLifetime        time.Duration // per stream, also capped by token expiry (1 h)
	Heartbeat          time.Duration // keepalive comment interval (15 s)
	Reconcile          time.Duration // canonical re-read when idle (5 s)
	MinLiveInterval    time.Duration // coalescing of location/ETA updates (1 s)
	WriteTimeout       time.Duration // per event write; slow consumers are closed (10 s)
	ReplayLimit        int           // visible events replayed after Last-Event-ID (100)
}

func (c TrackConfig) withDefaults() TrackConfig {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	if c.MaxStreams <= 0 {
		c.MaxStreams = 2000
	}
	if c.MaxStreamsPerActor <= 0 {
		c.MaxStreamsPerActor = 20
	}
	if c.ReplayLimit <= 0 {
		c.ReplayLimit = 100
	}
	def(&c.MaxLifetime, time.Hour)
	def(&c.Heartbeat, 15*time.Second)
	def(&c.Reconcile, 5*time.Second)
	def(&c.MinLiveInterval, time.Second)
	def(&c.WriteTimeout, 10*time.Second)
	return c
}

// CloseStreams ends every open tracking stream with a stream_end event so a
// graceful shutdown is not held open by long-lived SSE connections (register
// it with http.Server.RegisterOnShutdown). Clients reconnect with
// Last-Event-ID to another instance. Safe to call more than once.
func (s *Server) CloseStreams() { s.closeOnce.Do(func() { close(s.closing) }) }

// streamLimiter enforces the global and per-actor stream caps.
type streamLimiter struct {
	mu       sync.Mutex
	total    int
	perActor map[uuid.UUID]int
}

func (l *streamLimiter) acquire(actor uuid.UUID, max, perActor int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.perActor == nil {
		l.perActor = map[uuid.UUID]int{}
	}
	if l.total >= max || l.perActor[actor] >= perActor {
		return false
	}
	l.total++
	l.perActor[actor]++
	return true
}

func (l *streamLimiter) release(actor uuid.UUID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if l.perActor[actor]--; l.perActor[actor] <= 0 {
		delete(l.perActor, actor)
	}
}

// Active returns the number of open tracking streams.
func (s *Server) ActiveStreams() int {
	s.streams.mu.Lock()
	defer s.streams.mu.Unlock()
	return s.streams.total
}

var errTooManyStreams = apperr.New(apperr.KindRateLimited, "TOO_MANY_STREAMS", "Too many open tracking streams; close one and retry.")

// trackOrder is GET /api/orders/{id}/track (P2-04).
func (s *Server) trackOrder(w http.ResponseWriter, r *http.Request) {
	cfg := s.trackCfg
	id, _ := pathUUID(r, "id") // validated by withPathUUID
	ap, _ := PrincipalFrom(r.Context())
	p := principalOf(r)
	if !s.streams.acquire(p.ID, cfg.MaxStreams, cfg.MaxStreamsPerActor) {
		observability.SSERejected("too_many_streams")
		writeError(w, r, s.log, errTooManyStreams)
		return
	}
	defer s.streams.release(p.ID)

	ctx := r.Context()
	var watch tracking.Watcher = nopWatcher{}
	if s.bus != nil {
		watch = s.bus.Watch(id) // subscribe BEFORE the canonical read (design §11)
	}
	defer watch.Close()
	snap, err := s.snapshot(ctx, p, id)
	if err != nil {
		observability.SSERejected(errorCode(err))
		if errors.Is(err, tracking.ErrUnavailable) {
			err = apperr.New(apperr.KindUnavailable, "TRACKING_UNAVAILABLE", "Tracking data is unavailable; retry.").WithCause(err)
		}
		writeError(w, r, s.log, err) // 404 for foreign or missing orders
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	observability.SSEConnection(1)
	defer observability.SSEConnection(-1)
	st := &stream{w: w, rc: http.NewResponseController(w), timeout: cfg.WriteTimeout}

	// Replay visible events newer than Last-Event-ID, never beyond the
	// snapshot; then the canonical snapshot (which may coalesce changes).
	if lei, err := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64); err == nil && lei >= 0 && lei < snap.Order.Version {
		evs, err := s.tracking.Replay(ctx, id, lei, cfg.ReplayLimit)
		if err == nil {
			for _, e := range evs {
				if e.Version > snap.Order.Version {
					break
				}
				if st.send(strconv.FormatInt(e.Version, 10), "order_event", e) != nil {
					return
				}
			}
		}
	}
	if st.send(strconv.FormatInt(snap.Order.Version, 10), "order_status", snap.Order) != nil {
		return
	}
	lastVersion := snap.Order.Version
	live := liveState{}
	if live.send(st, snap) != nil || snap.Terminal() {
		return
	}
	watch.Follow(snap.RiderID)

	end := cfg.MaxLifetime
	if !ap.ExpiresAt.IsZero() {
		// The stream lives exactly as long as the token authenticates, so a
		// reconnect after stream_end is refused instead of looping.
		end = min(end, time.Until(ap.ExpiresAt.Add(auth.ClockLeeway)))
	}
	lifetime := time.NewTimer(max(end, 0))
	defer lifetime.Stop()
	heartbeat := time.NewTicker(cfg.Heartbeat)
	defer heartbeat.Stop()
	reconcile := time.NewTicker(cfg.Reconcile)
	defer reconcile.Stop()
	coalesce := time.NewTimer(time.Hour)
	coalesce.Stop()
	pending, lastRefresh := false, time.Now()

	refresh := func() (done bool) {
		pending, lastRefresh = false, time.Now()
		if s.authSvc != nil {
			// Revocation (actor disabled, role change, token-version bump)
			// ends the stream at the next refresh, within cfg.Reconcile,
			// instead of at token expiry (P2 gap, batch 7).
			if err := s.authSvc.Revalidate(ctx, ap); err != nil {
				if errors.Is(err, context.Canceled) {
					return true
				}
				if errors.Is(err, auth.ErrInvalidToken) {
					observability.SSERejected("authorization_revoked")
					_ = st.send("", "stream_end", map[string]any{"order_id": id, "reason": "AUTHORIZATION_REVOKED"})
					return true
				}
				_ = st.send("", "tracking_stale", map[string]any{"order_id": id, "reason": "DATA_UNAVAILABLE", "eta_seconds": nil})
				return true
			}
		}
		cur, err := s.snapshot(ctx, p, id)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return true
			}
			// Fail closed: no guessed facts. The client reconnects and gets
			// a canonical snapshot (or the error) from a fresh request.
			_ = st.send("", "tracking_stale", map[string]any{"order_id": id, "reason": "DATA_UNAVAILABLE", "eta_seconds": nil})
			return true
		}
		if cur.Order.Version > lastVersion {
			if st.send(strconv.FormatInt(cur.Order.Version, 10), "order_status", cur.Order) != nil {
				return true
			}
			if cur.Order.ChangedAt != nil {
				observability.SSELag(time.Since(*cur.Order.ChangedAt))
			}
			lastVersion = cur.Order.Version
		}
		watch.Follow(cur.RiderID)
		if live.send(st, cur) != nil {
			return true
		}
		return cur.Terminal()
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.closing:
			_ = st.send("", "stream_end", map[string]any{"order_id": id, "reason": "SERVER_SHUTDOWN"})
			return
		case <-lifetime.C:
			_ = st.send("", "stream_end", map[string]any{"order_id": id, "reason": "LIFETIME_OR_TOKEN_EXPIRY"})
			return
		case <-heartbeat.C:
			if st.comment("keepalive") != nil {
				return
			}
		case <-watch.C():
			if since := time.Since(lastRefresh); since < cfg.MinLiveInterval {
				if !pending {
					pending = true
					coalesce.Reset(cfg.MinLiveInterval - since)
				}
				continue
			}
			if refresh() {
				return
			}
		case <-coalesce.C:
			if refresh() {
				return
			}
		case <-reconcile.C:
			if time.Since(lastRefresh) >= cfg.Reconcile/2 && refresh() {
				return
			}
		}
	}
}

// liveState sends location / ETA / stale events only when they change.
type liveState struct {
	sentAny     bool
	locAt       time.Time
	locAssign   uuid.UUID
	eta         string
	staleReason string
}

func (l *liveState) send(st *stream, s tracking.Snapshot) error {
	if s.Location != nil && (!s.Location.ObservedAt.Equal(l.locAt) || s.Location.AssignmentID != l.locAssign) {
		loc := map[string]any{"order_id": s.Location.OrderID, "assignment_id": s.Location.AssignmentID, "lat": s.Location.Lat,
			"lng": s.Location.Lng, "observed_at": s.Location.ObservedAt, "stale": s.Location.Stale,
			"eta_seconds": s.ETA.ETASeconds, "eta_method": s.ETA.Method}
		if err := st.send("", "rider_location", loc); err != nil {
			return err
		}
		l.locAt, l.locAssign = s.Location.ObservedAt, s.Location.AssignmentID
	}
	if s.ETA.ETASeconds != nil {
		key := fmt.Sprintf("%d|%s|%d", *s.ETA.ETASeconds, s.ETA.Method, s.ETA.StopsBefore)
		if key != l.eta {
			e := map[string]any{"order_id": s.Order.OrderID, "eta_seconds": s.ETA.ETASeconds, "eta_range_seconds": s.ETA.RangeSeconds,
				"estimated_delivery_at": s.ETA.ArrivalAt, "promised_at": s.ETA.PromisedAt, "at_risk": s.ETA.AtRisk,
				"eta_method": s.ETA.Method, "confidence": s.ETA.Confidence, "stops_before": s.ETA.StopsBefore,
				"generated_at": s.ETA.GeneratedAt, "basis": s.ETA.Reason}
			if err := st.send("", "eta_update", e); err != nil {
				return err
			}
			l.eta, l.staleReason = key, ""
		}
		l.sentAny = true
		return nil
	}
	reason := s.ETA.Reason
	if s.PresenceErr {
		reason = "RIDER_LOCATION_UNKNOWN"
	}
	if reason != l.staleReason || !l.sentAny {
		var last any
		if s.ETA.LocationAt != nil {
			last = s.ETA.LocationAt
		}
		if err := st.send("", "tracking_stale", map[string]any{"order_id": s.Order.OrderID, "reason": reason,
			"last_seen_at": last, "eta_seconds": nil, "status": s.Order.Status}); err != nil {
			return err
		}
		l.staleReason, l.eta = reason, ""
	}
	l.sentAny = true
	return nil
}

// stream writes SSE frames with a per-write deadline.
type stream struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
}

func (s *stream) send(id, event string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_ = s.rc.SetWriteDeadline(time.Now().Add(s.timeout))
	if id != "" {
		if _, err := fmt.Fprintf(s.w, "id: %s\n", id); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b); err != nil {
		return err
	}
	if err := s.rc.Flush(); err != nil {
		return err
	}
	observability.SSEEvent(event)
	return nil
}

func (s *stream) comment(text string) error {
	_ = s.rc.SetWriteDeadline(time.Now().Add(s.timeout))
	if _, err := fmt.Fprintf(s.w, ": %s\n\n", text); err != nil {
		return err
	}
	return s.rc.Flush()
}

type nopWatcher struct{}

func (nopWatcher) C() <-chan struct{} { return nil }
func (nopWatcher) Follow(*uuid.UUID)  {}
func (nopWatcher) Close()             {}

// snapshot builds one authorized snapshot and records its latency and the
// ETA method used (observability only).
func (s *Server) snapshot(ctx context.Context, p orders.Principal, id uuid.UUID) (tracking.Snapshot, error) {
	start := time.Now()
	snap, err := s.tracking.Snapshot(ctx, p, id)
	observability.Snapshot(time.Since(start))
	if err == nil {
		observability.ETA(string(snap.ETA.Method), string(snap.State))
	}
	return snap, err
}
