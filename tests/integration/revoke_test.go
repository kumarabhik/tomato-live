//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/application/dispatch"
	redisx "tomatolive/internal/infrastructure/redis"
)

// testGrace shortens the 600 s pre-pickup offline grace IN-PROCESS only
// (RevokeOffline takes it as an argument; the worker uses the configured
// OFFLINE_REVOKE_GRACE_SECONDS, default 600). Known offline still means a
// heartbeat >= 60 s old: that part is never shortened.
const testGrace = time.Second

// assignedFor gives rider r an accepted assignment and returns (order, offer,
// claim).
func (s *stack) assignedFor(t *testing.T, w world, r actor) (uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	id, off := s.offerFor(t, w, r, east(200))
	res := s.accept(t, r, off)
	if res.status != 200 {
		t.Fatalf("accept: %d %s", res.status, res.body)
	}
	return id, off, assignmentOf(t, res).AssignmentID
}

// waitAssignedAge waits (bounded) until the claim's DB assignment age >= d.
func waitAssignedAge(t *testing.T, s *stack, claim uuid.UUID, d time.Duration) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if count(t, s, `SELECT count(*) FROM slot_claims WHERE id=$1 AND assigned_at <= clock_timestamp() - make_interval(secs => $2)`, claim, d.Seconds()) == 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("assignment never aged")
}

// P1-15: a READY assignment whose rider is known offline (heartbeat >= 60 s)
// beyond the grace is revoked exactly: claim OFFLINE_REVOKED with wake,
// stops removed, generation advanced with a new job, one public event. The
// accept replay is then 409 ASSIGNMENT_ENDED, the rider can no longer act on
// the order, and the order is never re-offered to that rider even when it is
// the nearest fresh rider again.
func TestOfflineRevokeBeforePickup(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	a, b := s.addRider(t, 1), s.addRider(t, 1)
	id, off, claim := s.assignedFor(t, w, a)
	_, _, v, _ := orderState(t, s, id)
	waitAssignedAge(t, s, claim, testGrace)
	s.setSample(t, a.ID, "default", 61*time.Second, 61*time.Second) // known offline 61 s

	n, err := s.dispatch.RevokeOffline(context.Background(), testGrace, 100)
	if err != nil || n != 1 {
		t.Fatalf("revoke: n=%d err=%v", n, err)
	}
	eq(t, "claim released OFFLINE_REVOKED", count(t, s, `SELECT count(*) FROM slot_claims WHERE id=$1 AND release_reason='OFFLINE_REVOKED'`, claim), 1)
	eq(t, "wake event", count(t, s, `SELECT count(*) FROM wake_events WHERE claim_id=$1 AND release_reason='OFFLINE_REVOKED'`, claim), 1)
	eq(t, "stops ended REVOKED", count(t, s, `SELECT count(*) FROM route_stops WHERE claim_id=$1 AND NOT active AND end_reason='REVOKED'`, claim), 2)
	eq(t, "order still READY on generation 2", count(t, s, `SELECT count(*) FROM orders WHERE id=$1 AND status='READY' AND dispatch_generation=2`, id), 1)
	eq(t, "dispatch job for generation 2", count(t, s, `SELECT count(*) FROM dispatch_jobs WHERE order_id=$1 AND type='DISPATCH_ORDER' AND expected_generation=2`, id), 1)
	if _, _, v2, _ := orderState(t, s, id); v2 != v+1 {
		t.Fatalf("revocation is one public change: %d -> %d", v, v2)
	}
	eq(t, "offer history immutable", count(t, s, `SELECT count(*) FROM offers WHERE id=$1 AND state='ACCEPTED'`, off), 1)
	expect(t, s.accept(t, a, off), 409, "ASSIGNMENT_ENDED")
	expect(t, s.statusBody(t, a, id, `{"status":"PICKED_UP"}`), 404, "NOT_FOUND")
	if g := s.call(t, "GET", "/api/orders/"+id.String(), w.Customer.Token, nil); assignmentOf(t, g) != nil {
		t.Fatalf("revoked assignment still shown: %s", g.body)
	}
	// A second scan is a no-op.
	if n, err := s.dispatch.RevokeOffline(context.Background(), testGrace, 100); err != nil || n != 0 {
		t.Fatalf("second scan: %d %v", n, err)
	}

	// A comes back nearer than B; the order still goes to B, never to A.
	s.mustPing(t, a, east(50))
	s.mustPing(t, b, east(900))
	s.drainJobs(t)
	offs := offersOf(t, s, id)
	if len(offs) != 2 || offs[1].RiderID != b.ID || offs[1].Generation != 2 {
		t.Fatalf("redispatch must skip the revoked rider: %+v", offs)
	}
	assertP1Invariants(t, s)
}

// P1-15 negative cases: no revocation when presence is UNKNOWN (missing
// Redis data), when the rider is fresh, when the grace has not passed, after
// pickup, or when Redis is unreachable.
func TestOfflineRevokeNeverWithoutKnownStaleEvidence(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	ctx := context.Background()
	unknown, fresh, picked := s.addRider(t, 1), s.addRider(t, 1), s.addRider(t, 1)
	_, _, cUnknown := s.assignedFor(t, w, unknown)
	_, _, cFresh := s.assignedFor(t, w, fresh)
	idPicked, _, cPicked := s.assignedFor(t, w, picked)
	if r := s.statusBody(t, picked, idPicked, `{"status":"PICKED_UP"}`); r.status != 200 {
		t.Fatalf("pickup: %d %s", r.status, r.body)
	}
	for _, c := range []uuid.UUID{cUnknown, cFresh, cPicked} {
		waitAssignedAge(t, s, c, testGrace)
	}
	// UNKNOWN: the Redis record is gone (flush/eviction/outage aftermath).
	s.rdb.Del(ctx, redisx.LocKey(unknown.ID))
	s.rdb.ZRem(ctx, redisx.PresenceKey("default"), unknown.ID.String())
	// Fresh rider: heartbeat now.
	s.mustPing(t, fresh, east(200))
	// Picked-up rider: known offline for 10 minutes, but custody has passed.
	s.setSample(t, picked.ID, "default", 11*time.Minute, 11*time.Minute)

	if n, err := s.dispatch.RevokeOffline(ctx, testGrace, 100); err != nil || n != 0 {
		t.Fatalf("revoked without known stale pre-pickup evidence: n=%d err=%v", n, err)
	}
	// Grace not yet passed: known offline, but assigned < 600 s ago.
	s.setSample(t, fresh.ID, "default", 61*time.Second, 61*time.Second)
	if n, err := s.dispatch.RevokeOffline(ctx, 600*time.Second, 100); err != nil || n != 0 {
		t.Fatalf("revoked inside the 600 s grace: n=%d err=%v", n, err)
	}
	// Redis unreachable: an error, nothing revoked.
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = dead.Close() })
	down := &dispatch.Service{Store: s.dstore, Locator: &redisx.Location{Client: dead}}
	if n, err := down.RevokeOffline(ctx, testGrace, 100); err == nil || n != 0 {
		t.Fatalf("Redis down must revoke nothing and report: n=%d err=%v", n, err)
	}
	eq(t, "all three still ASSIGNED", count(t, s, `SELECT count(*) FROM slot_claims WHERE id = ANY($1) AND state='ASSIGNED'`,
		[]uuid.UUID{cUnknown, cFresh, cPicked}), 3)
	// Even a direct revoke of the picked-up claim is refused under locks.
	if ok, err := s.dstore.Revoke(ctx, cPicked); err != nil || ok {
		t.Fatalf("revoke after pickup: ok=%v err=%v", ok, err)
	}
	assertP1Invariants(t, s)
}
