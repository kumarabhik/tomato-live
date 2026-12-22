package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Universal lock order (design §5.3, D05, SYSTEM.md §6). Every business
// transaction that touches more than one of these acquires them in exactly
// this sequence and never goes back to an earlier level:
//
//  1. orders rows        (ascending id when more than one)
//  2. riders rows        (ascending actor_id)
//  3. rider_slots rows   (ascending rider_id, slot_no)
//  4. offers, then slot_claims rows
//  5. rider-owned dependent rows (route_stops)
//
// Queue lease/ack transactions (jobs.Queue) are separate and never take these
// locks; business transactions only INSERT new job/wake rows. No Redis or
// other network call is made while any of these locks is held.

// setLockTimeout bounds lock waits for the rest of the transaction.
func setLockTimeout(ctx context.Context, tx pgx.Tx, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, fmt.Sprintf("%dms", d.Milliseconds()))
	return err
}

// lockedOrder is the dispatch-relevant order state read under its row lock.
type lockedOrder struct {
	Status        string
	PaymentStatus string
	Generation    int64
	CohortID      *uuid.UUID // restaurant's eval cohort
}

var errNoRow = errors.New("row not found")

// lockOrderRow is lock level 1.
func lockOrderRow(ctx context.Context, tx pgx.Tx, id uuid.UUID) (lockedOrder, error) {
	var o lockedOrder
	err := tx.QueryRow(ctx, `
		SELECT o.status, o.payment_status, o.dispatch_generation, ra.cohort_id
		FROM orders o JOIN actors ra ON ra.id = o.restaurant_id
		WHERE o.id = $1 FOR UPDATE OF o`, id).Scan(&o.Status, &o.PaymentStatus, &o.Generation, &o.CohortID)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, errNoRow
	}
	return o, err
}

// lockedRider is rider state read under its row lock.
type lockedRider struct {
	Eligible bool // actor enabled, service enabled, cohort READY (or none)
	CohortID *uuid.UUID
}

// lockRiderRow is lock level 2.
func lockRiderRow(ctx context.Context, tx pgx.Tx, id uuid.UUID) (lockedRider, error) {
	var r lockedRider
	err := tx.QueryRow(ctx, `
		SELECT a.enabled AND r.service_enabled AND (c.id IS NULL OR c.status = 'READY'), a.cohort_id
		FROM riders r JOIN actors a ON a.id = r.actor_id LEFT JOIN eval_cohorts c ON c.id = a.cohort_id
		WHERE r.actor_id = $1 FOR UPDATE OF r`, id).Scan(&r.Eligible, &r.CohortID)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, errNoRow
	}
	return r, err
}

// lockSlotRow is lock level 3 for a known slot.
func lockSlotRow(ctx context.Context, tx pgx.Tx, rider uuid.UUID, slot int) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM rider_slots WHERE rider_id=$1 AND slot_no=$2 FOR UPDATE`, rider, slot)
	return err
}

// lockFreeSlot is lock level 3: the lowest-numbered slot without a live
// claim. Returns ok=false when the rider is full.
func lockFreeSlot(ctx context.Context, tx pgx.Tx, rider uuid.UUID) (int, bool, error) {
	var slot int
	err := tx.QueryRow(ctx, `
		SELECT s.slot_no FROM rider_slots s
		WHERE s.rider_id = $1
		  AND NOT EXISTS (SELECT 1 FROM slot_claims c
		                  WHERE c.rider_id = s.rider_id AND c.slot_no = s.slot_no AND c.state IN ('RESERVED','ASSIGNED'))
		ORDER BY s.slot_no LIMIT 1
		FOR UPDATE OF s`, rider).Scan(&slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return slot, err == nil, err
}

// liveClaim is a claim row read under lock level 4.
type liveClaim struct {
	ID, OfferID, RiderID uuid.UUID
	SlotNo               int
	State                string
}

// releaseClaim releases one exact live claim (lock levels 1–3 already held by
// the caller for its order, rider and slot) and writes its durable wake event
// in the same transaction (I10, D09). Returns false if it was not live.
func releaseClaim(ctx context.Context, tx pgx.Tx, c liveClaim, riderCohort *uuid.UUID, reason string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE slot_claims SET state='RELEASED', released_at=clock_timestamp(), release_reason=$2
		WHERE id=$1 AND state IN ('RESERVED','ASSIGNED')`, c.ID, reason)
	if err != nil {
		return false, fmt.Errorf("release claim: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO wake_events (id, source_key, rider_id, scope, claim_id, release_reason)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (source_key) DO NOTHING`,
		uuid.New(), "release:"+c.ID.String(), c.RiderID, scopeFor(riderCohort), c.ID, reason); err != nil {
		return false, fmt.Errorf("insert wake event: %w", err)
	}
	return true, nil
}

func scopeFor(cohort *uuid.UUID) string {
	if cohort == nil {
		return "default"
	}
	return "c:" + cohort.String()
}

// releaseOrderClaims releases every live claim of a locked order (there is at
// most one, I03), taking rider -> slot -> offer/claim locks in order. A
// PENDING offer becomes offerState; historical ACCEPTED offers are immutable.
func releaseOrderClaims(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, reason, offerState string) ([]liveClaim, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, offer_id, rider_id, slot_no, state FROM slot_claims
		WHERE order_id=$1 AND state IN ('RESERVED','ASSIGNED') ORDER BY rider_id, slot_no`, orderID)
	if err != nil {
		return nil, err
	}
	claims, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (liveClaim, error) {
		var c liveClaim
		err := r.Scan(&c.ID, &c.OfferID, &c.RiderID, &c.SlotNo, &c.State)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	var out []liveClaim
	for _, c := range claims {
		rider, err := lockRiderRow(ctx, tx, c.RiderID)
		if err != nil {
			return nil, fmt.Errorf("lock rider: %w", err)
		}
		if err := lockSlotRow(ctx, tx, c.RiderID, c.SlotNo); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE offers SET state=$2, ended_at=clock_timestamp() WHERE id=$1 AND state='PENDING'`, c.OfferID, offerState); err != nil {
			return nil, fmt.Errorf("end offer: %w", err)
		}
		ok, err := releaseClaim(ctx, tx, c, rider.CohortID, reason)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, c)
		}
	}
	return out, nil
}
