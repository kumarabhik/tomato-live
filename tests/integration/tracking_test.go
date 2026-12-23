//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/tracking"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/order"
	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/verification"
)

// sseClient is one live GET /api/orders/{id}/track connection, parsed with
// the independent verification parser (Codex, internal/verification/sse.go).
type sseClient struct {
	status int
	body   []byte // non-200 response body
	events chan verification.SSEEvent
	done   chan error
	cancel context.CancelFunc

	mu  sync.Mutex
	raw bytes.Buffer // every byte received (comments included)
	all []verification.SSEEvent
}

type teeWriter struct{ c *sseClient }

func (w teeWriter) Write(p []byte) (int, error) {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	return w.c.raw.Write(p)
}

func (s *stack) openTrack(t *testing.T, token string, id uuid.UUID, lastEventID string) *sseClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", s.srv.URL+"/api/orders/"+id.String()+"/track", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	c := &sseClient{status: res.StatusCode, events: make(chan verification.SSEEvent, 256), done: make(chan error, 1), cancel: cancel}
	if res.StatusCode != 200 {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(res.Body)
		res.Body.Close()
		cancel()
		c.body = buf.Bytes()
		return c
	}
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type %q", ct)
	}
	t.Cleanup(func() { cancel(); res.Body.Close() })
	go func() {
		r := io.TeeReader(res.Body, teeWriter{c})
		err := verification.ReadSSE(ctx, r, func(e verification.SSEEvent) error {
			c.mu.Lock()
			c.all = append(c.all, e)
			c.mu.Unlock()
			c.events <- e
			return nil
		})
		c.done <- err
		close(c.events)
	}()
	return c
}

// next returns the next event of type typ within d (other events are kept in
// c.all). It fails if the stream ends first.
func (c *sseClient) next(t *testing.T, typ string, d time.Duration) verification.SSEEvent {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case e, ok := <-c.events:
			if !ok {
				t.Fatalf("stream ended before %q; got %v", typ, c.types())
			}
			if e.Event == typ {
				return e
			}
		case <-deadline:
			t.Fatalf("no %q within %v; got %v", typ, d, c.types())
		}
	}
}

// closed waits until the server ends the stream.
func (c *sseClient) closed(t *testing.T, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case _, ok := <-c.events:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatalf("stream not closed within %v; got %v", d, c.types())
		}
	}
}

// quiet collects events for d and returns them.
func (c *sseClient) quiet(d time.Duration) []verification.SSEEvent {
	var out []verification.SSEEvent
	deadline := time.After(d)
	for {
		select {
		case e, ok := <-c.events:
			if !ok {
				return out
			}
			out = append(out, e)
		case <-deadline:
			return out
		}
	}
}

func (c *sseClient) types() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, e := range c.all {
		out = append(out, e.Event+"#"+e.ID)
	}
	return out
}

func decode(t *testing.T, e verification.SSEEvent) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(e.Data), &m); err != nil {
		t.Fatalf("bad data %q: %v", e.Data, err)
	}
	return m
}

// P2-04/P2-05: snapshot first (id = public version), fenced live location
// and ETA without ids, a new position published by ingestion, status changes
// relayed from the outbox in version order, heartbeat comments, and close at
// the terminal status.
func TestTrackLifecycleSnapshotLiveStatusTerminal(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	a := s.addRider(t, 1)
	id, _, claim := s.assignedFor(t, w, a)
	s.relayAll(t)
	_, _, v, _ := orderState(t, s, id)

	c := s.openTrack(t, w.Customer.Token, id, "")
	first := c.next(t, "order_status", 3*time.Second)
	if first.ID != strconv.FormatInt(v, 10) || c.types()[0] != "order_status#"+first.ID {
		t.Fatalf("first frame must be the snapshot with id=version %d: %v", v, c.types())
	}
	st := decode(t, first)
	if st["status"] != "READY" || st["assignment"].(map[string]any)["assignment_id"] != claim.String() {
		t.Fatalf("snapshot %v", st)
	}
	loc := c.next(t, "rider_location", 3*time.Second)
	if loc.ID != "" || decode(t, loc)["assignment_id"] != claim.String() {
		t.Fatalf("location frame %+v", loc)
	}
	e := decode(t, c.next(t, "eta_update", 3*time.Second))
	if e["eta_method"] != "heuristic" || e["eta_seconds"] == nil || e["stops_before"] != float64(0) {
		t.Fatalf("eta %v", e)
	}

	// A new fix is published by the ingest script and reaches the stream.
	p2 := east(120)
	s.mustPing(t, a, p2)
	for {
		l := decode(t, c.next(t, "rider_location", 3*time.Second))
		if l["lng"].(float64) > p2.Lng-1e-6 && l["lng"].(float64) < p2.Lng+1e-6 {
			break
		}
	}
	if !strings.Contains(c.rawString(), ": keepalive") {
		time.Sleep(testTrack.Heartbeat + 100*time.Millisecond)
		if !strings.Contains(c.rawString(), ": keepalive") {
			t.Fatal("no heartbeat comment")
		}
	}

	if r := s.statusBody(t, a, id, `{"status":"PICKED_UP"}`); r.status != 200 {
		t.Fatalf("pickup %d %s", r.status, r.body)
	}
	s.relayAll(t)
	pu := c.next(t, "order_status", 3*time.Second)
	if pu.ID != strconv.FormatInt(v+1, 10) || decode(t, pu)["status"] != "PICKED_UP" {
		t.Fatalf("pickup frame %+v", pu)
	}
	if r := s.statusBody(t, a, id, `{"status":"DELIVERED"}`); r.status != 200 {
		t.Fatalf("deliver %d %s", r.status, r.body)
	}
	s.relayAll(t)
	dl := c.next(t, "order_status", 3*time.Second)
	if dl.ID != strconv.FormatInt(v+2, 10) || decode(t, dl)["status"] != "DELIVERED" {
		t.Fatalf("delivered frame %+v", dl)
	}
	c.closed(t, 3*time.Second)
	assertMonotoneIDs(t, c)
	waitZeroStreams(t, s)
	assertP1Invariants(t, s)
}

func (c *sseClient) rawString() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.raw.String()
}

func assertMonotoneIDs(t *testing.T, c *sseClient) {
	t.Helper()
	last := int64(-1)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.all {
		if e.ID == "" {
			if e.Event == "order_status" || e.Event == "order_event" {
				t.Fatalf("%s without id", e.Event)
			}
			continue
		}
		n, err := strconv.ParseInt(e.ID, 10, 64)
		if err != nil || n <= last {
			t.Fatalf("ids not strictly increasing: %v", c.typesLocked())
		}
		last = n
	}
}

func (c *sseClient) typesLocked() []string {
	var out []string
	for _, e := range c.all {
		out = append(out, e.Event+"#"+e.ID)
	}
	return out
}

func waitZeroStreams(t *testing.T, s *stack) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if s.api.ActiveStreams() == 0 && s.hub.Watchers() == 0 {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("streams=%d watchers=%d after all clients ended", s.api.ActiveStreams(), s.hub.Watchers())
}

// Last-Event-ID replays only visible events after it (order_event, ids in
// order), then the snapshot. A duplicate publication (relay crash after
// publish, before ack: the row is re-published) produces no duplicate frame.
func TestTrackReplayAndDuplicatePublication(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.readyOrder(t, w) // versions: created 1, paid 2, accepted 3, ready 4
	_, _, v, _ := orderState(t, s, id)
	c := s.openTrack(t, w.Customer.Token, id, "1")
	for want := int64(2); want <= v; want++ {
		e := c.next(t, "order_event", 3*time.Second)
		if e.ID != strconv.FormatInt(want, 10) {
			t.Fatalf("replay ids %v", c.types())
		}
		if strings.Contains(e.Data, "customer_id") || strings.Contains(e.Data, "dropoff") {
			t.Fatalf("replay leaks private fields: %s", e.Data)
		}
	}
	if snap := c.next(t, "order_status", 3*time.Second); snap.ID != strconv.FormatInt(v, 10) {
		t.Fatalf("snapshot after replay %+v", snap)
	}

	// Non-terminal duplicates: re-publish every event of the order while it
	// is still READY, and let several reconcile ticks pass. Each wake causes a
	// refresh, but an unchanged public version must not be sent again.
	s.relayAll(t)
	if _, err := s.pool.Exec(context.Background(), `UPDATE outbox_events SET published_at=NULL WHERE order_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if n := s.relayAll(t); n == 0 {
		t.Fatal("duplicate publication relayed nothing")
	}
	for _, e := range c.quiet(3 * testTrack.Reconcile) {
		if e.Event == "order_status" || e.Event == "order_event" {
			t.Fatalf("duplicate notification re-sent version %s: %v", e.ID, c.types())
		}
	}

	// Cancel (admin) -> one public version. Publish it twice.
	if r := s.setStatus(t, w.Admin, id, "CANCELLED"); r.status != 200 {
		t.Fatalf("cancel %d %s", r.status, r.body)
	}
	if n := s.relayAll(t); n == 0 {
		t.Fatal("nothing relayed")
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE outbox_events SET published_at=NULL WHERE order_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	s.relayAll(t) // duplicate publication of every event of the order
	end := c.next(t, "order_status", 3*time.Second)
	if end.ID != strconv.FormatInt(v+1, 10) || decode(t, end)["status"] != "CANCELLED" {
		t.Fatalf("cancel frame %+v", end)
	}
	c.closed(t, 3*time.Second)
	n := 0
	for _, x := range c.types() {
		if strings.HasPrefix(x, "order_status#"+strconv.FormatInt(v+1, 10)) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("duplicate publication produced %d frames: %v", n, c.types())
	}
	// Reconnect after terminal: snapshot then immediate close.
	c2 := s.openTrack(t, w.Customer.Token, id, strconv.FormatInt(v+1, 10))
	if e := c2.next(t, "order_status", 3*time.Second); decode(t, e)["status"] != "CANCELLED" {
		t.Fatal("terminal reconnect snapshot")
	}
	c2.closed(t, 3*time.Second)
}

// Authorization: owner and admin stream; another customer and a missing
// order get the same 404; riders and restaurants are 403; no token 401.
// Several subscribers on one order all receive the change.
func TestTrackAuthorizationAndMultipleSubscribers(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.readyOrder(t, w)
	if c := s.openTrack(t, w.Customer2.Token, id, ""); c.status != 404 || !strings.Contains(string(c.body), "NOT_FOUND") {
		t.Fatalf("foreign customer: %d %s", c.status, c.body)
	}
	if c := s.openTrack(t, w.Customer.Token, uuid.New(), ""); c.status != 404 {
		t.Fatalf("missing order: %d", c.status)
	}
	if c := s.openTrack(t, w.Restaurant.Token, id, ""); c.status != 403 {
		t.Fatalf("restaurant: %d %s", c.status, c.body)
	}
	if c := s.openTrack(t, w.Rider.Token, id, ""); c.status != 403 {
		t.Fatalf("rider: %d", c.status)
	}
	if c := s.openTrack(t, "", id, ""); c.status != 401 {
		t.Fatalf("anonymous: %d", c.status)
	}
	subs := []*sseClient{s.openTrack(t, w.Customer.Token, id, ""), s.openTrack(t, w.Customer.Token, id, ""), s.openTrack(t, w.Admin.Token, id, "")}
	for _, c := range subs {
		c.next(t, "order_status", 3*time.Second)
	}
	if r := s.setStatus(t, w.Admin, id, "CANCELLED"); r.status != 200 {
		t.Fatal("cancel")
	}
	s.relayAll(t)
	for _, c := range subs {
		if decode(t, c.next(t, "order_status", 3*time.Second))["status"] != "CANCELLED" {
			t.Fatal("subscriber missed the change")
		}
		c.closed(t, 3*time.Second)
	}
	waitZeroStreams(t, s)
}

// Privacy (I11/I17): after an offline revocation no position of the old
// rider is ever sent, even when that rider keeps pinging; the new rider's
// position appears only with the new assignment id.
func TestTrackNeverLeaksRevokedOrSupersededRider(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	a, b := s.addRider(t, 1), s.addRider(t, 1)
	id, _, claimA := s.assignedFor(t, w, a)
	s.relayAll(t)
	c := s.openTrack(t, w.Customer.Token, id, "")
	c.next(t, "order_status", 3*time.Second)
	if decode(t, c.next(t, "rider_location", 3*time.Second))["assignment_id"] != claimA.String() {
		t.Fatal("first location")
	}
	waitAssignedAge(t, s, claimA, testGrace)
	s.setSample(t, a.ID, "default", 61*time.Second, 61*time.Second)
	if n, err := s.dispatch.RevokeOffline(context.Background(), testGrace, 100); err != nil || n != 1 {
		t.Fatalf("revoke %d %v", n, err)
	}
	s.relayAll(t)
	rv := decode(t, c.next(t, "order_status", 3*time.Second))
	if rv["assignment"] != nil || rv["status"] != "READY" {
		t.Fatalf("revocation frame %v", rv)
	}
	// The revoked rider comes back and keeps moving near the customer.
	s.mustPing(t, a, east(77))
	s.mustPing(t, a, east(66))
	for _, e := range c.quiet(3 * testTrack.Reconcile) {
		if e.Event == "rider_location" {
			t.Fatalf("revoked rider position leaked: %s", e.Data)
		}
	}
	if sn, err := s.tracking.Snapshot(context.Background(), orders.Principal{ID: w.Customer.ID, Role: order.RoleCustomer}, id); err != nil || sn.Location != nil {
		t.Fatalf("snapshot after revoke: %+v %v", sn.Location, err)
	}
	// B takes the order.
	s.mustPing(t, b, east(900))
	s.drainDueOnce(t)
	offs := offersOf(t, s, id)
	last := offs[len(offs)-1]
	if last.RiderID != b.ID {
		t.Fatalf("offer went to %s", last.RiderID)
	}
	res := s.accept(t, b, last.ID)
	if res.status != 200 {
		t.Fatalf("accept b %d %s", res.status, res.body)
	}
	claimB := assignmentOf(t, res).AssignmentID
	s.relayAll(t)
	if decode(t, c.next(t, "order_status", 3*time.Second))["assignment"].(map[string]any)["assignment_id"] != claimB.String() {
		t.Fatal("new assignment frame")
	}
	l := decode(t, c.next(t, "rider_location", 3*time.Second))
	if l["assignment_id"] != claimB.String() || l["lng"].(float64) < east(899).Lng {
		t.Fatalf("location after reassignment not B's: %v", l)
	}
	// Every location frame after the revocation frame carries B's claim.
	c.mu.Lock()
	after := false
	for _, e := range c.all {
		if e.Event == "order_status" && strings.Contains(e.Data, `"assignment":null`) {
			after = true
		}
		if after && e.Event == "rider_location" && !strings.Contains(e.Data, claimB.String()) {
			c.mu.Unlock()
			t.Fatalf("non-current assignment position after revocation: %s", e.Data)
		}
	}
	c.mu.Unlock()
	assertP1Invariants(t, s)
}

// Redis outage: Pub/Sub down still delivers status via the periodic
// reconcile; presence down yields UNKNOWN, never a guessed position or ETA.
func TestTrackRedisOutage(t *testing.T) {
	s := newStack(t, stackOpts{noHub: true}) // no Pub/Sub signals at all
	w := newWorld(t, s)
	id := s.readyOrder(t, w)
	c := s.openTrack(t, w.Customer.Token, id, "")
	c.next(t, "order_status", 3*time.Second)
	if r := s.setStatus(t, w.Admin, id, "CANCELLED"); r.status != 200 {
		t.Fatal("cancel")
	}
	// Not relayed and no hub: the reconcile tick alone must deliver it.
	if decode(t, c.next(t, "order_status", 3*time.Second))["status"] != "CANCELLED" {
		t.Fatal("reconcile did not deliver the status")
	}
	c.closed(t, 3*time.Second)

	// Presence unreachable for an assigned order.
	a := s.addRider(t, 1)
	id2, _, _ := s.assignedFor(t, w, a)
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = dead.Close() })
	down := &tracking.Service{Orders: s.orders, Store: s.tstore, Presence: &redisx.Location{Client: dead}, ETA: testETA}
	sn, err := down.Snapshot(context.Background(), orders.Principal{ID: w.Customer.ID, Role: order.RoleCustomer}, id2)
	if err != nil {
		t.Fatal(err)
	}
	if !sn.PresenceErr || sn.State != eta.LocationUnknown || sn.Location != nil || sn.ETA.ETASeconds != nil || sn.ETA.Reason != eta.ReasonLocationUnknown {
		t.Fatalf("outage snapshot must be UNKNOWN without ETA: %+v", sn)
	}
	if sn.Order.Status != order.Ready {
		t.Fatal("canonical status still from PostgreSQL")
	}
}

// Bounds: per-actor stream cap (429), token expiry ends the stream with
// stream_end, and closed streams release every slot and watcher.
func TestTrackBoundsAndTokenExpiry(t *testing.T) {
	tc := testTrack
	tc.MaxStreamsPerActor = 2
	s := newStack(t, stackOpts{track: &tc})
	w := newWorld(t, s)
	id := s.readyOrder(t, w)
	c1, c2 := s.openTrack(t, w.Customer.Token, id, ""), s.openTrack(t, w.Customer.Token, id, "")
	c1.next(t, "order_status", 3*time.Second)
	c2.next(t, "order_status", 3*time.Second)
	if c3 := s.openTrack(t, w.Customer.Token, id, ""); c3.status != 429 || !strings.Contains(string(c3.body), "TOO_MANY_STREAMS") {
		t.Fatalf("third stream: %d %s", c3.status, c3.body)
	}
	c1.cancel()
	c2.cancel()
	waitZeroStreams(t, s)

	// exp already passed but inside the verifier's clock leeway: the token
	// authenticates for ~2 more seconds; the stream must end exactly then.
	tok, _, err := s.tokens.Issue(w.Customer.ID, auth.RoleCustomer, 1, -auth.ClockLeeway+2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c := s.openTrack(t, tok, id, "")
	c.next(t, "order_status", 3*time.Second)
	end := decode(t, c.next(t, "stream_end", 4*time.Second))
	if end["reason"] != "LIFETIME_OR_TOKEN_EXPIRY" {
		t.Fatalf("stream_end %v", end)
	}
	c.closed(t, 2*time.Second)
	time.Sleep(1100 * time.Millisecond) // jwt exp has one-second resolution
	if r := s.openTrack(t, tok, id, ""); r.status != 401 {
		t.Fatalf("expired token reconnect: %d", r.status)
	}
	waitZeroStreams(t, s)
}

// Graceful shutdown ends open streams with stream_end SERVER_SHUTDOWN.
func TestTrackServerShutdownEndsStreams(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.readyOrder(t, w)
	c := s.openTrack(t, w.Customer.Token, id, "")
	c.next(t, "order_status", 3*time.Second)
	s.api.CloseStreams()
	if decode(t, c.next(t, "stream_end", 3*time.Second))["reason"] != "SERVER_SHUTDOWN" {
		t.Fatal("shutdown reason")
	}
	c.closed(t, 2*time.Second)
	waitZeroStreams(t, s)
}

// P2 gap (batch 7): revoking access while a stream is open ends it with
// stream_end AUTHORIZATION_REVOKED at the next refresh (within Reconcile),
// not at token expiry; a reconnect with the same token is refused. Covers
// both revocation paths: actor disabled and token-version bump.
func TestTrackStreamEndsOnAuthorizationRevocation(t *testing.T) {
	s := newStack(t, stackOpts{})
	for _, tc := range []struct {
		name, sql string
	}{
		{"actor disabled", `UPDATE actors SET enabled = false WHERE id = $1`},
		{"token version bumped", `UPDATE actors SET token_version = token_version + 1 WHERE id = $1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t, s)
			id := s.readyOrder(t, w)
			c := s.openTrack(t, w.Customer.Token, id, "")
			c.next(t, "order_status", 3*time.Second)
			if _, err := s.pool.Exec(context.Background(), tc.sql, w.Customer.ID); err != nil {
				t.Fatal(err)
			}
			revokedAt := time.Now()
			end := decode(t, c.next(t, "stream_end", 3*time.Second))
			if end["reason"] != "AUTHORIZATION_REVOKED" {
				t.Fatalf("stream_end %v", end)
			}
			if took := time.Since(revokedAt); took > 2*testTrack.Reconcile+time.Second {
				t.Fatalf("revocation took %s (reconcile %s)", took, testTrack.Reconcile)
			}
			c.closed(t, 2*time.Second)
			if r := s.openTrack(t, w.Customer.Token, id, ""); r.status != 401 {
				t.Fatalf("revoked token reconnect: %d", r.status)
			}
			waitZeroStreams(t, s)
		})
	}
}
