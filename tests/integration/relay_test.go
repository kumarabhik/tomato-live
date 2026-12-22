//go:build integration

package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/relay"
	"tomatolive/internal/infrastructure/postgres"
)

// countingPublisher records every publication (at-least-once evidence).
type countingPublisher struct {
	mu   sync.Mutex
	seen map[uuid.UUID]int
	fail bool
}

func (p *countingPublisher) Publish(_ context.Context, ev relay.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail {
		return errors.New("redis down")
	}
	if p.seen == nil {
		p.seen = map[uuid.UUID]int{}
	}
	p.seen[ev.EventID]++
	return nil
}

func (p *countingPublisher) total() (rows, pubs int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range p.seen {
		rows++
		pubs += n
	}
	return
}

// crashAfterPublish publishes but "crashes" before marking the row.
type crashAfterPublish struct{ *postgres.OutboxStore }

func (crashAfterPublish) MarkPublished(context.Context, relay.Event) error {
	return errors.New("process killed after publish")
}

// P2-03: the business write and its outbox row commit atomically; a relay
// that crashes after publishing but before acking leaves the row leased; it
// is republished (same event_id) only after the lease expires, then acked.
// Publish failures back off and retry; concurrent relays never double-lease.
func TestOutboxRelayAtLeastOnceCrashAndRetry(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	id := s.readyOrder(t, w)
	ctx := context.Background()
	rows := count(t, s, `SELECT count(*) FROM outbox_events WHERE order_id=$1 AND published_at IS NULL`, id)
	if ev := count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1`, id); rows != ev || rows == 0 {
		t.Fatalf("each committed event has exactly one outbox row: events=%d outbox=%d", ev, rows)
	}
	store := &postgres.OutboxStore{Pool: s.pool}

	// 1. Crash after publish: published once, row stays leased (not acked).
	pub := &countingPublisher{}
	crashed := &relay.Service{Store: crashAfterPublish{store}, Publisher: pub, Lease: time.Second}
	if n, err := crashed.RunOnce(ctx); err != nil || n < rows {
		t.Fatalf("crashed relay leased %d: %v", n, err)
	}
	eq(t, "nothing acked after the crash", count(t, s, `SELECT count(*) FROM outbox_events WHERE order_id=$1 AND published_at IS NOT NULL`, id), 0)
	// 2. While the lease is live a healthy relay takes nothing.
	healthy := &relay.Service{Store: store, Publisher: pub, Lease: time.Second}
	if n, _ := healthy.RunOnce(ctx); n != 0 {
		t.Fatalf("live leases re-leased: %d", n)
	}
	// 3. After expiry the rows are republished and acked.
	time.Sleep(1200 * time.Millisecond)
	for i := 0; i < 5; i++ {
		if n, _ := healthy.RunOnce(ctx); n == 0 {
			break
		}
	}
	eq(t, "all acked", count(t, s, `SELECT count(*) FROM outbox_events WHERE order_id=$1 AND published_at IS NOT NULL AND lease_token IS NULL`, id), rows)
	r, p := pub.total()
	if r != rows || p != 2*rows {
		t.Fatalf("each row published exactly twice (crash + recovery): rows=%d pubs=%d", r, p)
	}
	eq(t, "attempts recorded", count(t, s, `SELECT count(*) FROM outbox_events WHERE order_id=$1 AND attempts=2`, id), rows)

	// 4. Publish failure: retry with backoff, nothing acked, then success.
	if r := s.setStatus(t, w.Admin, id, "CANCELLED"); r.status != 200 {
		t.Fatal("cancel")
	}
	down := &countingPublisher{fail: true}
	if n, _ := (&relay.Service{Store: store, Publisher: down}).RunOnce(ctx); n == 0 {
		t.Fatal("cancel event not leased")
	}
	eq(t, "failed publish not acked", count(t, s, `SELECT count(*) FROM outbox_events WHERE order_id=$1 AND published_at IS NULL AND lease_token IS NULL AND lease_until > clock_timestamp()`, id), 1)
	time.Sleep(relay.RetryDelay(1) + 100*time.Millisecond)
	ok := &countingPublisher{}
	if n, _ := (&relay.Service{Store: store, Publisher: ok}).RunOnce(ctx); n != 1 {
		t.Fatalf("retry after backoff leased %d", n)
	}
	eq(t, "all acked after retry", count(t, s, `SELECT count(*) FROM outbox_events WHERE order_id=$1 AND published_at IS NULL`, id), 0)
}

func TestOutboxConcurrentRelaysNeverDoubleLease(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	for i := 0; i < 8; i++ {
		s.readyOrder(t, w)
	}
	total := count(t, s, `SELECT count(*) FROM outbox_events WHERE published_at IS NULL`)
	pub := &countingPublisher{}
	store := &postgres.OutboxStore{Pool: s.pool}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r := &relay.Service{Store: store, Publisher: pub, BatchSize: 3, Concurrency: 2, Lease: 30 * time.Second}
			for {
				n, err := r.RunOnce(context.Background())
				if err != nil {
					t.Error(err)
					return
				}
				if n == 0 {
					return
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	rows, pubs := pub.total()
	if rows != total || pubs != total {
		t.Fatalf("concurrent relays: rows=%d pubs=%d want %d each (no double lease)", rows, pubs, total)
	}
	eq(t, "all acked", count(t, s, `SELECT count(*) FROM outbox_events WHERE published_at IS NULL`), 0)
	eq(t, "no published row holds a lease", count(t, s, `SELECT count(*) FROM outbox_events WHERE published_at IS NOT NULL AND lease_token IS NOT NULL`), 0)
}
