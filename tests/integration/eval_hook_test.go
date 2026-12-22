//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/eval"
	"tomatolive/internal/domain/geo"
	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/testutil"
)

type actorsResp struct {
	Riders []struct {
		ID       uuid.UUID `json:"id"`
		Token    string    `json:"token"`
		Capacity int       `json:"capacity"`
	} `json:"riders"`
	Restaurants []struct {
		ID    uuid.UUID `json:"id"`
		Token string    `json:"token"`
	} `json:"restaurants"`
	Customers []struct {
		ID    uuid.UUID `json:"id"`
		Token string    `json:"token"`
	} `json:"customers"`
}

func provision(t *testing.T, s *stack, body string) actorsResp {
	t.Helper()
	r := s.call(t, "POST", "/api/eval/actors", "", body)
	if r.status != 201 {
		t.Fatalf("provision: %d %s", r.status, r.body)
	}
	var out actorsResp
	if err := json.Unmarshal(r.body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func cohortOf(t *testing.T, s *stack, actor uuid.UUID) uuid.UUID {
	t.Helper()
	var c uuid.UUID
	if err := s.pool.QueryRow(context.Background(), `SELECT cohort_id FROM actors WHERE id=$1`, actor).Scan(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

// Evaluator-scale invocation: verifies DB rows, physical slots, exact
// restaurant placement and seed (not real-ping) Redis presence independently
// of the HTTP response.
func TestEvalHookEvaluatorScale(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	start := time.Now()
	out := provision(t, s, `{"riders":100,"restaurants":10,"customers":200,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}`)
	elapsed := time.Since(start)
	t.Logf("provisioned 100/10/200 in %s", elapsed)
	if len(out.Riders) != 100 || len(out.Restaurants) != 10 || len(out.Customers) != 200 {
		t.Fatalf("counts %d/%d/%d", len(out.Riders), len(out.Restaurants), len(out.Customers))
	}
	seen := map[uuid.UUID]bool{}
	for _, r := range out.Riders {
		if r.Capacity != 2 || seen[r.ID] {
			t.Fatalf("rider %v capacity %d dup=%v", r.ID, r.Capacity, seen[r.ID])
		}
		seen[r.ID] = true
	}
	cohort := cohortOf(t, s, out.Riders[0].ID)
	p := s.pool
	checks := []struct {
		name string
		sql  string
		want int
	}{
		{"cohort READY", `SELECT count(*) FROM eval_cohorts WHERE id=$1 AND status='READY'`, 1},
		{"actors in cohort", `SELECT count(*) FROM actors WHERE cohort_id=$1`, 310},
		{"admins in cohort", `SELECT count(*) FROM actors WHERE cohort_id=$1 AND role='admin'`, 0},
		{"riders", `SELECT count(*) FROM riders r JOIN actors a ON a.id=r.actor_id WHERE a.cohort_id=$1 AND r.capacity=2`, 100},
		{"physical slots", `SELECT count(*) FROM rider_slots s JOIN actors a ON a.id=s.rider_id WHERE a.cohort_id=$1`, 200},
		{"riders with slot set != {1,2}", `SELECT count(*) FROM (SELECT s.rider_id FROM rider_slots s JOIN actors a ON a.id=s.rider_id
			WHERE a.cohort_id=$1 GROUP BY s.rider_id HAVING array_agg(s.slot_no ORDER BY s.slot_no) <> ARRAY[1,2]) x`, 0},
		{"restaurants exactly at near", `SELECT count(*) FROM restaurants r JOIN actors a ON a.id=r.actor_id
			WHERE a.cohort_id=$1 AND r.pickup_lat=12.9716 AND r.pickup_lng=77.5946`, 10},
		{"customers with seeded dropoff", `SELECT count(*) FROM customers c JOIN actors a ON a.id=c.actor_id
			WHERE a.cohort_id=$1 AND c.default_dropoff_lat IS NOT NULL`, 200},
	}
	for _, c := range checks {
		if got := testutil.Count(t, p, c.sql, cohort); got != c.want {
			t.Fatalf("%s: got %d want %d", c.name, got, c.want)
		}
	}

	ctx := context.Background()
	scope := eval.ScopeForCohort(cohort)
	if n := s.rdb.ZCard(ctx, redisx.GeoKey(scope)).Val(); n != 100 {
		t.Fatalf("GEO members %d", n)
	}
	if n := s.rdb.ZCard(ctx, redisx.PresenceKey(scope)).Val(); n != 100 {
		t.Fatalf("presence members %d", n)
	}
	near := geo.Point{Lat: 12.9716, Lng: 77.5946}
	for _, r := range out.Riders {
		h := s.rdb.HGetAll(ctx, redisx.LocKey(r.ID)).Val()
		if h["real_ping"] != "0" || h["source"] != "seed" || h["scope"] != scope {
			t.Fatalf("rider %s loc hash %v: must be a seed sample", r.ID, h)
		}
		pos := s.rdb.GeoPos(ctx, redisx.GeoKey(scope), r.ID.String()).Val()
		if len(pos) != 1 || pos[0] == nil {
			t.Fatalf("rider %s missing from GEO", r.ID)
		}
		d := geo.HaversineMeters(near, geo.Point{Lat: pos[0].Latitude, Lng: pos[0].Longitude})
		if d < 295 || d > 1505 { // GEO geohash storage is accurate to well under 1 m
			t.Fatalf("rider %s seeded %.1f m from near, want 300-1500", r.ID, d)
		}
		if ttl := s.rdb.TTL(ctx, redisx.LocKey(r.ID)).Val(); ttl < 23*time.Hour {
			t.Fatalf("loc retention %s must exceed revoke grace by a wide margin", ttl)
		}
	}
	t.Cleanup(func() {
		ids := make([]uuid.UUID, len(out.Riders))
		for i, r := range out.Riders {
			ids[i] = r.ID
		}
		_ = (&redisx.Presence{Client: s.rdb}).RemoveRiders(context.Background(), scope, ids)
	})
}

// P0-08: role-based ownership with real persisted actors and tokens.
func TestEvalTokensRoleAndOwnership(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	out := provision(t, s, `{"riders":2,"restaurants":1,"customers":1,"near":{"lat":51.5074,"lng":-0.1278},"rider_capacity":1}`)
	a, b := out.Riders[0], out.Riders[1]
	cust, rest := out.Customers[0].Token, out.Restaurants[0].Token

	exactEmptyOffers(t, s.call(t, "GET", "/api/riders/"+a.ID.String()+"/offers", a.Token, nil))
	expect(t, s.call(t, "GET", "/api/riders/"+b.ID.String()+"/offers", a.Token, nil), 403, "FORBIDDEN")
	// Legacy evaluator token reports location (lat/lng only, arrival order).
	expect(t, s.call(t, "POST", "/api/riders/"+a.ID.String()+"/location", a.Token, `{"lat":51.5,"lng":-0.12}`), 200, "")
	expect(t, s.call(t, "POST", "/api/riders/"+b.ID.String()+"/location", a.Token, `{"lat":51.5,"lng":-0.12}`), 403, "FORBIDDEN")
	expect(t, s.call(t, "GET", "/api/riders/"+a.ID.String()+"/offers", cust, nil), 403, "FORBIDDEN")
	// The hook's customer token creates a real order (P0-11). No dropoff is
	// supplied, so the seeded customer location is used (eval fallback, A10).
	created := s.callH(t, "POST", "/api/orders", cust,
		`{"restaurant_id":"`+out.Restaurants[0].ID.String()+`","total":499.00}`, map[string]string{"Idempotency-Key": "eval-k1"})
	expect(t, created, 201, "")
	var src string
	if err := s.pool.QueryRow(context.Background(), `SELECT dropoff_source FROM orders WHERE id=$1`, decodeOrder(t, created).ID).Scan(&src); err != nil || src != "customer_seed" {
		t.Fatalf("dropoff_source %q %v", src, err)
	}
	expect(t, s.call(t, "POST", "/api/orders", rest, `{}`), 403, "FORBIDDEN")
	expect(t, s.call(t, "POST", "/api/orders", a.Token, `{}`), 403, "FORBIDDEN")

	// Disabling an actor or bumping its token version revokes its token.
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `UPDATE actors SET enabled=false WHERE id=$1`, a.ID); err != nil {
		t.Fatal(err)
	}
	expect(t, s.call(t, "GET", "/api/riders/"+a.ID.String()+"/offers", a.Token, nil), 401, "UNAUTHENTICATED")
	if _, err := s.pool.Exec(ctx, `UPDATE actors SET token_version=token_version+1 WHERE id=$1`, b.ID); err != nil {
		t.Fatal(err)
	}
	expect(t, s.call(t, "GET", "/api/riders/"+b.ID.String()+"/offers", b.Token, nil), 401, "UNAUTHENTICATED")
}

// P0-07: two invocations at the same near produce isolated cohorts/scopes.
func TestEvalCohortIsolationAndGlobalCoordinates(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	body := `{"riders":3,"restaurants":1,"customers":1,"near":{"lat":12.9716,"lng":77.5946},"rider_capacity":2}`
	first, second := provision(t, s, body), provision(t, s, body)
	c1, c2 := cohortOf(t, s, first.Riders[0].ID), cohortOf(t, s, second.Riders[0].ID)
	if c1 == c2 || cohortOf(t, s, first.Restaurants[0].ID) != c1 || cohortOf(t, s, second.Restaurants[0].ID) != c2 {
		t.Fatal("each invocation must create its own cohort containing its actors")
	}
	ctx := context.Background()
	for _, r := range second.Riders {
		if s.rdb.GeoPos(ctx, redisx.GeoKey(eval.ScopeForCohort(c1)), r.ID.String()).Val()[0] != nil {
			t.Fatal("second cohort's rider leaked into first cohort's GEO scope")
		}
	}
	for _, near := range []string{`{"lat":28.6139,"lng":77.2090}`, `{"lat":51.5074,"lng":-0.1278}`, `{"lat":-33.8688,"lng":151.2093}`, `{"lat":40.7128,"lng":-74.0060}`} {
		out := provision(t, s, `{"riders":2,"restaurants":1,"customers":1,"near":`+near+`,"rider_capacity":2}`)
		var n geo.Point
		_ = json.Unmarshal([]byte(near), &n)
		var lat, lng float64
		if err := s.pool.QueryRow(ctx, `SELECT pickup_lat, pickup_lng FROM restaurants WHERE actor_id=$1`, out.Restaurants[0].ID).Scan(&lat, &lng); err != nil {
			t.Fatal(err)
		}
		if lat != n.Lat || lng != n.Lng {
			t.Fatalf("restaurant not exactly at near %v: %v,%v", n, lat, lng)
		}
	}
}

// Seed failure with Redis unreachable: 503, nothing reported, nothing left in
// PostgreSQL.
func TestEvalSeedFailureRedisDownLeavesNoActors(t *testing.T) {
	dead, err := redisx.New("redis://127.0.0.1:1/0")
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	s := newStack(t, stackOpts{evalMode: true, presence: &redisx.Presence{Client: dead}})
	r := s.call(t, "POST", "/api/eval/actors", "", `{"riders":5,"restaurants":1,"customers":2,"near":{"lat":1,"lng":1},"rider_capacity":2}`)
	expect(t, r, 503, "SEED_FAILED")
	for _, table := range []string{"eval_cohorts", "actors", "riders", "rider_slots", "restaurants", "customers"} {
		if n := testutil.Count(t, s.pool, "SELECT count(*) FROM "+table); n != 0 {
			t.Fatalf("%s has %d rows after failed seed", table, n)
		}
	}
}

// failAfterSeed writes real Redis presence and then reports failure, so the
// cleanup path must remove real keys.
type failAfterSeed struct {
	real *redisx.Presence
	ids  []uuid.UUID
	sc   string
}

func (f *failAfterSeed) SeedRiders(ctx context.Context, scope string, riders []eval.RiderSeed) error {
	f.sc = scope
	for _, r := range riders {
		f.ids = append(f.ids, r.ID)
	}
	if err := f.real.SeedRiders(ctx, scope, riders); err != nil {
		return err
	}
	return errors.New("injected failure after partial seed")
}
func (f *failAfterSeed) RemoveRiders(ctx context.Context, scope string, ids []uuid.UUID) error {
	return f.real.RemoveRiders(ctx, scope, ids)
}

func TestEvalSeedFailureCleansRedisAndDB(t *testing.T) {
	rdb := testutil.Redis(t)
	fa := &failAfterSeed{real: &redisx.Presence{Client: rdb}}
	s := newStack(t, stackOpts{evalMode: true, presence: fa})
	r := s.call(t, "POST", "/api/eval/actors", "", `{"riders":4,"restaurants":1,"customers":1,"near":{"lat":1,"lng":1},"rider_capacity":2}`)
	expect(t, r, 503, "SEED_FAILED")
	ctx := context.Background()
	if n := rdb.Exists(ctx, redisx.GeoKey(fa.sc), redisx.PresenceKey(fa.sc)).Val(); n != 0 {
		t.Fatalf("scope keys remain after cleanup: %d", n)
	}
	for _, id := range fa.ids {
		if rdb.Exists(ctx, redisx.LocKey(id)).Val() != 0 {
			t.Fatalf("loc key for %s remains", id)
		}
	}
	if n := testutil.Count(t, s.pool, `SELECT count(*) FROM actors`); n != 0 {
		t.Fatalf("%d actors remain", n)
	}
}

// A cohort that is still SEEDING (crash between commit and READY) cannot
// authenticate even with a correctly signed token.
func TestSeedingCohortTokensRejected(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: true})
	ctx := context.Background()
	c := eval.BuildCohort(uuid.New(), eval.Request{Riders: 1, Near: geo.Point{Lat: 1, Lng: 1}, RiderCapacity: 1})
	store := &evalStore{s}
	if err := store.create(ctx, c); err != nil {
		t.Fatal(err)
	}
	tok, _, _ := s.tokens.Issue(c.Riders[0].ID, "rider", 1, time.Hour)
	expect(t, s.call(t, "GET", fmt.Sprintf("/api/riders/%s/offers", c.Riders[0].ID), tok, nil), 401, "UNAUTHENTICATED")
	if _, err := s.pool.Exec(ctx, `UPDATE eval_cohorts SET status='READY' WHERE id=$1`, c.ID); err != nil {
		t.Fatal(err)
	}
	exactEmptyOffers(t, s.call(t, "GET", fmt.Sprintf("/api/riders/%s/offers", c.Riders[0].ID), tok, nil))
}

// exactEmptyOffers asserts the literal contract body {"offers":[]}.
func exactEmptyOffers(t *testing.T, r resp) {
	t.Helper()
	if r.status != 200 || strings.TrimSpace(string(r.body)) != `{"offers":[]}` {
		t.Fatalf("want exact {\"offers\":[]}, got %d %s", r.status, r.body)
	}
}

func TestEvalHookDisabledInNormalMode(t *testing.T) {
	s := newStack(t, stackOpts{evalMode: false})
	expect(t, s.call(t, "POST", "/api/eval/actors", "", `{"riders":1,"restaurants":1,"customers":1,"near":{"lat":1,"lng":1},"rider_capacity":1}`), 404, "NOT_FOUND")
	if n := testutil.Count(t, s.pool, `SELECT count(*) FROM actors`); n != 0 {
		t.Fatal("disabled hook must not create actors")
	}
}
