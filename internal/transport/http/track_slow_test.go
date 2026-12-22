package httpapi_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/tracking"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/domain/presence"
	httpapi "tomatolive/internal/transport/http"
)

// pipeListener serves HTTP over net.Pipe: connections have no kernel buffer,
// so a client that stops reading blocks the server's next write at once.
// This makes the slow-consumer bound deterministic.
type pipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{ch: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }
func (l *pipeListener) dial() net.Conn {
	a, b := net.Pipe()
	l.ch <- b
	return a
}

type oneOrder struct {
	id, owner uuid.UUID
}

func (o oneOrder) Get(_ context.Context, p orders.Principal, id uuid.UUID) (orders.View, error) {
	if id != o.id || p.ID != o.owner {
		return orders.View{}, apperr.New(apperr.KindNotFound, "NOT_FOUND", "order not found")
	}
	return orders.View{ID: id, CustomerID: o.owner, Status: order.Ready, Version: 3, PaymentStatus: "PAID",
		PromisedAt: time.Now().Add(30 * time.Minute)}, nil
}

type noStore struct{}

func (noStore) Plan(context.Context, uuid.UUID) (tracking.Plan, error) { return tracking.Plan{}, nil }
func (noStore) VisibleEvents(context.Context, uuid.UUID, int64, int) ([]tracking.PublicEvent, error) {
	return nil, nil
}
func (noStore) Timeline(context.Context, uuid.UUID, int) ([]tracking.TimelineEvent, error) {
	return nil, nil
}
func (noStore) DispatchEvidence(context.Context, uuid.UUID) (tracking.DispatchEvidence, error) {
	return tracking.DispatchEvidence{}, nil
}
func (noStore) Predict(context.Context, tracking.Prediction) error { return nil }
func (noStore) ActiveOrders(context.Context, uuid.UUID, int) ([]tracking.ActiveOrder, error) {
	return nil, nil
}

type noPresence struct{}

func (noPresence) Samples(context.Context, []uuid.UUID) (map[uuid.UUID]presence.Sample, int64, error) {
	return map[uuid.UUID]presence.Sample{}, time.Now().UnixMilli(), nil
}

func TestTrackSlowConsumerIsClosedByWriteDeadline(t *testing.T) {
	tk, _ := auth.NewTokens(key, "tomato-live", "tomato-live-api")
	actors := &memActors{m: map[uuid.UUID]auth.ActorRecord{}}
	cust, oid := uuid.New(), uuid.New()
	actors.put(cust, auth.RoleCustomer)
	tok, _, _ := tk.Issue(cust, auth.RoleCustomer, 1, time.Hour)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, srv := httpapi.New(httpapi.Deps{
		Log: log, Auth: &auth.Service{Tokens: tk, Store: actors, TTL: time.Hour},
		Orders:       &orders.Service{},
		Tracking:     &tracking.Service{Orders: oneOrder{oid, cust}, Store: noStore{}, Presence: noPresence{}},
		Track:        httpapi.TrackConfig{Heartbeat: 40 * time.Millisecond, Reconcile: time.Hour, WriteTimeout: 150 * time.Millisecond},
		MaxBodyBytes: 4096, RequestTimeout: 5 * time.Second,
	})
	l := newPipeListener()
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = hs.Serve(l) }()
	t.Cleanup(func() { _ = hs.Close() })

	open := func() (net.Conn, *bufio.Reader) {
		c := l.dial()
		req := "GET /api/orders/" + oid.String() + "/track HTTP/1.1\r\nHost: t\r\nAuthorization: Bearer " + tok + "\r\n\r\n"
		go func() { _, _ = io.WriteString(c, req) }()
		r := bufio.NewReader(c)
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				t.Fatalf("reading snapshot: %v", err)
			}
			if strings.HasPrefix(line, "event: order_status") {
				return c, r
			}
		}
	}

	// A reader that keeps reading stays connected.
	good, gr := open()
	defer good.Close()
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = good.SetReadDeadline(time.Now().Add(time.Second))
			if _, err := gr.ReadString('\n'); err != nil && !errors.Is(err, io.EOF) {
				continue
			}
		}
	}()
	// A slow consumer reads the snapshot and then stops reading.
	slow, _ := open()
	defer slow.Close()
	if n := srv.ActiveStreams(); n != 2 {
		t.Fatalf("active streams %d", n)
	}
	deadline := time.Now().Add(3 * time.Second)
	for srv.ActiveStreams() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("slow consumer not closed: active=%d", srv.ActiveStreams())
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The healthy reader is still streaming well after the slow one died.
	time.Sleep(300 * time.Millisecond)
	if srv.ActiveStreams() != 1 {
		t.Fatalf("healthy stream closed too: %d", srv.ActiveStreams())
	}
	close(stop)
}
