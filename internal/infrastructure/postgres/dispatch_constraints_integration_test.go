//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"tomatolive/internal/infrastructure/postgres"
)

// P1-01: the dispatch schema's partial unique indexes, composite FKs and
// CHECKs, demonstrated with direct conflicting inserts (no application code).

func constraintName(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.ConstraintName
	}
	return ""
}

func wantConstraint(t *testing.T, err error, code, name, what string) {
	t.Helper()
	if got := postgres.SQLState(err); got != code || constraintName(err) != name {
		t.Fatalf("%s: want %s on %s, got %q on %q (%v)", what, code, name, got, constraintName(err), err)
	}
}

const offerIns = `INSERT INTO offers(id, order_id, rider_id, slot_no, generation, attempt_no, state, created_at, expires_at, ended_at)
	VALUES ($1,$2,$3,$4,1,$5,$6, now(), now() + interval '30 seconds', CASE WHEN $6 IN ('EXPIRED','DECLINED','CANCELLED') THEN now() END)`

const claimIns = `INSERT INTO slot_claims(id, order_id, rider_id, slot_no, offer_id, state, reserved_at) VALUES ($1,$2,$3,$4,$5,$6, now())`

func TestDispatchSchemaUniqueLiveClaimsAndOffers(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o1, o2 := f.order(t), f.order(t)

	off1 := uuid.New()
	exec(t, f.pool, offerIns, off1, o1, f.rider, 1, 1, "PENDING")
	_, err := f.pool.Exec(ctx, offerIns, uuid.New(), o1, f.rider, 2, 2, "PENDING")
	wantConstraint(t, err, "23505", "uq_pending_order_offer", "second PENDING offer for one order")
	_, err = f.pool.Exec(ctx, offerIns, uuid.New(), o1, f.rider, 2, 1, "EXPIRED")
	wantConstraint(t, err, "23505", "offers_order_id_attempt_no_key", "duplicate attempt number")

	exec(t, f.pool, claimIns, uuid.New(), o1, f.rider, 1, off1, "RESERVED")
	_, err = f.pool.Exec(ctx, claimIns, uuid.New(), o1, f.rider, 1, off1, "RESERVED")
	if postgres.SQLState(err) != "23505" {
		t.Fatalf("second claim for one offer must be rejected: %v", err)
	}

	// A second live claim for the same order (via an ended offer on slot 2).
	off2 := uuid.New()
	exec(t, f.pool, offerIns, off2, o1, f.rider, 2, 2, "EXPIRED")
	_, err = f.pool.Exec(ctx, claimIns, uuid.New(), o1, f.rider, 2, off2, "RESERVED")
	wantConstraint(t, err, "23505", "uq_live_order_claim", "second live claim for one order")

	// Another order's live claim on the same physical slot.
	off3 := uuid.New()
	exec(t, f.pool, offerIns, off3, o2, f.rider, 1, 1, "PENDING")
	_, err = f.pool.Exec(ctx, claimIns, uuid.New(), o2, f.rider, 1, off3, "RESERVED")
	wantConstraint(t, err, "23505", "uq_live_slot_claim", "second live claim on one slot")

	// Once released, the slot is reusable and history is kept.
	exec(t, f.pool, `UPDATE slot_claims SET state='RELEASED', released_at=now(), release_reason='EXPIRED' WHERE offer_id=$1`, off1)
	exec(t, f.pool, `UPDATE offers SET state='EXPIRED', ended_at=now() WHERE id=$1`, off1)
	exec(t, f.pool, claimIns, uuid.New(), o2, f.rider, 1, off3, "RESERVED")
	if n := countRows(t, f, `SELECT count(*) FROM slot_claims WHERE rider_id=$1 AND slot_no=1`, f.rider); n != 2 {
		t.Fatalf("history rows %d", n)
	}
}

func countRows(t *testing.T, f *fixture, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDispatchSchemaIdentityFKsAndChecks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o1, o2 := f.order(t), f.order(t)
	off := uuid.New()
	exec(t, f.pool, offerIns, off, o1, f.rider, 1, 1, "PENDING")

	// Claim must match its offer's order, rider and slot (composite FK).
	_, err := f.pool.Exec(ctx, claimIns, uuid.New(), o1, f.rider, 2, off, "RESERVED")
	wantState(t, err, "23503", "claim slot differs from offer slot")
	_, err = f.pool.Exec(ctx, claimIns, uuid.New(), o2, f.rider, 1, off, "RESERVED")
	wantState(t, err, "23503", "claim order differs from offer order")
	// Slot beyond capacity does not exist physically.
	_, err = f.pool.Exec(ctx, offerIns, uuid.New(), o2, f.rider, 3, 1, "PENDING")
	wantState(t, err, "23503", "offer on nonexistent slot 3")

	cid := uuid.New()
	exec(t, f.pool, claimIns, cid, o1, f.rider, 1, off, "RESERVED")
	_, err = f.pool.Exec(ctx, `UPDATE slot_claims SET state='RELEASED' WHERE id=$1`, cid)
	wantState(t, err, "23514", "released claim without reason/time")
	_, err = f.pool.Exec(ctx, `UPDATE slot_claims SET release_reason='EXPIRED' WHERE id=$1`, cid)
	wantState(t, err, "23514", "reason on a live claim")
	_, err = f.pool.Exec(ctx, `UPDATE slot_claims SET state='ASSIGNED' WHERE id=$1`, cid)
	wantState(t, err, "23514", "assigned without assigned_at")
	_, err = f.pool.Exec(ctx, `UPDATE slot_claims SET release_reason='LOST', state='RELEASED', released_at=now() WHERE id=$1`, cid)
	wantState(t, err, "23514", "unknown release reason")

	_, err = f.pool.Exec(ctx, `UPDATE offers SET state='EXPIRED' WHERE id=$1`, off)
	wantState(t, err, "23514", "ended offer without ended_at")
	_, err = f.pool.Exec(ctx, `UPDATE offers SET state='ACCEPTED', accepted_at=expires_at WHERE id=$1`, off)
	wantState(t, err, "23514", "accept at the deadline is expired")
	_, err = f.pool.Exec(ctx, `INSERT INTO offers(id, order_id, rider_id, slot_no, generation, attempt_no, state, created_at, expires_at)
		VALUES ($1,$2,$3,2,1,1,'PENDING', now(), now())`, uuid.New(), o2, f.rider)
	wantState(t, err, "23514", "deadline not after creation")
	_, err = f.pool.Exec(ctx, `INSERT INTO offers(id, order_id, rider_id, slot_no, generation, attempt_no, state, created_at, expires_at)
		VALUES ($1,$2,$3,2,0,1,'PENDING', now(), now() + interval '30 seconds')`, uuid.New(), o2, f.rider)
	wantState(t, err, "23514", "generation 0 offer")

	// Queue shape checks added by 0004.
	_, err = f.pool.Exec(ctx, `INSERT INTO dispatch_jobs(id, dedup_key, type, order_id) VALUES ($1,'expire:x','EXPIRE_OFFER',$2)`, uuid.New(), o1)
	wantConstraint(t, err, "23514", "jobs_expire_has_offer", "expiry job without offer")
	_, err = f.pool.Exec(ctx, `INSERT INTO dispatch_jobs(id, dedup_key, type, order_id) VALUES ($1,'dispatch:x','DISPATCH_ORDER',$2)`, uuid.New(), o1)
	wantConstraint(t, err, "23514", "jobs_dispatch_has_generation", "dispatch job without generation")
	_, err = f.pool.Exec(ctx, `INSERT INTO dispatch_jobs(id, dedup_key, type, order_id, offer_id) VALUES ($1,'expire:y','EXPIRE_OFFER',$2,$3)`, uuid.New(), o1, uuid.New())
	wantConstraint(t, err, "23503", "jobs_offer_fk", "expiry job for unknown offer")

	// Wake events: unique source, lease iff RUNNING.
	exec(t, f.pool, `INSERT INTO wake_events(id, source_key, rider_id, scope, release_reason) VALUES ($1,'release:a',$2,'default','EXPIRED')`, uuid.New(), f.rider)
	_, err = f.pool.Exec(ctx, `INSERT INTO wake_events(id, source_key, rider_id, scope, release_reason) VALUES ($1,'release:a',$2,'default','EXPIRED')`, uuid.New(), f.rider)
	wantState(t, err, "23505", "duplicate wake source")
	_, err = f.pool.Exec(ctx, `UPDATE wake_events SET state='RUNNING' WHERE source_key='release:a'`)
	wantState(t, err, "23514", "RUNNING wake without lease")

	// Route stops: one active stop per order and type.
	ins := `INSERT INTO route_stops(id, rider_id, order_id, claim_id, type, position, lat, lng) VALUES ($1,$2,$3,$4,'PICKUP',0,1,1)`
	exec(t, f.pool, ins, uuid.New(), f.rider, o1, cid)
	_, err = f.pool.Exec(ctx, ins, uuid.New(), f.rider, o1, cid)
	wantConstraint(t, err, "23505", "uq_active_stop_order_type", "duplicate active pickup stop")
}
