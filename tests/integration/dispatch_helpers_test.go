//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/location"
	"tomatolive/internal/domain/geo"
	redisx "tomatolive/internal/infrastructure/redis"
)

var pickup = geo.Point{Lat: restLat, Lng: restLng}

// east returns a point d metres east of the default restaurant.
func east(d float64) geo.Point { return geo.Destination(pickup, 90, d) }

// addRider inserts a normal-mode rider (no cohort) with capacity slots.
func (s *stack) addRider(t testing.TB, capacity int) actor {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO actors (id, role) VALUES ($1,'rider')`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO riders (actor_id, capacity) VALUES ($1,$2)`, id, capacity); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO rider_slots (rider_id, slot_no) SELECT $1, g FROM generate_series(1,$2) g`, id, capacity)
		return err
	})
	if err != nil {
		t.Fatalf("add rider: %v", err)
	}
	s.cleanupRider(t, id, "default")
	return actor{ID: id, Token: s.token(t, id, auth.RoleRider)}
}

// cleanupRider removes the rider's Redis keys after the test so shared
// scopes in the test Redis DB do not accumulate members across runs.
func (s *stack) cleanupRider(t testing.TB, id uuid.UUID, scope string) {
	t.Cleanup(func() {
		ctx := context.Background()
		s.rdb.ZRem(ctx, redisx.GeoKey(scope), id.String())
		s.rdb.ZRem(ctx, redisx.GeoKey(location.GlobalScope), id.String())
		s.rdb.ZRem(ctx, redisx.PresenceKey(scope), id.String())
		s.rdb.Del(ctx, redisx.LocKey(id), redisx.SessKey(id))
	})
}

// ping posts a location through the real HTTP route.
func (s *stack) ping(t testing.TB, a actor, p geo.Point, extra string) resp {
	t.Helper()
	body := fmt.Sprintf(`{"lat":%v,"lng":%v%s}`, p.Lat, p.Lng, extra)
	st, b, err := s.raw("POST", "/api/riders/"+a.ID.String()+"/location", a.Token, []byte(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	return resp{status: st, body: b}
}

func (s *stack) mustPing(t testing.TB, a actor, p geo.Point) {
	t.Helper()
	if r := s.ping(t, a, p, ""); r.status != 200 {
		t.Fatalf("ping: %d %s", r.status, r.body)
	}
}

// readyOrder creates, pays, accepts and readies an order at the default
// restaurant; READY commits generation 1 and its dispatch job.
func (s *stack) readyOrder(t testing.TB, w world) uuid.UUID {
	t.Helper()
	st, b, err := s.raw("POST", "/api/orders", w.Customer.Token, []byte(orderJSON(w.Restaurant.ID, "499.00")),
		map[string]string{"Idempotency-Key": uuid.NewString()})
	if err != nil || st != 201 {
		t.Fatalf("create: %d %s %v", st, b, err)
	}
	var o struct{ ID uuid.UUID }
	_ = json.Unmarshal(b, &o)
	body := paymentBody("evt_"+uuid.NewString(), o.ID, "499.00")
	if st, b, err := s.raw("POST", "/api/payments/webhook", "", body, s.signedHeader(body)); err != nil || st != 200 {
		t.Fatalf("pay: %d %s %v", st, b, err)
	}
	for _, target := range []string{"ACCEPTED", "READY"} {
		st, b, err := s.raw("POST", "/api/orders/"+o.ID.String()+"/status", w.Restaurant.Token, []byte(`{"status":"`+target+`"}`), nil)
		if err != nil || st != 200 {
			t.Fatalf("%s: %d %s %v", target, st, b, err)
		}
	}
	return o.ID
}

// readyOrders builds n READY orders concurrently (bounded).
func (s *stack) readyOrders(t *testing.T, w world, n int) []uuid.UUID {
	t.Helper()
	out := make([]uuid.UUID, n)
	errs := make(chan string, n)
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ft := &fatalCatcher{}
			func() {
				defer func() { _ = recover() }()
				out[i] = s.readyOrder(ft, w)
			}()
			if ft.msg != "" {
				errs <- ft.msg
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	return out
}

// fatalCatcher lets fixture helpers run off the test goroutine.
type fatalCatcher struct {
	testing.TB
	msg string
}

func (f *fatalCatcher) Helper()                   {}
func (f *fatalCatcher) Fatalf(s string, a ...any) { f.msg = fmt.Sprintf(s, a...); panic(f.msg) }
func (f *fatalCatcher) Fatal(a ...any)            { f.msg = fmt.Sprint(a...); panic(f.msg) }
func (f *fatalCatcher) Cleanup(func())            {}

type offerRow struct {
	ID, OrderID, RiderID uuid.UUID
	Slot                 int
	State                string
	Generation           int64
}

func offersOf(t testing.TB, s *stack, orderID uuid.UUID) []offerRow {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT id, order_id, rider_id, slot_no, state, generation FROM offers WHERE order_id=$1 ORDER BY attempt_no`, orderID)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (offerRow, error) {
		var o offerRow
		err := r.Scan(&o.ID, &o.OrderID, &o.RiderID, &o.Slot, &o.State, &o.Generation)
		return o, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// p1Checks loads the independent invariant SQL (tests/sql/p1_invariants.sql)
// and returns its violation query (psql meta-commands stripped).
func p1Checks(t testing.TB) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "sql", "p1_invariants.sql"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	start := strings.Index(text, "SELECT '")
	end := strings.Index(text, "\\echo '== P1 population")
	if start < 0 || end < 0 {
		t.Fatal("p1_invariants.sql layout changed")
	}
	return strings.TrimSuffix(strings.TrimSpace(text[start:end]), ";")
}

// assertP1Invariants runs every P1 check; skip names checks that a test's
// in-process configuration legitimately changes (e.g. the 30s lifetime when
// an expiry test shortens the TTL).
func assertP1Invariants(t testing.TB, s *stack, skip ...string) {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), p1Checks(t))
	if err != nil {
		t.Fatalf("invariant query: %v", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name string
		var v int
		if err := rows.Scan(&name, &v); err != nil {
			t.Fatal(err)
		}
		n++
		skipped := false
		for _, k := range skip {
			if strings.HasPrefix(name, k) {
				skipped = true
			}
		}
		if v != 0 && !skipped {
			t.Errorf("INVARIANT VIOLATION: %s = %d", name, v)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 20 {
		t.Fatalf("only %d invariant checks ran", n)
	}
}

// setSample overwrites a rider's stored timestamps relative to Redis time,
// simulating elapsed time without sleeping (heartbeat/good-fix ages).
func (s *stack) setSample(t testing.TB, rider uuid.UUID, scope string, hbAge, goodAge time.Duration) {
	t.Helper()
	ctx := context.Background()
	now, err := s.loc.Now(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hb, good := now-hbAge.Milliseconds(), now-goodAge.Milliseconds()
	if err := s.rdb.HSet(ctx, redisx.LocKey(rider), "hb_ms", hb, "good_ms", good).Err(); err != nil {
		t.Fatal(err)
	}
	if err := s.rdb.ZAdd(ctx, redisx.PresenceKey(scope), redis.Z{Score: float64(hb), Member: rider.String()}).Err(); err != nil {
		t.Fatal(err)
	}
}
