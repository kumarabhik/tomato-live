//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/location"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/presence"
	redisx "tomatolive/internal/infrastructure/redis"
)

// rotate starts a session-aware session for the rider and returns the token.
func (s *stack) rotate(t *testing.T, a actor) (actor, int64) {
	t.Helper()
	r := s.call(t, "POST", "/api/riders/"+a.ID.String()+"/session", a.Token, nil)
	if r.status != 200 {
		t.Fatalf("rotate: %d %s", r.status, r.body)
	}
	var out struct {
		Token string `json:"token"`
		Epoch int64  `json:"session_epoch"`
	}
	_ = json.Unmarshal(r.body, &out)
	return actor{ID: a.ID, Token: out.Token}, out.Epoch
}

func (s *stack) locHash(t *testing.T, id uuid.UUID) map[string]string {
	t.Helper()
	return s.rdb.HGetAll(context.Background(), redisx.LocKey(id)).Val()
}

func seqPing(s *stack, t *testing.T, a actor, p geo.Point, seq int) resp {
	return s.ping(t, a, p, fmt.Sprintf(`,"seq":%d`, seq))
}

// P1-05/P1-07: strict session pings are sequence-fenced inside the atomic
// script; older or duplicate samples are rejected and refresh nothing.
func TestStrictSessionOutOfOrderSequence(t *testing.T) {
	s := newStack(t, stackOpts{})
	r := s.addRider(t, 1)
	sess, epoch := s.rotate(t, r)
	if epoch != 1 {
		t.Fatalf("first epoch %d", epoch)
	}
	expect(t, s.ping(t, sess, east(100), ""), 400, "INVALID_REQUEST") // seq required
	expect(t, seqPing(s, t, sess, east(100), 5), 200, "")
	before := s.locHash(t, r.ID)
	time.Sleep(5 * time.Millisecond)
	for _, seq := range []int{3, 5, 0} {
		expect(t, seqPing(s, t, sess, east(900), seq), 409, "STALE_LOCATION_SAMPLE")
	}
	after := s.locHash(t, r.ID)
	for _, k := range []string{"lat", "lng", "hb_ms", "good_ms", "seq"} {
		if before[k] != after[k] {
			t.Fatalf("stale sample changed %s: %s -> %s", k, before[k], after[k])
		}
	}
	if pos := s.rdb.GeoPos(context.Background(), redisx.GeoKey("default"), r.ID.String()).Val()[0]; pos == nil ||
		geo.HaversineMeters(geo.Point{Lat: pos.Latitude, Lng: pos.Longitude}, east(100)) > 1 {
		t.Fatalf("GEO position moved by a stale sample: %+v", pos)
	}
	expect(t, seqPing(s, t, sess, east(200), 6), 200, "")
	if h := s.locHash(t, r.ID); h["seq"] != "6" || h["epoch"] != "1" {
		t.Fatalf("after seq 6: %v", h)
	}
}

// P1-07: after rotation the previous session token and legacy tokens are
// rejected; the new epoch starts a fresh sequence space.
func TestOldSessionRejectedAfterRotation(t *testing.T) {
	s := newStack(t, stackOpts{})
	r := s.addRider(t, 1)
	expect(t, s.ping(t, r, east(100), ""), 200, "") // legacy works before strict mode
	s1, e1 := s.rotate(t, r)
	expect(t, seqPing(s, t, s1, east(100), 10), 200, "")
	s2, e2 := s.rotate(t, r)
	if e2 != e1+1 {
		t.Fatalf("epochs %d %d", e1, e2)
	}
	expect(t, seqPing(s, t, s1, east(100), 11), 401, "SESSION_SUPERSEDED")
	expect(t, s.ping(t, r, east(100), ""), 401, "SESSION_REQUIRED")
	expect(t, seqPing(s, t, s2, east(100), 1), 200, "") // sequence restarts per epoch
	eq(t, "durable epoch", count(t, s, `SELECT session_epoch::int FROM riders WHERE actor_id=$1`, r.ID), int(e2))
}

// P1-07: the cache is never initialised from a JWT. A token carrying an epoch
// the database never issued (e.g. minted before a DB restore) is rejected
// after a cold hydrate reads the real epoch from PostgreSQL.
func TestNoCacheBootstrapFromJWT(t *testing.T) {
	s := newStack(t, stackOpts{})
	r := s.addRider(t, 1)
	forged, _, err := s.tokens.IssueSession(r.ID, 1, 7, time.Hour) // validly signed, epoch 7 never existed
	if err != nil {
		t.Fatal(err)
	}
	expect(t, seqPing(s, t, actor{ID: r.ID, Token: forged}, east(100), 1), 401, "SESSION_SUPERSEDED")
	if e := s.rdb.HGet(context.Background(), redisx.SessKey(r.ID), "epoch").Val(); e != "0" {
		t.Fatalf("cache must hold the SQL epoch 0, got %q", e)
	}
	// Monotone activation: a lower epoch never overwrites a higher one.
	if got, _ := s.loc.ActivateEpoch(context.Background(), r.ID, 3); got != 3 {
		t.Fatalf("activate 3: %d", got)
	}
	if got, _ := s.loc.ActivateEpoch(context.Background(), r.ID, 1); got != 3 {
		t.Fatalf("activation must be monotone, got %d", got)
	}
}

// P1-07: rotation racing cold hydrations. Afterwards the cache equals the
// durable epoch and only the newest token is accepted.
func TestRotateHydrateInterleaving(t *testing.T) {
	// One subtest per round so each round's stack (and its pool) is closed
	// before the next round starts; five live 20-connection pools plus the
	// shared dev stack exceeded PostgreSQL max_connections (batch 7 gate).
	for round := 0; round < 5; round++ {
		round := round
		t.Run(fmt.Sprintf("round%d", round), func(t *testing.T) {
			s := newStack(t, stackOpts{})
			r := s.addRider(t, 1)
			s1, _ := s.rotate(t, r)
			s.rdb.Del(context.Background(), redisx.SessKey(r.ID)) // cold cache
			codes := make([]int, 20)
			var s2 actor
			var e2 int64
			var rotStatus int
			var rotBody []byte
			var rotErr error
			barrier(21, func(i int) {
				if i == 20 {
					st, b, err := s.raw("POST", "/api/riders/"+r.ID.String()+"/session", r.Token, nil, nil)
					rotStatus, rotBody, rotErr = st, b, err
					if err == nil && st == 200 {
						var out struct {
							Token string `json:"token"`
							Epoch int64  `json:"session_epoch"`
						}
						_ = json.Unmarshal(b, &out)
						s2, e2 = actor{ID: r.ID, Token: out.Token}, out.Epoch
					}
					return
				}
				st, _, _ := s.raw("POST", "/api/riders/"+r.ID.String()+"/location", s1.Token,
					[]byte(fmt.Sprintf(`{"lat":%v,"lng":%v,"seq":%d}`, restLat, restLng+0.001, i+1)), nil)
				codes[i] = st
			})
			if e2 != 2 || s2.Token == "" {
				t.Fatalf("round %d: rotation failed (epoch %d): status %d err %v body %s", round, e2, rotStatus, rotErr, rotBody)
			}
			for i, c := range codes {
				if c != 200 && c != 401 && c != 409 && c != 503 {
					t.Fatalf("round %d ping %d: unexpected %d", round, i, c)
				}
			}
			cached, _ := strconv.Atoi(s.rdb.HGet(context.Background(), redisx.SessKey(r.ID), "epoch").Val())
			eq(t, "cache epoch == durable epoch", cached, count(t, s, `SELECT session_epoch::int FROM riders WHERE actor_id=$1`, r.ID))
			if s.rdb.HExists(context.Background(), redisx.SessKey(r.ID), "pending").Val() {
				t.Fatal("activation marker left behind")
			}
			expect(t, seqPing(s, t, s1, east(10), 1000), 401, "SESSION_SUPERSEDED")
			expect(t, seqPing(s, t, s2, east(10), 1), 200, "")
		})
	}
}

// flushableRedis returns a client on a dedicated Redis DB (15) that this test
// may FLUSHDB without touching other tests' keys.
func flushableRedis(t *testing.T) *redis.Client {
	t.Helper()
	opt, err := redis.ParseURL(os.Getenv("TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	opt.DB = 15
	c := redis.NewClient(opt)
	t.Cleanup(func() { c.FlushDB(context.Background()); _ = c.Close() })
	if err := c.FlushDB(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	return c
}

// P1-06/P1-07: a real Redis FLUSHDB makes every rider UNKNOWN: no new
// location-based offers (dispatch defers, nothing is "offline"-revoked), old
// session tokens stay rejected after the cold hydrate, and fresh pings
// restore dispatch. DB state is unaffected.
func TestRedisFlushAndRecovery(t *testing.T) {
	rdb := flushableRedis(t)
	s := newStack(t, stackOpts{rdb: rdb})
	w := newWorld(t, s)
	r := s.addRider(t, 1)
	s1, _ := s.rotate(t, r)
	s2, _ := s.rotate(t, r)
	expect(t, seqPing(s, t, s2, east(300), 1), 200, "")

	if err := rdb.FlushDB(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	smp, now, err := s.loc.Samples(context.Background(), []uuid.UUID{r.ID})
	if err != nil || smp[r.ID].Known || now == 0 {
		t.Fatalf("after flush the rider must be UNKNOWN: %+v %v", smp[r.ID], err)
	}
	id := s.readyOrder(t, w)
	s.drainJobs(t)
	eq(t, "no offer while presence is unknown", count(t, s, `SELECT count(*) FROM offers WHERE order_id=$1`, id), 0)
	eq(t, "job kept for retry (not dead)", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER' AND state='QUEUED'`, id), 1)

	// Old token after flush: hydrate from SQL (epoch 2), never from the JWT.
	expect(t, seqPing(s, t, s1, east(300), 99), 401, "SESSION_SUPERSEDED")
	expect(t, s.ping(t, r, east(300), ""), 401, "SESSION_REQUIRED")
	// Batch 5 fix: the newest session's sequence state was lost with the
	// flush, so a previously accepted (replayed) sequence must NOT become
	// valid again. Strict pings fail closed until a server-issued rotation.
	expect(t, seqPing(s, t, s2, east(300), 1), 401, "SESSION_RECOVERY_REQUIRED")
	expect(t, seqPing(s, t, s2, east(300), 2), 401, "SESSION_RECOVERY_REQUIRED")
	if h := s.locHash(t, r.ID); h["hb_ms"] != "" {
		t.Fatalf("a recovery-required ping must refresh nothing: %v", h)
	}
	s3, e3 := s.rotate(t, r)
	if e3 != 3 {
		t.Fatalf("recovery rotation epoch: %d", e3)
	}
	expect(t, seqPing(s, t, s2, east(300), 5), 401, "SESSION_SUPERSEDED")
	expect(t, seqPing(s, t, s3, east(300), 1), 200, "")
	expect(t, seqPing(s, t, s3, east(300), 1), 409, "STALE_LOCATION_SAMPLE")
	if _, err := s.pool.Exec(context.Background(), `UPDATE dispatch_jobs SET run_at=clock_timestamp() WHERE order_id=$1 AND state='QUEUED'`, id); err != nil {
		t.Fatal(err)
	}
	s.drainJobs(t)
	if o := offersOf(t, s, id); len(o) != 1 || o[0].RiderID != r.ID {
		t.Fatalf("dispatch after recovery: %+v", o)
	}
	assertP1Invariants(t, s)
}

// P1-05/P1-06: repeated identical valid coordinates keep the rider ONLINE and
// refresh both heartbeat and good-position timestamps; steady-state pings
// write nothing to PostgreSQL.
func TestStationaryPingsKeepOnlineWithoutSQLWrites(t *testing.T) {
	s := newStack(t, stackOpts{})
	r := s.addRider(t, 1)
	ctx := context.Background()
	s.mustPing(t, r, east(250)) // warm the epoch cache (cold hydrate is a read)
	writes := func() int64 {
		time.Sleep(1200 * time.Millisecond) // let other backends flush their stats
		var n int64
		if _, err := s.pool.Exec(ctx, `SELECT pg_stat_clear_snapshot()`); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT coalesce(sum(n_tup_ins + n_tup_upd + n_tup_del), 0)::bigint FROM pg_stat_user_tables`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := writes()
	var lastHB, lastGood int64
	for i := 0; i < 25; i++ {
		s.mustPing(t, r, east(250))
		h := s.locHash(t, r.ID)
		hb, _ := strconv.ParseInt(h["hb_ms"], 10, 64)
		good, _ := strconv.ParseInt(h["good_ms"], 10, 64)
		if hb < lastHB || good < lastGood || hb != good {
			t.Fatalf("ping %d: timestamps regressed or split: hb %d good %d (prev %d %d)", i, hb, good, lastHB, lastGood)
		}
		lastHB, lastGood = hb, good
		time.Sleep(2 * time.Millisecond)
	}
	after := writes()
	if after != before {
		t.Fatalf("location pings wrote to PostgreSQL: %d row changes", after-before)
	}
	// Positive control: the detector does see a real write.
	if _, err := s.pool.Exec(ctx, `UPDATE riders SET route_version = route_version WHERE actor_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	if control := writes(); control != after+1 {
		t.Fatalf("write detector is blind: %d -> %d", after, control)
	}
	smp, now, _ := s.loc.Samples(ctx, []uuid.UUID{r.ID})
	if smp[r.ID].HeartbeatMS <= 0 || now-smp[r.ID].HeartbeatMS > 5000 || !smp[r.ID].RealPing {
		t.Fatalf("sample: %+v now %d", smp[r.ID], now)
	}
}

// A poor fix is a heartbeat only: presence refreshes, position and the good
// timestamp do not.
func TestPoorAccuracyIsHeartbeatOnly(t *testing.T) {
	s := newStack(t, stackOpts{})
	r := s.addRider(t, 1)
	s.mustPing(t, r, east(250))
	before := s.locHash(t, r.ID)
	time.Sleep(5 * time.Millisecond)
	resp := s.ping(t, r, east(5000), `,"accuracy":250`)
	if resp.status != 200 || !strings.Contains(string(resp.body), `"position_quality":"poor"`) {
		t.Fatalf("poor ping: %d %s", resp.status, resp.body)
	}
	after := s.locHash(t, r.ID)
	if after["lat"] != before["lat"] || after["lng"] != before["lng"] || after["good_ms"] != before["good_ms"] {
		t.Fatalf("poor fix moved the trusted position: %v -> %v", before, after)
	}
	if after["hb_ms"] == before["hb_ms"] {
		t.Fatal("poor fix must refresh the heartbeat")
	}
	pos := s.rdb.GeoPos(context.Background(), redisx.GeoKey("default"), r.ID.String()).Val()[0]
	if geo.HaversineMeters(geo.Point{Lat: pos.Latitude, Lng: pos.Longitude}, east(250)) > 1 {
		t.Fatal("GEO index moved by a poor fix")
	}
}

// P1-06: the sweeper removes known-stale riders from GEO (compare-and-remove)
// but keeps presence and the latest sample, so known-offline evidence
// outlives the 600s revoke grace; fresh riders are untouched.
func TestSweeperRemovesStaleKeepsEvidence(t *testing.T) {
	rdb := flushableRedis(t) // isolated keyspace so the sweep scope is ours
	s := newStack(t, stackOpts{rdb: rdb})
	stale, fresh := s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, stale, east(100))
	s.mustPing(t, fresh, east(200))
	s.setSample(t, stale.ID, "default", 700*time.Second, 700*time.Second)
	res, err := s.loc.Sweep(context.Background(), 1000)
	if err != nil || res.GeoRemoved != 1 {
		t.Fatalf("sweep: %+v %v", res, err)
	}
	ctx := context.Background()
	if p := rdb.GeoPos(ctx, redisx.GeoKey("default"), stale.ID.String()).Val()[0]; p != nil {
		t.Fatal("stale rider still in GEO")
	}
	if p := rdb.GeoPos(ctx, redisx.GeoKey(location.GlobalScope), stale.ID.String()).Val()[0]; p != nil {
		t.Fatal("stale rider still in global GEO")
	}
	if p := rdb.GeoPos(ctx, redisx.GeoKey("default"), fresh.ID.String()).Val()[0]; p == nil {
		t.Fatal("fresh rider removed")
	}
	smp, now, _ := s.loc.Samples(ctx, []uuid.UUID{stale.ID})
	if d, ok := presence.KnownOfflineFor(smp[stale.ID], now); !ok || d < 600*time.Second {
		t.Fatalf("known-offline evidence must be retained beyond the grace: %v %v", d, ok)
	}
	if rdb.ZScore(ctx, redisx.PresenceKey("default"), stale.ID.String()).Err() != nil {
		t.Fatal("presence entry dropped")
	}
	// Batch 6: sweeping again while the rider is still stale removes
	// nothing and must report 0 (the count is of actual GEO removals).
	if res, _ := s.loc.Sweep(ctx, 1000); res.GeoRemoved != 0 {
		t.Fatalf("re-sweep of an already-removed rider must count 0: %+v", res)
	}
	// A fresh ping re-adds the rider; a second sweep keeps it.
	s.mustPing(t, stale, east(100))
	if res, _ := s.loc.Sweep(ctx, 1000); res.GeoRemoved != 0 {
		t.Fatalf("fresh rider swept: %+v", res)
	}
}

// Batch 6: retained known-offline evidence cannot starve the sweep. With
// more stale riders than the batch size, one pass removes all of them from
// GEO and reports exactly that many; the next pass reports 0.
func TestSweeperCountsActualRemovalsBeyondBatch(t *testing.T) {
	rdb := flushableRedis(t)
	s := newStack(t, stackOpts{rdb: rdb})
	ctx := context.Background()
	const n = 7
	for i := 0; i < n; i++ {
		r := s.addRider(t, 1)
		s.mustPing(t, r, east(float64(100+10*i)))
		s.setSample(t, r.ID, "default", 700*time.Second, 700*time.Second)
	}
	fresh := s.addRider(t, 1)
	s.mustPing(t, fresh, east(50))
	res, err := s.loc.Sweep(ctx, 2) // batch smaller than the stale population
	if err != nil || res.GeoRemoved != n {
		t.Fatalf("one pass must remove all %d stale riders: %+v %v", n, res, err)
	}
	if res, _ := s.loc.Sweep(ctx, 2); res.GeoRemoved != 0 {
		t.Fatalf("second pass must count 0: %+v", res)
	}
	if c := rdb.ZCard(ctx, redisx.GeoKey("default")).Val(); c != 1 {
		t.Fatalf("only the fresh rider stays indexed, got %d", c)
	}
	if c := rdb.ZCard(ctx, redisx.PresenceKey("default")).Val(); c != n+1 {
		t.Fatalf("presence evidence retained for all riders, got %d", c)
	}
}

// Redis unavailable: pings fail closed with 503 (never pretend persistence).
func TestLocationRedisDown(t *testing.T) {
	dead, err := redisx.New("redis://127.0.0.1:1/0")
	if err != nil {
		t.Fatal(err)
	}
	s := newStack(t, stackOpts{rdb: dead})
	r := s.addRider(t, 1)
	expect(t, s.ping(t, r, east(10), ""), 503, "LOCATION_UNAVAILABLE")
}

// Batch 5: sequence state survives everything except its own loss. (1) The
// loc hash expiring or being evicted does not reopen replays, because the
// last accepted seq lives with the epoch. (2) An interrupted rotation (only
// the pending marker set) re-hydrates without discarding sequence state.
// (3) Legacy riders (epoch 0) keep working after a flush with no recovery.
func TestSessionSequenceStateNotResurrected(t *testing.T) {
	rdb := flushableRedis(t)
	s := newStack(t, stackOpts{rdb: rdb})
	ctx := context.Background()
	r := s.addRider(t, 1)
	sess, _ := s.rotate(t, r)
	expect(t, seqPing(s, t, sess, east(300), 7), 200, "")

	if err := rdb.Del(ctx, redisx.LocKey(r.ID)).Err(); err != nil {
		t.Fatal(err)
	}
	expect(t, seqPing(s, t, sess, east(300), 7), 409, "STALE_LOCATION_SAMPLE")
	expect(t, seqPing(s, t, sess, east(300), 3), 409, "STALE_LOCATION_SAMPLE")

	if err := s.loc.MarkSessionPending(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	expect(t, seqPing(s, t, sess, east(300), 7), 409, "STALE_LOCATION_SAMPLE")
	expect(t, seqPing(s, t, sess, east(300), 8), 200, "")

	legacy := s.addRider(t, 1)
	expect(t, s.ping(t, legacy, east(400), ""), 200, "")
	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	expect(t, s.ping(t, legacy, east(400), ""), 200, "")
	expect(t, s.ping(t, legacy, east(400), ""), 200, "")
	if h := rdb.HGetAll(ctx, redisx.SessKey(legacy.ID)).Val(); h["recover"] != "" || h["epoch"] != "0" {
		t.Fatalf("legacy rider must not need recovery: %v", h)
	}
	expect(t, seqPing(s, t, sess, east(300), 9), 401, "SESSION_RECOVERY_REQUIRED")
}

// Batch 5: behaviour under database lock contention. Warm pings never touch
// PostgreSQL, so business row locks cannot delay them. A cold-cache ping
// needs the per-rider coordination lock to hydrate; if that lock is held past
// its bounded wait (2 s) the ping fails closed with a retryable 503 and
// records nothing, then succeeds once the lock is free.
func TestColdHydrateUnderLockContentionFailsClosed(t *testing.T) {
	s := newStack(t, stackOpts{})
	ctx := context.Background()
	r := s.addRider(t, 1)
	expect(t, s.ping(t, r, east(300), ""), 200, "") // warm
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	key := "tomato.rider_session:" + r.ID.String()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, key); err != nil {
		t.Fatal(err)
	}
	expect(t, s.ping(t, r, east(300), ""), 200, "") // warm cache: no lock needed
	if err := s.rdb.Del(ctx, redisx.SessKey(r.ID), redisx.LocKey(r.ID)).Err(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	expect(t, s.ping(t, r, east(300), ""), 503, "LOCATION_UNAVAILABLE")
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("contended hydrate must be bounded, took %s", d)
	}
	if h := s.locHash(t, r.ID); len(h) != 0 {
		t.Fatalf("a failed-closed ping must record nothing: %v", h)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, key); err != nil {
		t.Fatal(err)
	}
	expect(t, s.ping(t, r, east(300), ""), 200, "")
}
