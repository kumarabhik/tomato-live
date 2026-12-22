package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/tracking"
	"tomatolive/internal/domain/eta"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/order"
)

// TrackingStore is the read side for live tracking, ETA and support
// (P2-01..P2-06). Every method is read-only; none takes business locks.
type TrackingStore struct{ Pool *pgxpool.Pool }

// Plan reads the rider's route_version and active stops (with each stop's
// claim id) in one REPEATABLE READ snapshot, so the version and the stops
// always belong together (I17).
func (s *TrackingStore) Plan(ctx context.Context, riderID uuid.UUID) (tracking.Plan, error) {
	var p tracking.Plan
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT route_version FROM riders WHERE actor_id=$1`, riderID).Scan(&p.RouteVersion); err != nil {
			return fmt.Errorf("rider route_version: %w", err)
		}
		rows, err := tx.Query(ctx, `
			SELECT order_id, claim_id, type, lat, lng FROM route_stops
			WHERE rider_id=$1 AND active ORDER BY position`, riderID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var st tracking.PlanStop
			var typ string
			var lat, lng float64
			if err := rows.Scan(&st.OrderID, &st.ClaimID, &typ, &lat, &lng); err != nil {
				return err
			}
			st.Kind, st.Point = eta.StopKind(typ), geo.Point{Lat: lat, Lng: lng}
			p.Stops = append(p.Stops, st)
		}
		return rows.Err()
	})
	return p, err
}

// VisibleEvents returns the order's customer-visible events with
// public_version > after, ascending, at most limit. Payloads are reduced to
// a whitelist (status, payment status): receipt ids, provider event ids,
// rider ids of other parties and internal counters never leave the server.
func (s *TrackingStore) VisibleEvents(ctx context.Context, orderID uuid.UUID, after int64, limit int) ([]tracking.PublicEvent, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT public_version, type, payload, occurred_at FROM order_events
		WHERE order_id=$1 AND public_version IS NOT NULL AND public_version > $2
		ORDER BY public_version LIMIT $3`, orderID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tracking.PublicEvent
	for rows.Next() {
		var e tracking.PublicEvent
		var raw []byte
		if err := rows.Scan(&e.Version, &e.Type, &raw, &e.OccurredAt); err != nil {
			return nil, err
		}
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if v, ok := p["to"].(string); ok {
			e.Status = v
		} else if v, ok := p["status"].(string); ok {
			e.Status = v
		}
		if v, ok := p["payment_status"].(string); ok {
			e.PaymentStatus = v
		}
		e.OccurredAt = e.OccurredAt.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// Timeline returns the order's committed events in event_seq order with
// payloads reduced for support evidence (P2-06). Rider identities are
// dropped; dispatch attempts keep only counts and outcomes.
func (s *TrackingStore) Timeline(ctx context.Context, orderID uuid.UUID, limit int) ([]tracking.TimelineEvent, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT event_seq, public_version, type, payload, occurred_at FROM order_events
		WHERE order_id=$1 ORDER BY event_seq DESC LIMIT $2`, orderID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tracking.TimelineEvent
	for rows.Next() {
		var e tracking.TimelineEvent
		var raw []byte
		if err := rows.Scan(&e.Seq, &e.PublicVersion, &e.Type, &raw, &e.OccurredAt); err != nil {
			return nil, err
		}
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		e.Detail = map[string]any{}
		for _, k := range []string{"to", "from", "by_role", "reason", "payment_status", "outcome", "attempt_no", "generation"} {
			if v, ok := p[k]; ok {
				e.Detail[k] = v
			}
		}
		e.OccurredAt = e.OccurredAt.UTC()
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 { // ascending
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// DispatchEvidence summarises the order's dispatch attempts for the delay
// classifier: offers by state, the current generation's latest no-candidate
// deferral (recorded by the worker) and when it was recorded.
func (s *TrackingStore) DispatchEvidence(ctx context.Context, orderID uuid.UUID) (tracking.DispatchEvidence, error) {
	var d tracking.DispatchEvidence
	err := s.Pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE state='EXPIRED'), count(*) FILTER (WHERE state='DECLINED'),
		       count(*) FILTER (WHERE state='PENDING'), count(*), max(created_at)
		FROM offers WHERE order_id=$1`, orderID).Scan(&d.OffersExpired, &d.OffersDeclined, &d.OffersPending, &d.OffersTotal, &d.LastOfferAt)
	if err != nil {
		return d, err
	}
	var lastErr *string
	var at *time.Time
	err = s.Pool.QueryRow(ctx, `
		SELECT j.last_error, j.updated_at FROM dispatch_jobs j JOIN orders o ON o.id = j.order_id
		WHERE j.order_id=$1 AND j.type='DISPATCH_ORDER' AND j.expected_generation = o.dispatch_generation
		ORDER BY j.updated_at DESC LIMIT 1`, orderID).Scan(&lastErr, &at)
	if err != nil && err != pgx.ErrNoRows {
		return d, err
	}
	if lastErr != nil && len(*lastErr) >= len("NO_CANDIDATE") && (*lastErr)[:len("NO_CANDIDATE")] == "NO_CANDIDATE" {
		d.NoCandidate, d.NoCandidateAt = true, at
	}
	if d.LastOfferAt != nil {
		t := d.LastOfferAt.UTC()
		d.LastOfferAt = &t
	}
	if err := s.Pool.QueryRow(ctx, `
		SELECT count(*), max(released_at) FROM slot_claims
		WHERE order_id=$1 AND release_reason='OFFLINE_REVOKED'`, orderID).Scan(&d.OfflineRevokes, &d.LastRevokeAt); err != nil {
		return d, err
	}
	if d.LastRevokeAt != nil {
		t := d.LastRevokeAt.UTC()
		d.LastRevokeAt = &t
	}
	return d, nil
}

// ActiveOrders lists the customer's non-terminal orders, newest first
// (ix_orders_customer_created).
func (s *TrackingStore) ActiveOrders(ctx context.Context, customerID uuid.UUID, limit int) ([]tracking.ActiveOrder, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, status, created_at FROM orders
		WHERE customer_id=$1 AND status NOT IN ('DELIVERED','CANCELLED')
		ORDER BY created_at DESC, id LIMIT $2`, customerID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (tracking.ActiveOrder, error) {
		var a tracking.ActiveOrder
		var st string
		err := r.Scan(&a.OrderID, &st, &a.CreatedAt)
		a.Status, a.CreatedAt = order.Status(st), a.CreatedAt.UTC()
		return a, err
	})
}

// Predict records one ETA prediction snapshot (P2-02), at most one per order
// per minute and per method, outside any business transaction. Actual
// outcomes stay on the order (delivered_at); evaluation joins the two.
func (s *TrackingStore) Predict(ctx context.Context, p tracking.Prediction) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO eta_predictions (id, order_id, order_status, method, eta_seconds, predicted_arrival_at, promised_at, location_observed_at, stops_before, created_at)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, clock_timestamp()
		WHERE NOT EXISTS (SELECT 1 FROM eta_predictions WHERE order_id=$2 AND method=$4
		                  AND created_at > clock_timestamp() - interval '60 seconds')`,
		uuid.New(), p.OrderID, p.Status, p.Method, p.ETASeconds, p.ArrivalAt, p.PromisedAt, p.LocationAt, p.StopsBefore)
	return err
}

// ActiveOrderIDs lists non-terminal orders, oldest first, for the operations
// delay aggregate (bounded by limit).
func (s *TrackingStore) ActiveOrderIDs(ctx context.Context, limit int) ([]uuid.UUID, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id FROM orders
		WHERE status NOT IN ('DELIVERED','CANCELLED')
		ORDER BY created_at, id
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
