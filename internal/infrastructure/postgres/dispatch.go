package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/dispatch"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/infrastructure/jobs"
)

// DispatchStore implements dispatch.Store.
type DispatchStore struct {
	Pool *pgxpool.Pool
	// ReserveLockWait bounds lock waits in a reservation attempt so a busy
	// rider makes the worker try the next candidate (default 500ms).
	ReserveLockWait time.Duration
	// ExpireLockWait bounds lock waits for expiry (default 5s; on timeout the
	// job retries).
	ExpireLockWait time.Duration
}

func (s *DispatchStore) reserveWait() time.Duration {
	if s.ReserveLockWait > 0 {
		return s.ReserveLockWait
	}
	return 500 * time.Millisecond
}

func (s *DispatchStore) expireWait() time.Duration {
	if s.ExpireLockWait > 0 {
		return s.ExpireLockWait
	}
	return 5 * time.Second
}

// DispatchContext reads the unlocked dispatch snapshot.
func (s *DispatchStore) DispatchContext(ctx context.Context, orderID uuid.UUID) (dispatch.OrderContext, error) {
	var oc dispatch.OrderContext
	err := s.Pool.QueryRow(ctx, `
		SELECT o.status, o.payment_status, o.dispatch_generation, o.pickup_lat, o.pickup_lng, ra.cohort_id,
		       ra.cohort_id IS NOT NULL AND EXISTS (SELECT 1 FROM actors x WHERE x.cohort_id = ra.cohort_id AND x.role = 'rider'),
		       EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id = o.id AND c.state IN ('RESERVED','ASSIGNED'))
		FROM orders o JOIN actors ra ON ra.id = o.restaurant_id
		WHERE o.id = $1`, orderID).Scan(&oc.Status, &oc.PaymentStatus, &oc.Generation, &oc.Pickup.Lat, &oc.Pickup.Lng,
		&oc.CohortID, &oc.CohortHasRiders, &oc.HasLiveClaim)
	if errors.Is(err, pgx.ErrNoRows) {
		return oc, dispatch.ErrOrderNotFound
	}
	return oc, err
}

// Availability is the bulk candidate filter: one indexed query for all GEO
// hits. Free-slot counts are hints; the reservation transaction revalidates
// under slot locks (no authoritative counter exists).
func (s *DispatchStore) Availability(ctx context.Context, orderID uuid.UUID, riders []uuid.UUID) (map[uuid.UUID]dom.Availability, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT r.actor_id,
		       a.enabled AND r.service_enabled AND (c.id IS NULL OR c.status = 'READY'),
		       a.cohort_id,
		       r.capacity - (SELECT count(*) FROM slot_claims sc WHERE sc.rider_id = r.actor_id AND sc.state IN ('RESERVED','ASSIGNED')),
		       EXISTS (SELECT 1 FROM slot_claims x WHERE x.order_id = $1 AND x.rider_id = r.actor_id AND x.release_reason = 'OFFLINE_REVOKED'),
		       t.n > 0,
		       coalesce(extract(epoch FROM clock_timestamp() - t.last_end), 0)
		FROM riders r
		JOIN actors a ON a.id = r.actor_id
		LEFT JOIN eval_cohorts c ON c.id = a.cohort_id
		CROSS JOIN LATERAL (SELECT count(*) AS n, max(ended_at) AS last_end FROM offers o
		                    WHERE o.order_id = $1 AND o.rider_id = r.actor_id AND o.state <> 'PENDING') t
		WHERE r.actor_id = ANY($2)`, orderID, riders)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[uuid.UUID]dom.Availability, len(riders))
	for rows.Next() {
		var id uuid.UUID
		var a dom.Availability
		var since float64
		if err := rows.Scan(&id, &a.Enabled, &a.CohortID, &a.FreeSlots, &a.Revoked, &a.Tried, &since); err != nil {
			return nil, err
		}
		a.Exists = true
		a.SinceTried = time.Duration(since * float64(time.Second))
		out[id] = a
	}
	return out, rows.Err()
}

var errObsolete = errors.New("obsolete")

// Reserve is the reservation transaction (design §7.3): lock order, require
// READY + PAID + expected generation + no live claim; lock rider, require
// eligibility; lock a free physical slot; then insert the PENDING offer, its
// RESERVED claim, the audit event and the expiry job atomically. The offer
// deadline is clock_timestamp() + TTL read after all locks.
func (s *DispatchStore) Reserve(ctx context.Context, in dispatch.ReserveInput) (dispatch.ReserveResult, error) {
	var res dispatch.ReserveResult
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setLockTimeout(ctx, tx, s.reserveWait()); err != nil {
			return err
		}
		o, err := lockOrderRow(ctx, tx, in.OrderID)
		if errors.Is(err, errNoRow) {
			return errObsolete
		}
		if err != nil {
			return err
		}
		if o.Status != "READY" || o.PaymentStatus != "PAID" || o.Generation != in.Generation {
			return errObsolete
		}
		var live bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM slot_claims WHERE order_id=$1 AND state IN ('RESERVED','ASSIGNED'))`,
			in.OrderID).Scan(&live); err != nil {
			return err
		}
		if live {
			return errObsolete
		}
		r, err := lockRiderRow(ctx, tx, in.RiderID)
		if errors.Is(err, errNoRow) {
			res = dispatch.ReserveResult{Outcome: dispatch.Unavailable, Reason: dom.ReasonIneligible}
			return nil
		}
		if err != nil {
			return err
		}
		cohortOK := in.Fallback || (r.CohortID == nil && o.CohortID == nil) ||
			(r.CohortID != nil && o.CohortID != nil && *r.CohortID == *o.CohortID)
		var revoked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM slot_claims WHERE order_id=$1 AND rider_id=$2 AND release_reason='OFFLINE_REVOKED')`,
			in.OrderID, in.RiderID).Scan(&revoked); err != nil {
			return err
		}
		if !r.Eligible || !cohortOK || revoked {
			res = dispatch.ReserveResult{Outcome: dispatch.Unavailable, Reason: dom.ReasonIneligible}
			return nil
		}
		slot, ok, err := lockFreeSlot(ctx, tx, in.RiderID)
		if err != nil {
			return err
		}
		if !ok {
			res = dispatch.ReserveResult{Outcome: dispatch.Unavailable, Reason: dom.ReasonFull}
			return nil
		}
		offerID, claimID := uuid.New(), uuid.New()
		var attempt int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(attempt_no), 0) + 1 FROM offers WHERE order_id=$1`, in.OrderID).Scan(&attempt); err != nil {
			return err
		}
		var created, expires time.Time
		if err := tx.QueryRow(ctx, `
			INSERT INTO offers (id, order_id, rider_id, slot_no, generation, attempt_no, state, created_at, expires_at)
			SELECT $1, $2, $3, $4, $5, $6, 'PENDING', n.t, n.t + make_interval(secs => $7)
			FROM (SELECT clock_timestamp() AS t) n
			RETURNING created_at, expires_at`,
			offerID, in.OrderID, in.RiderID, slot, in.Generation, attempt, in.TTL.Seconds()).Scan(&created, &expires); err != nil {
			return fmt.Errorf("insert offer: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO slot_claims (id, order_id, rider_id, slot_no, offer_id, state, reserved_at)
			VALUES ($1, $2, $3, $4, $5, 'RESERVED', $6)`, claimID, in.OrderID, in.RiderID, slot, offerID, created); err != nil {
			return fmt.Errorf("insert claim: %w", err)
		}
		payload := map[string]any{}
		for k, v := range in.Evidence {
			payload[k] = v
		}
		payload["offer_id"], payload["claim_id"], payload["attempt_no"] = offerID.String(), claimID.String(), attempt
		payload["slot_no"], payload["expires_at"] = slot, expires.UTC().Format(time.RFC3339Nano)
		if err := appendEvent(ctx, tx, in.OrderID, false, "offer_created", payload); err != nil {
			return err
		}
		oid, gen := in.OrderID, in.Generation
		if _, err := jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: "expire:" + offerID.String(), Type: jobs.TypeExpireOffer,
			OrderID: &oid, OfferID: &offerID, ExpectedGeneration: &gen, RunAt: &expires}); err != nil {
			return err
		}
		res = dispatch.ReserveResult{Outcome: dispatch.Reserved, OfferID: offerID, SlotNo: slot, ExpiresAt: expires.UTC()}
		return nil
	})
	switch {
	case errors.Is(err, errObsolete):
		return dispatch.ReserveResult{Outcome: dispatch.Obsolete}, nil
	case err == nil:
		return res, nil
	case isLockTimeout(err), isTransient(err):
		return dispatch.ReserveResult{Outcome: dispatch.Unavailable, Reason: dom.ReasonContended}, nil
	}
	if name, ok := uniqueViolation(err); ok {
		switch name {
		case "uq_live_order_claim", "uq_pending_order_offer":
			return dispatch.ReserveResult{Outcome: dispatch.Obsolete}, nil
		default: // uq_live_slot_claim, (order_id, attempt_no): lost a race; try next
			return dispatch.ReserveResult{Outcome: dispatch.Unavailable, Reason: dom.ReasonContended}, nil
		}
	}
	return res, err
}

// Expire releases one exact pending offer at or after its DB deadline under
// the universal lock order, advances the order's dispatch generation, writes
// the next dispatch job, the wake event and an audit event atomically. The
// DB clock is read after all locks are held; equality counts as expired.
func (s *DispatchStore) Expire(ctx context.Context, offerID uuid.UUID) (dispatch.ExpireResult, error) {
	var hint struct {
		OrderID, RiderID uuid.UUID
		Slot             int
	}
	err := s.Pool.QueryRow(ctx, `SELECT order_id, rider_id, slot_no FROM offers WHERE id=$1`, offerID).
		Scan(&hint.OrderID, &hint.RiderID, &hint.Slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return dispatch.ExpireResult{Outcome: dispatch.AlreadyFinal}, nil
	}
	if err != nil {
		return dispatch.ExpireResult{}, err
	}
	var res dispatch.ExpireResult
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setLockTimeout(ctx, tx, s.expireWait()); err != nil {
			return err
		}
		o, err := lockOrderRow(ctx, tx, hint.OrderID)
		if err != nil {
			return fmt.Errorf("lock order: %w", err)
		}
		r, err := lockRiderRow(ctx, tx, hint.RiderID)
		if err != nil {
			return fmt.Errorf("lock rider: %w", err)
		}
		if err := lockSlotRow(ctx, tx, hint.RiderID, hint.Slot); err != nil {
			return err
		}
		var state string
		var gen int64
		var attempt int
		var wait float64
		if err := tx.QueryRow(ctx, `
			SELECT state, generation, attempt_no, extract(epoch FROM expires_at - clock_timestamp())
			FROM offers WHERE id=$1 FOR UPDATE`, offerID).Scan(&state, &gen, &attempt, &wait); err != nil {
			return err
		}
		var c liveClaim
		if err := tx.QueryRow(ctx, `SELECT id, offer_id, rider_id, slot_no, state FROM slot_claims WHERE offer_id=$1 FOR UPDATE`, offerID).
			Scan(&c.ID, &c.OfferID, &c.RiderID, &c.SlotNo, &c.State); err != nil {
			return fmt.Errorf("lock claim: %w", err)
		}
		if state != "PENDING" {
			res = dispatch.ExpireResult{Outcome: dispatch.AlreadyFinal}
			return nil
		}
		// Guarded mutation with a fresh DB clock read: only at/after deadline.
		tag, err := tx.Exec(ctx, `
			UPDATE offers SET state='EXPIRED', ended_at=clock_timestamp()
			WHERE id=$1 AND state='PENDING' AND clock_timestamp() >= expires_at`, offerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			res = dispatch.ExpireResult{Outcome: dispatch.NotDue, Wait: time.Duration(wait * float64(time.Second))}
			return nil
		}
		if _, err := releaseClaim(ctx, tx, c, r.CohortID, "EXPIRED"); err != nil {
			return err
		}
		payload := map[string]any{"offer_id": offerID.String(), "rider_id": hint.RiderID.String(), "attempt_no": attempt,
			"claim_id": c.ID.String(), "generation": gen}
		if o.Status == "READY" && o.Generation == gen {
			var next int64
			if err := tx.QueryRow(ctx, `UPDATE orders SET dispatch_generation = dispatch_generation + 1 WHERE id=$1 RETURNING dispatch_generation`,
				hint.OrderID).Scan(&next); err != nil {
				return err
			}
			oid := hint.OrderID
			if _, err := jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: fmt.Sprintf("dispatch:%s:%d", oid, next),
				Type: jobs.TypeDispatchOrder, OrderID: &oid, ExpectedGeneration: &next}); err != nil {
				return err
			}
			payload["next_generation"] = next
		}
		if err := appendEvent(ctx, tx, hint.OrderID, false, "offer_expired", payload); err != nil {
			return err
		}
		res = dispatch.ExpireResult{Outcome: dispatch.Expired}
		return nil
	})
	return res, err
}

// PendingOffers lists the rider's PENDING offers whose DB deadline has not
// passed (index ix_offers_rider_pending).
func (s *DispatchStore) PendingOffers(ctx context.Context, riderID uuid.UUID) ([]dispatch.OfferRef, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, order_id FROM offers
		WHERE rider_id = $1 AND state = 'PENDING' AND expires_at > clock_timestamp()
		ORDER BY created_at, id`, riderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (dispatch.OfferRef, error) {
		var o dispatch.OfferRef
		err := r.Scan(&o.OfferID, &o.OrderID)
		return o, err
	})
}
