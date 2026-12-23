package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/dispatch"
	dom "tomatolive/internal/domain/dispatch"
	"tomatolive/internal/domain/geo"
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
		       EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id = o.id AND c.state IN ('RESERVED','ASSIGNED')),
		       o.ready_at
		FROM orders o JOIN actors ra ON ra.id = o.restaurant_id
		WHERE o.id = $1`, orderID).Scan(&oc.Status, &oc.PaymentStatus, &oc.Generation, &oc.Pickup.Lat, &oc.Pickup.Lng,
		&oc.CohortID, &oc.CohortHasRiders, &oc.HasLiveClaim, &oc.ReadyAt)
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
		if in.Proposal != nil {
			// Optional batching: the proposal was planned on this rider's
			// route at BaseRouteVersion outside any lock. Under the rider
			// lock, a different version means another order's stops changed
			// meanwhile: do not reserve on a stale plan (the job retries
			// with a fresh plan; the rider is skipped for this attempt).
			v, err := riderRouteVersion(ctx, tx, in.RiderID)
			if err != nil {
				return err
			}
			if v != in.Proposal.BaseRouteVersion {
				res = dispatch.ReserveResult{Outcome: dispatch.Unavailable, Reason: dom.ReasonRouteChanged}
				return nil
			}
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
		if in.Proposal != nil {
			if err := insertProposal(ctx, tx, offerID, in.OrderID, in.RiderID, in.Proposal); err != nil {
				return fmt.Errorf("insert proposal: %w", err)
			}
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

// offerHint is the unlocked offer identity used only to know which rows to
// lock; everything is re-read under the locks.
type offerHint struct {
	OrderID, RiderID uuid.UUID
	Slot             int
}

func (s *DispatchStore) offerHint(ctx context.Context, offerID uuid.UUID) (offerHint, bool, error) {
	var h offerHint
	err := s.Pool.QueryRow(ctx, `SELECT order_id, rider_id, slot_no FROM offers WHERE id=$1`, offerID).Scan(&h.OrderID, &h.RiderID, &h.Slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return h, false, nil
	}
	return h, err == nil, err
}

// lockedOffer is the offer and its claim read under lock levels 1-4.
type lockedOffer struct {
	ID          uuid.UUID
	State       string
	Generation  int64
	Attempt     int
	Wait        time.Duration // expires_at - DB now at read time
	Claim       liveClaim
	ClaimReason *string
	Order       lockedOrder
	Rider       lockedRider
	Hint        offerHint
}

// lockOffer takes order -> rider -> slot -> offer -> claim (universal order)
// for one offer and re-reads both rows under lock.
func lockOffer(ctx context.Context, tx pgx.Tx, offerID uuid.UUID, h offerHint) (lockedOffer, error) {
	lo := lockedOffer{ID: offerID, Hint: h}
	var err error
	if lo.Order, err = lockOrderRow(ctx, tx, h.OrderID); err != nil {
		return lo, fmt.Errorf("lock order: %w", err)
	}
	if lo.Rider, err = lockRiderRow(ctx, tx, h.RiderID); err != nil {
		return lo, fmt.Errorf("lock rider: %w", err)
	}
	if err := lockSlotRow(ctx, tx, h.RiderID, h.Slot); err != nil {
		return lo, err
	}
	var wait float64
	if err := tx.QueryRow(ctx, `
		SELECT state, generation, attempt_no, extract(epoch FROM expires_at - clock_timestamp())
		FROM offers WHERE id=$1 FOR UPDATE`, offerID).Scan(&lo.State, &lo.Generation, &lo.Attempt, &wait); err != nil {
		return lo, fmt.Errorf("lock offer: %w", err)
	}
	lo.Wait = time.Duration(wait * float64(time.Second))
	c := &lo.Claim
	if err := tx.QueryRow(ctx, `SELECT id, offer_id, rider_id, slot_no, state, release_reason FROM slot_claims WHERE offer_id=$1 FOR UPDATE`, offerID).
		Scan(&c.ID, &c.OfferID, &c.RiderID, &c.SlotNo, &c.State, &lo.ClaimReason); err != nil {
		return lo, fmt.Errorf("lock claim: %w", err)
	}
	return lo, nil
}

// endKind selects how endPending ends a PENDING offer.
type endKind int

const (
	endExpire  endKind = iota // only at/after the DB deadline
	endDecline                // DECLINED before the deadline, EXPIRED at/after it
)

// endPending ends one locked PENDING offer (design §7.4): one guarded UPDATE
// with a single DB clock read decides the outcome; then the exact claim is
// released with its wake event, the order's dispatch generation advances with
// a new durable dispatch job (only if the order is READY on that same
// generation) and a non-public audit event is written. Returns the final
// offer state, or "" when an expiry is not yet due.
func endPending(ctx context.Context, tx pgx.Tx, lo lockedOffer, kind endKind) (string, error) {
	var final string
	err := tx.QueryRow(ctx, `
		UPDATE offers o SET state = CASE WHEN $2 AND n.t < o.expires_at THEN 'DECLINED' ELSE 'EXPIRED' END, ended_at = n.t
		FROM (SELECT clock_timestamp() AS t) n
		WHERE o.id=$1 AND o.state='PENDING' AND ($2 OR n.t >= o.expires_at)
		RETURNING o.state`, lo.ID, kind == endDecline).Scan(&final)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if _, err := releaseClaim(ctx, tx, lo.Claim, lo.Rider.CohortID, final); err != nil {
		return "", err
	}
	payload := map[string]any{"offer_id": lo.ID.String(), "rider_id": lo.Hint.RiderID.String(), "attempt_no": lo.Attempt,
		"claim_id": lo.Claim.ID.String(), "generation": lo.Generation}
	if lo.Order.Status == "READY" && lo.Order.Generation == lo.Generation {
		next, err := advanceGeneration(ctx, tx, lo.Hint.OrderID)
		if err != nil {
			return "", err
		}
		payload["next_generation"] = next
	}
	return final, appendEvent(ctx, tx, lo.Hint.OrderID, false, "offer_"+strings.ToLower(final), payload)
}

// advanceGeneration increments the order's dispatch generation and enqueues
// the durable dispatch job for it (I10, I13).
func advanceGeneration(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) (int64, error) {
	var next int64
	if err := tx.QueryRow(ctx, `UPDATE orders SET dispatch_generation = dispatch_generation + 1 WHERE id=$1 RETURNING dispatch_generation`,
		orderID).Scan(&next); err != nil {
		return 0, err
	}
	oid := orderID
	_, err := jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: fmt.Sprintf("dispatch:%s:%d", oid, next),
		Type: jobs.TypeDispatchOrder, OrderID: &oid, ExpectedGeneration: &next})
	return next, err
}

// Expire releases one exact pending offer at or after its DB deadline under
// the universal lock order (EXPIRE_OFFER job). Equality counts as expired.
func (s *DispatchStore) Expire(ctx context.Context, offerID uuid.UUID) (dispatch.ExpireResult, error) {
	h, ok, err := s.offerHint(ctx, offerID)
	if err != nil || !ok {
		return dispatch.ExpireResult{Outcome: dispatch.AlreadyFinal}, err
	}
	var res dispatch.ExpireResult
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setLockTimeout(ctx, tx, s.expireWait()); err != nil {
			return err
		}
		lo, err := lockOffer(ctx, tx, offerID, h)
		if err != nil {
			return err
		}
		if lo.State != "PENDING" {
			res = dispatch.ExpireResult{Outcome: dispatch.AlreadyFinal}
			return nil
		}
		final, err := endPending(ctx, tx, lo, endExpire)
		switch {
		case err != nil:
			return err
		case final == "":
			res = dispatch.ExpireResult{Outcome: dispatch.NotDue, Wait: lo.Wait}
		default:
			res = dispatch.ExpireResult{Outcome: dispatch.Expired}
		}
		return nil
	})
	return res, err
}

// Accept confirms the rider's exact offer (design §7.4, I05-I07, I17). The
// DB clock is read once in the guarded UPDATE after all locks: strictly
// before expires_at succeeds, equality is expired. A due PENDING offer is
// expired and redispatched in the same transaction, which commits before the
// 409. Replays: ACCEPTED + live ASSIGNED claim, or ACCEPTED + claim released
// DELIVERED, are 200 with no new effects; cancelled or revoked is 409
// ASSIGNMENT_ENDED.
func (s *DispatchStore) Accept(ctx context.Context, riderID, offerID uuid.UUID) (dispatch.AcceptResult, error) {
	h, ok, err := s.offerHint(ctx, offerID)
	if err != nil {
		return dispatch.AcceptResult{}, err
	}
	if !ok || h.RiderID != riderID {
		return dispatch.AcceptResult{}, dispatch.ErrOfferNotFound
	}
	var res dispatch.AcceptResult
	// expiredHere is set when the offer was found due: the expiry and
	// redispatch must COMMIT (the transaction function returns nil), and only
	// then is 409 OFFER_EXPIRED reported.
	expiredHere := false
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setLockTimeout(ctx, tx, s.expireWait()); err != nil {
			return err
		}
		lo, err := lockOffer(ctx, tx, offerID, h)
		if err != nil {
			return err
		}
		res.OrderID = h.OrderID
		switch lo.State {
		case "ACCEPTED":
			switch {
			case lo.Claim.State == "ASSIGNED":
				res.Outcome = dispatch.AcceptReplayed
			case lo.ClaimReason != nil && *lo.ClaimReason == "DELIVERED":
				res.Outcome = dispatch.AcceptDelivered
			default:
				return dispatch.ErrAssignmentEnded
			}
		case "EXPIRED":
			return dispatch.ErrOfferExpired
		case "DECLINED":
			return dispatch.ErrOfferDeclined
		case "CANCELLED":
			return dispatch.ErrAssignmentEnded
		case "PENDING":
			if lo.Order.Status != "READY" || lo.Order.PaymentStatus != "PAID" || lo.Claim.State != "RESERVED" ||
				lo.Order.Generation != lo.Generation {
				return dispatch.ErrAssignmentEnded // cannot happen while I05/I08/I13 hold; fail closed
			}
			var acceptedAt time.Time
			err := tx.QueryRow(ctx, `
				UPDATE offers o SET state='ACCEPTED', accepted_at=n.t
				FROM (SELECT clock_timestamp() AS t) n
				WHERE o.id=$1 AND o.state='PENDING' AND n.t < o.expires_at
				RETURNING o.accepted_at`, offerID).Scan(&acceptedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				if _, err := endPending(ctx, tx, lo, endExpire); err != nil {
					return err
				}
				expiredHere = true
				return nil
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE slot_claims SET state='ASSIGNED', assigned_at=$2 WHERE id=$1 AND state='RESERVED'`,
				lo.Claim.ID, acceptedAt); err != nil {
				return fmt.Errorf("assign claim: %w", err)
			}
			var pickup, dropoff geo.Point
			if err := tx.QueryRow(ctx, `SELECT pickup_lat, pickup_lng, dropoff_lat, dropoff_lng FROM orders WHERE id=$1`, h.OrderID).
				Scan(&pickup.Lat, &pickup.Lng, &dropoff.Lat, &dropoff.Lng); err != nil {
				return err
			}
			plan, err := placeAssignmentStops(ctx, tx, riderID, h.OrderID, lo.Claim.ID, offerID, pickup, dropoff)
			if err != nil {
				return err
			}
			if err := appendEvent(ctx, tx, h.OrderID, true, "assignment_confirmed", map[string]any{
				"offer_id": offerID.String(), "assignment_id": lo.Claim.ID.String(), "rider_id": riderID.String(),
				"attempt_no": lo.Attempt, "generation": lo.Generation}); err != nil {
				return err
			}
			if plan.Outcome != "BASELINE" { // optional batching only: a non-public audit record
				if err := appendEvent(ctx, tx, h.OrderID, false, "route_plan_decided", map[string]any{
					"offer_id": offerID.String(), "outcome": plan.Outcome, "engine": plan.Engine,
					"stops_before": plan.StopsBefore}); err != nil {
					return err
				}
			}
			res.Outcome = dispatch.AcceptNew
		default:
			return fmt.Errorf("offer %s in unknown state %s", offerID, lo.State)
		}
		res.Order, err = getView(ctx, tx, h.OrderID, false)
		return err
	})
	switch {
	case err != nil:
		return dispatch.AcceptResult{}, err
	case expiredHere:
		return dispatch.AcceptResult{}, dispatch.ErrOfferExpired
	}
	return res, nil
}

// Decline ends the rider's exact PENDING offer: DECLINED before the DB
// deadline, EXPIRED at or after it; either way the claim is released and the
// order redispatched on a new generation in the same transaction.
func (s *DispatchStore) Decline(ctx context.Context, riderID, offerID uuid.UUID) (string, error) {
	h, ok, err := s.offerHint(ctx, offerID)
	if err != nil {
		return "", err
	}
	if !ok || h.RiderID != riderID {
		return "", dispatch.ErrOfferNotFound
	}
	var final string
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setLockTimeout(ctx, tx, s.expireWait()); err != nil {
			return err
		}
		lo, err := lockOffer(ctx, tx, offerID, h)
		if err != nil {
			return err
		}
		switch lo.State {
		case "PENDING":
			final, err = endPending(ctx, tx, lo, endDecline)
			return err
		case "ACCEPTED":
			return dispatch.ErrOfferAccepted
		case "EXPIRED":
			return dispatch.ErrOfferExpired
		case "DECLINED":
			final = "DECLINED" // idempotent replay, no effects
			return nil
		default:
			return dispatch.ErrAssignmentEnded
		}
	})
	return final, err
}

// OfflineCandidates lists live ASSIGNED claims of READY orders assigned at
// least grace ago (index ix_claims_assigned_age). A hint only: Revoke
// rechecks everything under locks.
func (s *DispatchStore) OfflineCandidates(ctx context.Context, grace time.Duration, limit int) ([]dispatch.AssignedRef, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT c.id, c.order_id, c.rider_id FROM slot_claims c JOIN orders o ON o.id = c.order_id
		WHERE c.state = 'ASSIGNED' AND o.status = 'READY' AND c.assigned_at <= clock_timestamp() - make_interval(secs => $1)
		ORDER BY c.assigned_at LIMIT $2`, grace.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (dispatch.AssignedRef, error) {
		var a dispatch.AssignedRef
		err := r.Scan(&a.ClaimID, &a.OrderID, &a.RiderID)
		return a, err
	})
}

// Revoke ends one exact ASSIGNED claim of a READY order after the caller
// observed the rider known-offline beyond the grace (design §8.2, I15). Under
// the order -> rider -> slot -> claim locks it requires the order still READY
// and the claim still this live ASSIGNED claim, then releases it
// OFFLINE_REVOKED (with wake), removes the rider's stops for the order,
// advances the generation with a new dispatch job and writes a public event.
// The ACCEPTED offer stays immutable; a replayed accept is then 409
// ASSIGNMENT_ENDED and the rider is never re-offered this order. Returns
// false (no effects) when anything changed, e.g. pickup won the race.
func (s *DispatchStore) Revoke(ctx context.Context, claimID uuid.UUID) (bool, error) {
	var h offerHint
	err := s.Pool.QueryRow(ctx, `SELECT order_id, rider_id, slot_no FROM slot_claims WHERE id=$1`, claimID).Scan(&h.OrderID, &h.RiderID, &h.Slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var revoked bool
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setLockTimeout(ctx, tx, s.expireWait()); err != nil {
			return err
		}
		o, err := lockOrderRow(ctx, tx, h.OrderID)
		if err != nil {
			return fmt.Errorf("lock order: %w", err)
		}
		if o.Status != "READY" {
			return nil
		}
		r, err := lockRiderRow(ctx, tx, h.RiderID)
		if err != nil {
			return fmt.Errorf("lock rider: %w", err)
		}
		if err := lockSlotRow(ctx, tx, h.RiderID, h.Slot); err != nil {
			return err
		}
		c := liveClaim{ID: claimID, RiderID: h.RiderID, SlotNo: h.Slot}
		if err := tx.QueryRow(ctx, `SELECT offer_id, state FROM slot_claims WHERE id=$1 FOR UPDATE`, claimID).Scan(&c.OfferID, &c.State); err != nil {
			return fmt.Errorf("lock claim: %w", err)
		}
		if c.State != "ASSIGNED" {
			return nil
		}
		if ok, err := releaseClaim(ctx, tx, c, r.CohortID, "OFFLINE_REVOKED"); err != nil || !ok {
			return err
		}
		if _, err := endOrderStops(ctx, tx, h.RiderID, h.OrderID, "", "REVOKED"); err != nil {
			return err
		}
		next, err := advanceGeneration(ctx, tx, h.OrderID)
		if err != nil {
			return err
		}
		if err := appendEvent(ctx, tx, h.OrderID, true, "assignment_revoked", map[string]any{
			"assignment_id": claimID.String(), "offer_id": c.OfferID.String(), "rider_id": h.RiderID.String(),
			"reason": "RIDER_OFFLINE", "next_generation": next}); err != nil {
			return err
		}
		revoked = true
		return nil
	})
	return revoked, err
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
