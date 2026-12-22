package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/domain/order"
	"tomatolive/internal/infrastructure/jobs"
)

// OrderStore implements orders.Store.
type OrderStore struct{ Pool *pgxpool.Pool }

// CreateContext loads the authoritative restaurant pickup and the customer's
// seeded dropoff (if any).
func (s *OrderStore) CreateContext(ctx context.Context, customerID, restaurantID uuid.UUID) (orders.Context, error) {
	var c orders.Context
	err := s.Pool.QueryRow(ctx, `SELECT pickup_lat, pickup_lng FROM restaurants WHERE actor_id=$1`, restaurantID).
		Scan(&c.RestaurantPickup.Lat, &c.RestaurantPickup.Lng)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, orders.ErrNotFound
	}
	if err != nil {
		return c, err
	}
	var lat, lng *float64
	err = s.Pool.QueryRow(ctx, `SELECT default_dropoff_lat, default_dropoff_lng FROM customers WHERE actor_id=$1`, customerID).Scan(&lat, &lng)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return c, err
	}
	if lat != nil && lng != nil {
		c.CustomerDropoff = &geo.Point{Lat: *lat, Lng: *lng}
	}
	return c, nil
}

// Create reserves the (customer, key) row first. A concurrent creator with the
// same key blocks on the unique index until the first commits or aborts, then
// sees the committed row and replays (or conflicts). The order FK on the key
// row is deferred, so the key, order, first event, outbox row and optional
// timer job commit atomically or not at all.
func (s *OrderStore) Create(ctx context.Context, in orders.CreateInput) (orders.CreateResult, error) {
	var res orders.CreateResult
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO order_idempotency (customer_id, idem_key, payload_hash, order_id, response_status, response_body)
			VALUES ($1,$2,$3,$4,201,'\x'::bytea)
			ON CONFLICT (customer_id, idem_key) DO NOTHING`,
			in.CustomerID, in.IdemKey, in.Hash, in.OrderID)
		if err != nil {
			return fmt.Errorf("reserve idempotency key: %w", err)
		}
		if tag.RowsAffected() == 0 {
			var hash string
			var status int
			var body []byte
			if err := tx.QueryRow(ctx, `
				SELECT payload_hash, response_status, response_body FROM order_idempotency
				WHERE customer_id=$1 AND idem_key=$2`, in.CustomerID, in.IdemKey).Scan(&hash, &status, &body); err != nil {
				return fmt.Errorf("read idempotency key: %w", err)
			}
			if hash != in.Hash {
				return orders.ErrIdempotencyConflict
			}
			res = orders.CreateResult{Status: status, Body: body, Replayed: true}
			return nil
		}

		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return err
		}
		n := in.Order
		items, err := json.Marshal(n.Items)
		if err != nil {
			return err
		}
		if n.Items == nil {
			items = []byte("[]")
		}
		promised := in.Promise(now)
		prepSecs := int(in.PrepEstimate / time.Second)
		if _, err := tx.Exec(ctx, `
			INSERT INTO orders (id, customer_id, restaurant_id, total, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng,
			                    dropoff_source, items, version, event_seq, prep_estimate_seconds, promised_at, created_at)
			VALUES ($1,$2,$3,$4::numeric,$5,$6,$7,$8,$9,$10,1,1,$11,$12,$13)`,
			in.OrderID, in.CustomerID, n.RestaurantID, n.Total.String(), n.Pickup.Lat, n.Pickup.Lng,
			n.Dropoff.Lat, n.Dropoff.Lng, n.DropoffSource, items, prepSecs, promised, now); err != nil {
			return fmt.Errorf("insert order: %w", err)
		}
		if err := insertEvent(ctx, tx, in.OrderID, 1, ptr(int64(1)), "order_created",
			map[string]any{"status": "PLACED", "payment_status": "PENDING", "total": n.Total.String()}); err != nil {
			return err
		}
		if in.AutoCancelUnpaidAfter > 0 {
			id := in.OrderID
			if _, err := jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: "auto_cancel_unpaid:" + id.String(),
				Type: jobs.TypeAutoCancelUnpaid, OrderID: &id, RunAfter: in.AutoCancelUnpaidAfter}); err != nil {
				return err
			}
		}
		v, err := getView(ctx, tx, in.OrderID, false)
		if err != nil {
			return err
		}
		body, err := in.Render(v)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE order_idempotency SET response_body=$3 WHERE customer_id=$1 AND idem_key=$2`,
			in.CustomerID, in.IdemKey, body); err != nil {
			return err
		}
		res = orders.CreateResult{Status: 201, Body: body}
		return nil
	})
	return res, err
}

// Get reads the current order.
func (s *OrderStore) Get(ctx context.Context, id uuid.UUID) (orders.View, error) {
	return getView(ctx, s.Pool, id, false)
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func ptr[T any](v T) *T { return &v }

const viewColumns = `id, customer_id, restaurant_id, status, payment_status, total::text, version,
	pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, dropoff_source, items, prep_estimate_seconds, promised_at,
	prep_due_at, created_at, paid_at, accepted_at, ready_at, picked_up_at, delivered_at, cancelled_at, cancel_reason`

func getView(ctx context.Context, q querier, id uuid.UUID, lock bool) (orders.View, error) {
	sql := `SELECT ` + viewColumns + ` FROM orders WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	var v orders.View
	var total, status string
	var items []byte
	err := q.QueryRow(ctx, sql, id).Scan(&v.ID, &v.CustomerID, &v.RestaurantID, &status, &v.PaymentStatus, &total, &v.Version,
		&v.Pickup.Lat, &v.Pickup.Lng, &v.Dropoff.Lat, &v.Dropoff.Lng, &v.DropoffSource, &items, &v.PrepEstimateSeconds,
		&v.PromisedAt, &v.PrepDueAt, &v.CreatedAt, &v.PaidAt, &v.AcceptedAt, &v.ReadyAt, &v.PickedUpAt, &v.DeliveredAt,
		&v.CancelledAt, &v.CancelReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, orders.ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.Status = order.Status(status)
	if v.Total, err = money.Parse(total); err != nil {
		return v, fmt.Errorf("stored total %q: %w", total, err)
	}
	if err := json.Unmarshal(items, &v.Items); err != nil {
		return v, err
	}
	if v.Items == nil {
		v.Items = []orders.Item{}
	}
	for _, t := range []**time.Time{&v.PrepDueAt, &v.PaidAt, &v.AcceptedAt, &v.ReadyAt, &v.PickedUpAt, &v.DeliveredAt, &v.CancelledAt} {
		if *t != nil {
			u := (*t).UTC()
			*t = &u
		}
	}
	v.PromisedAt, v.CreatedAt = v.PromisedAt.UTC(), v.CreatedAt.UTC()
	snap := order.Snapshot{ID: v.ID, CustomerID: v.CustomerID, RestaurantID: v.RestaurantID,
		Status: v.Status, PaymentStatus: order.PaymentStatus(v.PaymentStatus)}
	// The confirmed assignment: the live ASSIGNED claim, or the claim released
	// DELIVERED (historical). Every claim mutation holds this order's row lock,
	// so a read under that lock is authoritative.
	var a orders.Assignment
	err = q.QueryRow(ctx, `
		SELECT id, offer_id, rider_id, assigned_at, state = 'ASSIGNED' FROM slot_claims
		WHERE order_id=$1 AND (state = 'ASSIGNED' OR release_reason = 'DELIVERED')
		ORDER BY assigned_at DESC LIMIT 1`, id).Scan(&a.AssignmentID, &a.OfferID, &a.RiderID, &a.AssignedAt, &a.Active)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return v, fmt.Errorf("read assignment: %w", err)
	default:
		a.AssignedAt = a.AssignedAt.UTC()
		v.Assignment = &a
		snap.AssignedRiderID, snap.AssignmentID, snap.AssignedOfferID = &a.RiderID, &a.AssignmentID, &a.OfferID
		snap.AssignmentActive = a.Active
	}
	return v.WithSnapshot(snap), nil
}

// insertEvent writes one timeline event and its outbox row.
func insertEvent(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, seq int64, publicVersion *int64, typ string, payload map[string]any) error {
	p, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_events (order_id, event_seq, public_version, type, payload) VALUES ($1,$2,$3,$4,$5)`,
		orderID, seq, publicVersion, typ, p); err != nil {
		return fmt.Errorf("insert order event: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox_events (event_id, aggregate_type, aggregate_id, order_id, event_seq, public_version, type, payload)
		VALUES ($1,'order',$2,$2,$3,$4,$5,$6)`, uuid.New(), orderID, seq, publicVersion, typ, p); err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}

// appendEvent advances event_seq (and version when public) on a locked order
// and records the event + outbox row in the caller's transaction (design §7.5).
func appendEvent(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, public bool, typ string, payload map[string]any) error {
	var seq, version int64
	if err := tx.QueryRow(ctx, `
		UPDATE orders SET event_seq = event_seq + 1, version = version + CASE WHEN $2 THEN 1 ELSE 0 END
		WHERE id=$1 RETURNING event_seq, version`, orderID, public).Scan(&seq, &version); err != nil {
		return fmt.Errorf("advance event_seq: %w", err)
	}
	var pv *int64
	if public {
		pv = &version
	}
	return insertEvent(ctx, tx, orderID, seq, pv, typ, payload)
}

// enqueueRefund inserts the refund row for a receipt (idempotent on
// receipt_id) and its durable job (dedup refund:<receipt>).
func enqueueRefund(ctx context.Context, tx pgx.Tx, orderID, receiptID uuid.UUID, reason string) error {
	key := "refund:" + receiptID.String()
	if _, err := tx.Exec(ctx, `
		INSERT INTO refunds (id, receipt_id, amount, idempotency_key, reason)
		SELECT $1, r.id, r.amount, $3, $4 FROM payment_receipts r WHERE r.id=$2
		ON CONFLICT (receipt_id) DO NOTHING`, uuid.New(), receiptID, key, reason); err != nil {
		return fmt.Errorf("insert refund: %w", err)
	}
	_, err := jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: key, Type: jobs.TypeRefund, OrderID: &orderID, ReceiptID: &receiptID})
	return err
}

// Transition implements the locked status change.
func (s *OrderStore) Transition(ctx context.Context, id uuid.UUID, decide orders.DecideFunc, meta orders.TransitionMeta) (orders.View, order.Decision, error) {
	var v orders.View
	var d order.Decision
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		cur, err := getView(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if d, err = decide(cur.Snapshot()); err != nil {
			return err
		}
		if d.NoOp {
			v = cur
			return nil
		}
		payload := map[string]any{"from": string(d.From), "to": string(d.To), "by_role": string(meta.Role)}
		switch d.To {
		case order.Accepted:
			// One clock read so prep_due_at = accepted_at + prep estimate exactly.
			_, err = tx.Exec(ctx, `UPDATE orders SET status='ACCEPTED', accepted_at=n.t,
				prep_due_at = n.t + make_interval(secs => prep_estimate_seconds)
				FROM (SELECT clock_timestamp() AS t) n WHERE id=$1`, id)
		case order.Ready:
			// READY, the next dispatch generation, its durable dispatch job and
			// the public event commit atomically (I10, P1-04). Dispatch itself
			// runs asynchronously in the worker, never in this request.
			var gen int64
			if err = tx.QueryRow(ctx, `UPDATE orders SET status='READY', ready_at=clock_timestamp(),
				dispatch_generation = dispatch_generation + 1 WHERE id=$1 RETURNING dispatch_generation`, id).Scan(&gen); err == nil {
				_, err = jobs.Enqueue(ctx, tx, jobs.NewJob{DedupKey: fmt.Sprintf("dispatch:%s:%d", id, gen),
					Type: jobs.TypeDispatchOrder, OrderID: &id, ExpectedGeneration: &gen})
			}
		case order.PickedUp, order.Delivered:
			// Decide required the live ASSIGNED claim of this rider. Lock
			// order (held) -> rider -> slot -> claim, then mutate the plan.
			if err = riderProgress(ctx, tx, id, cur.Snapshot(), d.To, payload); err != nil {
				return err
			}
		case order.Cancelled:
			payload["reason"] = meta.Reason
			// Release the exact live claim (and end a pending offer) under the
			// lock order: order (held) -> rider -> slot -> offer/claim (I08).
			var released []liveClaim
			if released, err = releaseOrderClaims(ctx, tx, id, "CANCELLED", "CANCELLED"); err != nil {
				return err
			}
			if len(released) > 0 {
				payload["released_claims"] = len(released)
			}
			for _, c := range released {
				if c.State == "ASSIGNED" {
					if _, err = endOrderStops(ctx, tx, c.RiderID, id, "", "CANCELLED"); err != nil {
						return err
					}
				}
			}
			_, err = tx.Exec(ctx, `UPDATE orders SET status='CANCELLED', cancelled_at=clock_timestamp(), cancel_reason=$2,
				payment_status = CASE WHEN $3 THEN 'REFUND_PENDING' ELSE payment_status END WHERE id=$1`, id, meta.Reason, d.RefundApplied)
			if err == nil && d.RefundApplied {
				var receiptID uuid.UUID
				if err = tx.QueryRow(ctx, `SELECT id FROM payment_receipts WHERE order_id=$1 AND applied_to_order`, id).Scan(&receiptID); err != nil {
					return fmt.Errorf("paid order without applied receipt: %w", err)
				}
				payload["payment_status"] = "REFUND_PENDING"
				err = enqueueRefund(ctx, tx, id, receiptID, "ORDER_CANCELLED")
			}
		default:
			return fmt.Errorf("unsupported transition target %s", d.To)
		}
		if err != nil {
			return err
		}
		if err := appendEvent(ctx, tx, id, true, d.EventType, payload); err != nil {
			return err
		}
		v, err = getView(ctx, tx, id, false)
		return err
	})
	return v, d, err
}

// riderProgress applies READY->PICKED_UP or PICKED_UP->DELIVERED for the
// order's live ASSIGNED claim (I06, I08, I17). Pickup completes the PICKUP
// stop; delivery releases the exact claim once (with its wake event) and
// completes the remaining stops. The rider's plan is renumbered under the
// rider lock.
func riderProgress(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, snap order.Snapshot, to order.Status, payload map[string]any) error {
	if snap.AssignmentID == nil || !snap.AssignmentActive {
		return fmt.Errorf("rider progress without an active assignment")
	}
	var c liveClaim
	if err := tx.QueryRow(ctx, `SELECT id, offer_id, rider_id, slot_no, state FROM slot_claims WHERE id=$1`, *snap.AssignmentID).
		Scan(&c.ID, &c.OfferID, &c.RiderID, &c.SlotNo, &c.State); err != nil {
		return fmt.Errorf("read claim: %w", err)
	}
	rider, err := lockRiderRow(ctx, tx, c.RiderID)
	if err != nil {
		return fmt.Errorf("lock rider: %w", err)
	}
	if err := lockSlotRow(ctx, tx, c.RiderID, c.SlotNo); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT state FROM slot_claims WHERE id=$1 FOR UPDATE`, c.ID).Scan(&c.State); err != nil {
		return fmt.Errorf("lock claim: %w", err)
	}
	if c.State != "ASSIGNED" {
		return fmt.Errorf("claim %s is %s, not ASSIGNED", c.ID, c.State)
	}
	payload["assignment_id"], payload["rider_id"] = c.ID.String(), c.RiderID.String()
	if to == order.PickedUp {
		if _, err := endOrderStops(ctx, tx, c.RiderID, orderID, "PICKUP", "COMPLETED"); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE orders SET status='PICKED_UP', picked_up_at=clock_timestamp() WHERE id=$1`, orderID)
		return err
	}
	ok, err := releaseClaim(ctx, tx, c, rider.CohortID, "DELIVERED")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("claim %s was not live at delivery", c.ID)
	}
	if _, err := endOrderStops(ctx, tx, c.RiderID, orderID, "", "COMPLETED"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET status='DELIVERED', delivered_at=clock_timestamp() WHERE id=$1`, orderID)
	return err
}
