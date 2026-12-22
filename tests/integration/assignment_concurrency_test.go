//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// rawStatus is a goroutine-safe HTTP call returning the status and error code.
func (s *stack) rawStatus(method, path, token, body string) (int, string) {
	st, b, err := s.raw(method, path, token, []byte(body), nil)
	if err != nil {
		return -1, err.Error()
	}
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	return st, e.Error.Code
}

func acceptPath(r actor, offer uuid.UUID) string {
	return "/api/riders/" + r.ID.String() + "/offers/" + offer.String() + "/accept"
}

// P1-14: 100 concurrent accepts of the same offer by its rider: exactly one
// assignment, one public event, one stop pair, one route_version bump; every
// caller gets 200 (the first commits, the rest are replays).
func TestConcurrentAcceptsSameOffer(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 1)
	id, off := s.offerFor(t, w, r, east(200))
	rv := routeVersion(t, s, r.ID)
	var ok, other atomic.Int32
	barrier(100, func(int) {
		if st, _ := s.rawStatus("POST", acceptPath(r, off), r.Token, ""); st == 200 {
			ok.Add(1)
		} else {
			other.Add(1)
		}
	})
	if ok.Load() != 100 {
		t.Fatalf("accepts: %d ok, %d other", ok.Load(), other.Load())
	}
	eq(t, "one ASSIGNED claim", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND state='ASSIGNED'`, id), 1)
	eq(t, "one public assignment event", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='assignment_confirmed'`, id), 1)
	eq(t, "one stop pair", count(t, s, `SELECT count(*) FROM route_stops WHERE order_id=$1`, id), 2)
	eq(t, "route_version bumped once", routeVersion(t, s, r.ID), rv+1)
	assertP1Invariants(t, s)
}

// P1-14: accept vs the expiry worker at the deadline boundary, repeated with
// the race straddling expires_at. Each offer ends in exactly one consistent
// outcome: accepted (claim ASSIGNED, no expiry effects) or expired (claim
// released EXPIRED, generation advanced exactly once, accept 409).
func TestAcceptVersusExpiryAtDeadline(t *testing.T) {
	const ttl = 400 * time.Millisecond
	s := newStack(t, stackOpts{offerTTL: ttl})
	w := newWorld(t, s)
	r := s.addRider(t, 10)
	ctx := context.Background()
	accepted, expired := 0, 0
	for i := 0; i < 10; i++ {
		id, off := s.offerFor(t, w, r, east(200))
		var remainMS float64
		if err := s.pool.QueryRow(ctx, `SELECT extract(epoch FROM expires_at - clock_timestamp()) * 1000 FROM offers WHERE id=$1`, off).Scan(&remainMS); err != nil {
			t.Fatal(err)
		}
		// Straddle the deadline: start from 60 ms before to 10 ms after it
		// (an HTTP accept itself takes several ms, so both outcomes occur).
		time.Sleep(time.Duration(remainMS)*time.Millisecond + time.Duration(-60+7*i)*time.Millisecond)
		var st int
		var code string
		barrier(2, func(k int) {
			if k == 0 {
				st, code = s.rawStatus("POST", acceptPath(r, off), r.Token, "")
			} else {
				_, _ = s.dstore.Expire(ctx, off)
			}
		})
		// Let a NotDue expiry retry (as the deferred job would) after the deadline.
		waitUntilDBPast(t, s, off)
		if _, err := s.dstore.Expire(ctx, off); err != nil {
			t.Fatal(err)
		}
		state := ""
		if err := s.pool.QueryRow(ctx, `SELECT state FROM offers WHERE id=$1`, off).Scan(&state); err != nil {
			t.Fatal(err)
		}
		switch {
		case st == 200 && state == "ACCEPTED":
			accepted++
			eq(t, "accepted: claim ASSIGNED", count(t, s, `SELECT count(*) FROM slot_claims WHERE offer_id=$1 AND state='ASSIGNED'`, off), 1)
			eq(t, "accepted: generation unchanged", count(t, s, `SELECT count(*) FROM orders WHERE id=$1 AND dispatch_generation=1`, id), 1)
		case st == 409 && code == "OFFER_EXPIRED" && state == "EXPIRED":
			expired++
			eq(t, "expired: claim released EXPIRED", count(t, s, `SELECT count(*) FROM slot_claims WHERE offer_id=$1 AND release_reason='EXPIRED'`, off), 1)
			eq(t, "expired: generation advanced once", count(t, s, `SELECT count(*) FROM orders WHERE id=$1 AND dispatch_generation=2`, id), 1)
		default:
			t.Fatalf("offer %d inconsistent: accept=%d %s, offer state=%s", i, st, code, state)
		}
	}
	t.Logf("boundary races: %d accepted, %d expired", accepted, expired)
	assertP1Invariants(t, s, "D04")
}

// P1-14 / design §7.4: an accept whose HTTP request starts before the
// deadline but acquires the locks after it is expired (DB clock read after
// locks), and the expiry it performs commits.
func TestAcceptAcquiringLocksAfterDeadlineIsExpired(t *testing.T) {
	s := newStack(t, stackOpts{offerTTL: 800 * time.Millisecond})
	w := newWorld(t, s)
	r := s.addRider(t, 1)
	id, off := s.offerFor(t, w, r, east(200))
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM orders WHERE id=$1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan [2]any, 1)
	go func() {
		st, code := s.rawStatus("POST", acceptPath(r, off), r.Token, "")
		done <- [2]any{st, code}
	}()
	waitUntilDBPast(t, s, off) // the accept is blocked on the order lock meanwhile
	select {
	case <-done:
		t.Fatal("accept did not wait for the order lock")
	default:
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	res := <-done
	if res[0] != 409 || res[1] != "OFFER_EXPIRED" {
		t.Fatalf("late-locked accept: %v", res)
	}
	eq(t, "expired and released", count(t, s, `SELECT count(*) FROM slot_claims c JOIN offers o ON o.id=c.offer_id
		WHERE o.id=$1 AND o.state='EXPIRED' AND c.release_reason='EXPIRED'`, off), 1)
	assertP1Invariants(t, s, "D04")
}

// P1-14: an old expired offer and the new offer accepted concurrently: the
// old one is 409 and the new assignment is unaffected.
func TestConcurrentOldAndNewOfferAccepts(t *testing.T) {
	s := newStack(t, stackOpts{offerTTL: 700 * time.Millisecond})
	w := newWorld(t, s)
	a, b := s.addRider(t, 1), s.addRider(t, 1)
	s.mustPing(t, b, east(600))
	id, old := s.offerFor(t, w, a, east(200))
	waitUntilDBPast(t, s, old)
	s.mustPing(t, a, east(200))
	s.mustPing(t, b, east(600))
	s.drainJobs(t)
	offs := offersOf(t, s, id)
	if len(offs) != 2 || offs[1].RiderID != b.ID {
		t.Fatalf("new offer: %+v", offs)
	}
	var stOld, stNew int
	var codeOld string
	barrier(2, func(k int) {
		if k == 0 {
			stOld, codeOld = s.rawStatus("POST", acceptPath(a, old), a.Token, "")
		} else {
			stNew, _ = s.rawStatus("POST", acceptPath(b, offs[1].ID), b.Token, "")
		}
	})
	if stOld != 409 || codeOld != "OFFER_EXPIRED" || stNew != 200 {
		t.Fatalf("old=%d %s new=%d", stOld, codeOld, stNew)
	}
	eq(t, "the new offer is the assignment", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND state='ASSIGNED' AND offer_id=$2`, id, offs[1].ID), 1)
	assertP1Invariants(t, s, "D04")
}

// P1-14: cancellation vs accept, repeated. The order lock serializes them:
// either the accept wins and the cancel then ends the assignment, or the
// cancel wins and the accept is 409 ASSIGNMENT_ENDED. Never a live claim or
// active stop on the cancelled order.
func TestCancelVersusAccept(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 10)
	ctx := context.Background()
	acceptFirst := 0
	for i := 0; i < 10; i++ {
		id, off := s.offerFor(t, w, r, east(200))
		var stA, stC int
		var codeA string
		barrier(2, func(k int) {
			if k == 0 {
				stA, codeA = s.rawStatus("POST", acceptPath(r, off), r.Token, "")
			} else {
				stC, _ = s.rawStatus("POST", "/api/orders/"+id.String()+"/status", w.Restaurant.Token, `{"status":"CANCELLED"}`)
			}
		})
		if stC != 200 {
			t.Fatalf("cancel must always succeed before pickup: %d", stC)
		}
		var offerState string
		if err := s.pool.QueryRow(ctx, `SELECT state FROM offers WHERE id=$1`, off).Scan(&offerState); err != nil {
			t.Fatal(err)
		}
		switch {
		case stA == 200 && offerState == "ACCEPTED":
			acceptFirst++
		case stA == 409 && codeA == "ASSIGNMENT_ENDED" && offerState == "CANCELLED":
		default:
			t.Fatalf("round %d: accept=%d %s offer=%s", i, stA, codeA, offerState)
		}
		eq(t, "claim released CANCELLED", count(t, s, `SELECT count(*) FROM slot_claims WHERE order_id=$1 AND release_reason='CANCELLED'`, id), 1)
		eq(t, "no active stops", count(t, s, `SELECT count(*) FROM route_stops WHERE order_id=$1 AND active`, id), 0)
	}
	t.Logf("cancel vs accept: accept first in %d/10", acceptFirst)
	assertP1Invariants(t, s)
}

// P1-14/P1-15: pickup vs pre-pickup revocation on the same assignment,
// repeated. Exactly one legal winner: pickup (revoke is a no-op) or revoke
// (pickup is 404 for the former rider). Never both.
func TestPickupVersusRevoke(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 10)
	ctx := context.Background()
	type asg struct{ id, claim uuid.UUID }
	var all []asg
	for i := 0; i < 10; i++ {
		id, _, claim := s.assignedFor(t, w, r)
		all = append(all, asg{id, claim})
	}
	pickups := 0
	for i, a := range all {
		var stP int
		var revoked bool
		var rerr error
		barrier(2, func(k int) {
			if k == 0 {
				stP, _ = s.rawStatus("POST", "/api/orders/"+a.id.String()+"/status", r.Token, `{"status":"PICKED_UP"}`)
			} else {
				revoked, rerr = s.dstore.Revoke(ctx, a.claim)
			}
		})
		if rerr != nil {
			t.Fatal(rerr)
		}
		status, _, _, _ := orderState(t, s, a.id)
		switch {
		case stP == 200 && !revoked && status == "PICKED_UP":
			pickups++
			eq(t, "pickup: claim still ASSIGNED", count(t, s, `SELECT count(*) FROM slot_claims WHERE id=$1 AND state='ASSIGNED'`, a.claim), 1)
		case stP == 404 && revoked && status == "READY":
			eq(t, "revoke: claim OFFLINE_REVOKED", count(t, s, `SELECT count(*) FROM slot_claims WHERE id=$1 AND release_reason='OFFLINE_REVOKED'`, a.claim), 1)
		default:
			t.Fatalf("round %d: pickup=%d revoked=%v status=%s", i, stP, revoked, status)
		}
	}
	t.Logf("pickup vs revoke: pickup won %d/10", pickups)
	assertP1Invariants(t, s)
}

// P1-14: cancellation vs pickup, repeated: cancel wins (pickup then 404) or
// pickup wins (cancel then 409 CANCEL_AFTER_PICKUP).
func TestCancelVersusPickup(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 10)
	for i := 0; i < 10; i++ {
		id, _, _ := s.assignedFor(t, w, r)
		var stP, stC int
		var codeC string
		barrier(2, func(k int) {
			if k == 0 {
				stP, _ = s.rawStatus("POST", "/api/orders/"+id.String()+"/status", r.Token, `{"status":"PICKED_UP"}`)
			} else {
				stC, codeC = s.rawStatus("POST", "/api/orders/"+id.String()+"/status", w.Restaurant.Token, `{"status":"CANCELLED"}`)
			}
		})
		status, _, _, _ := orderState(t, s, id)
		ok := (stC == 200 && stP == 404 && status == "CANCELLED") ||
			(stP == 200 && stC == 409 && codeC == "CANCEL_AFTER_PICKUP" && status == "PICKED_UP")
		if !ok {
			t.Fatalf("round %d: pickup=%d cancel=%d %s status=%s", i, stP, stC, codeC, status)
		}
	}
	assertP1Invariants(t, s)
}

// P1-14: 20 concurrent DELIVERED requests by the rider: all 200, the exact
// claim is released once, one delivery event, one wake event.
func TestConcurrentDuplicateDelivery(t *testing.T) {
	s := newStack(t, stackOpts{})
	w := newWorld(t, s)
	r := s.addRider(t, 1)
	id, _, claim := s.assignedFor(t, w, r)
	if res := s.statusBody(t, r, id, `{"status":"PICKED_UP"}`); res.status != 200 {
		t.Fatalf("pickup: %d %s", res.status, res.body)
	}
	var ok atomic.Int32
	barrier(20, func(int) {
		if st, _ := s.rawStatus("POST", "/api/orders/"+id.String()+"/status", r.Token, `{"status":"DELIVERED"}`); st == 200 {
			ok.Add(1)
		}
	})
	eq(t, "all deliveries 200", int(ok.Load()), 20)
	eq(t, "claim released DELIVERED once", count(t, s, `SELECT count(*) FROM slot_claims WHERE id=$1 AND release_reason='DELIVERED'`, claim), 1)
	eq(t, "one delivery event", count(t, s, `SELECT count(*) FROM order_events WHERE order_id=$1 AND type='status_delivered'`, id), 1)
	eq(t, "one wake event", count(t, s, `SELECT count(*) FROM wake_events WHERE claim_id=$1`, claim), 1)
	assertP1Invariants(t, s)
}
