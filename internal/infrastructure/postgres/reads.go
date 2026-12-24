package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/orders"
	"tomatolive/internal/application/readmodel"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/domain/order"
)

// ReadStore implements readmodel.Store (frontend F2-02, ADR D40). Every
// method is read-only: no locks beyond ordinary MVCC reads, no writes, and
// every result is bounded by a LIMIT or by grouping into a fixed set of keys.
// Multi-table reads use one READ ONLY REPEATABLE READ snapshot so their parts
// agree with each other (e.g. a rider's slots, offers and stops).
type ReadStore struct{ Pool *pgxpool.Pool }

var readOnlyRR = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

// args accumulates positional parameters for a dynamically filtered query.
type args []any

func (a *args) add(v any) string {
	*a = append(*a, v)
	return "$" + strconv.Itoa(len(*a))
}

const listColumns = `o.id, o.status, o.payment_status, o.total::text, o.version, o.customer_id, o.restaurant_id, r.name,
	o.pickup_lat, o.pickup_lng, o.dropoff_lat, o.dropoff_lng, o.items, o.promised_at, o.prep_due_at, o.created_at,
	o.paid_at, o.accepted_at, o.ready_at, o.picked_up_at, o.delivered_at, o.cancelled_at, o.cancel_reason,
	a.id, a.offer_id, a.rider_id, a.assigned_at, a.active, po.expires_at`

// ListOrders reads one keyset page for a role scope.
func (s *ReadStore) ListOrders(ctx context.Context, scope readmodel.Scope, q readmodel.OrderQuery) ([]readmodel.OrderRow, time.Time, error) {
	var a args
	where := []string{}
	switch scope.Role {
	case order.RoleCustomer:
		where = append(where, "o.customer_id = "+a.add(scope.ActorID))
	case order.RoleRestaurant:
		where = append(where, "o.restaurant_id = "+a.add(scope.ActorID))
	case order.RoleRider:
		// Exactly order.Visible for riders: the order's confirmed assignment
		// (live ASSIGNED claim or the claim released DELIVERED) is this rider's.
		p := a.add(scope.ActorID)
		where = append(where, "o.id IN (SELECT order_id FROM slot_claims WHERE rider_id = "+p+
			" AND (state = 'ASSIGNED' OR release_reason = 'DELIVERED'))", "a.rider_id = "+p)
	case order.RoleAdmin:
		if q.Cohort != nil {
			where = append(where, "o.restaurant_id IN (SELECT id FROM actors WHERE cohort_id = "+a.add(*q.Cohort)+")")
		}
	default:
		return nil, time.Time{}, fmt.Errorf("list orders: unsupported role %q", scope.Role)
	}
	if len(q.Statuses) > 0 {
		st := make([]string, len(q.Statuses))
		for i, v := range q.Statuses {
			st[i] = string(v)
		}
		where = append(where, "o.status = ANY("+a.add(st)+"::text[])")
	}
	if q.Active != nil {
		if *q.Active {
			where = append(where, "o.status NOT IN ('DELIVERED','CANCELLED')")
		} else {
			where = append(where, "o.status IN ('DELIVERED','CANCELLED')")
		}
	}
	if q.Since != nil {
		where = append(where, "o.created_at >= "+a.add(*q.Since))
	}
	if q.Cursor != nil {
		where = append(where, "(o.created_at, o.id) < ("+a.add(q.Cursor.CreatedAt)+", "+a.add(q.Cursor.ID)+")")
	}
	if len(where) == 0 {
		where = append(where, "true")
	}
	sql := `SELECT ` + listColumns + `, clock_timestamp()
		FROM orders o
		JOIN restaurants r ON r.actor_id = o.restaurant_id
		LEFT JOIN LATERAL (
			SELECT id, offer_id, rider_id, assigned_at, state = 'ASSIGNED' AS active FROM slot_claims
			WHERE order_id = o.id AND (state = 'ASSIGNED' OR release_reason = 'DELIVERED')
			ORDER BY assigned_at DESC LIMIT 1) a ON true
		LEFT JOIN LATERAL (SELECT expires_at FROM offers WHERE order_id = o.id AND state = 'PENDING') po ON true
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY o.created_at DESC, o.id DESC
		LIMIT ` + a.add(q.Limit+1)
	rows, err := s.Pool.Query(ctx, sql, a...)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()
	var out []readmodel.OrderRow
	var asOf time.Time
	for rows.Next() {
		var r readmodel.OrderRow
		var status, total string
		var items []byte
		var aID, aOffer, aRider *uuid.UUID
		var aAt *time.Time
		var aActive *bool
		var now time.Time
		if err := rows.Scan(&r.ID, &status, &r.PaymentStatus, &total, &r.Version, &r.CustomerID, &r.RestaurantID, &r.RestaurantName,
			&r.Pickup.Lat, &r.Pickup.Lng, &r.Dropoff.Lat, &r.Dropoff.Lng, &items, &r.PromisedAt, &r.PrepDueAt, &r.CreatedAt,
			&r.PaidAt, &r.AcceptedAt, &r.ReadyAt, &r.PickedUpAt, &r.DeliveredAt, &r.CancelledAt, &r.CancelReason,
			&aID, &aOffer, &aRider, &aAt, &aActive, &r.PendingOfferExpiresAt, &now); err != nil {
			return nil, time.Time{}, err
		}
		asOf = now
		r.Status = order.Status(status)
		if r.Total, err = money.Parse(total); err != nil {
			return nil, time.Time{}, fmt.Errorf("stored total %q: %w", total, err)
		}
		if err := json.Unmarshal(items, &r.Items); err != nil {
			return nil, time.Time{}, err
		}
		if aID != nil {
			r.Assignment = &orders.Assignment{AssignmentID: *aID, OfferID: *aOffer, RiderID: *aRider, AssignedAt: aAt.UTC(), Active: *aActive}
		}
		utc(&r.PrepDueAt, &r.PaidAt, &r.AcceptedAt, &r.ReadyAt, &r.PickedUpAt, &r.DeliveredAt, &r.CancelledAt, &r.PendingOfferExpiresAt)
		r.PromisedAt, r.CreatedAt = r.PromisedAt.UTC(), r.CreatedAt.UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, time.Time{}, err
	}
	if asOf.IsZero() {
		if err := s.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&asOf); err != nil {
			return nil, time.Time{}, err
		}
	}
	return out, asOf, nil
}

func utc(ts ...**time.Time) {
	for _, t := range ts {
		if *t != nil {
			u := (*t).UTC()
			*t = &u
		}
	}
}

func itemCount(raw []byte) (int, error) {
	var items []orders.Item
	if err := json.Unmarshal(raw, &items); err != nil {
		return 0, err
	}
	n := 0
	for _, it := range items {
		n += it.Quantity
	}
	return n, nil
}

// proposalMetricKeys are the planner metrics exposed to the rider (route
// costs and solver bookkeeping only; no other customer's data is stored).
var proposalMetricKeys = []string{"marginal_s", "marginal_m", "eta_s", "matrix", "fallback", "solve_ms"}

// Workspace reads the rider's own slots, pending offers, live assignments
// and active stops in one snapshot.
func (s *ReadStore) Workspace(ctx context.Context, riderID uuid.UUID) (readmodel.Workspace, error) {
	var ws readmodel.Workspace
	err := pgx.BeginTxFunc(ctx, s.Pool, readOnlyRR, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT capacity, session_epoch, route_version, clock_timestamp() FROM riders WHERE actor_id = $1`, riderID).
			Scan(&ws.Capacity, &ws.DurableEpoch, &ws.Route.Version, &ws.AsOf)
		if errors.Is(err, pgx.ErrNoRows) {
			return readmodel.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("rider: %w", err)
		}
		ws.AsOf = ws.AsOf.UTC()

		rows, err := tx.Query(ctx, `
			SELECT s.slot_no, coalesce(c.state, 'FREE'), c.order_id, c.id
			FROM rider_slots s
			LEFT JOIN slot_claims c ON c.rider_id = s.rider_id AND c.slot_no = s.slot_no AND c.state IN ('RESERVED','ASSIGNED')
			WHERE s.rider_id = $1 ORDER BY s.slot_no`, riderID)
		if err != nil {
			return fmt.Errorf("slots: %w", err)
		}
		ws.Slots, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (readmodel.SlotView, error) {
			var v readmodel.SlotView
			err := r.Scan(&v.SlotNo, &v.State, &v.OrderID, &v.ClaimID)
			return v, err
		})
		if err != nil {
			return err
		}

		rows, err = tx.Query(ctx, `
			SELECT f.id, f.order_id, f.slot_no, f.created_at, f.expires_at, r.name,
			       o.pickup_lat, o.pickup_lng, o.dropoff_lat, o.dropoff_lng, o.items, o.status
			FROM offers f
			JOIN orders o ON o.id = f.order_id
			JOIN restaurants r ON r.actor_id = o.restaurant_id
			WHERE f.rider_id = $1 AND f.state = 'PENDING'
			ORDER BY f.expires_at, f.id LIMIT 50`, riderID)
		if err != nil {
			return fmt.Errorf("offers: %w", err)
		}
		ws.Offers, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (readmodel.OfferView, error) {
			var v readmodel.OfferView
			var items []byte
			if err := r.Scan(&v.OfferID, &v.OrderID, &v.SlotNo, &v.CreatedAt, &v.ExpiresAt, &v.RestaurantName,
				&v.Pickup.Lat, &v.Pickup.Lng, &v.Dropoff.Lat, &v.Dropoff.Lng, &items, &v.OrderStatus); err != nil {
				return v, err
			}
			v.CreatedAt, v.ExpiresAt = v.CreatedAt.UTC(), v.ExpiresAt.UTC()
			v.ExpiresInS = v.ExpiresAt.Sub(ws.AsOf).Seconds()
			var err error
			v.ItemCount, err = itemCount(items)
			return v, err
		})
		if err != nil {
			return err
		}

		rows, err = tx.Query(ctx, `
			SELECT c.order_id, c.id, c.offer_id, c.slot_no, o.status, r.name,
			       o.pickup_lat, o.pickup_lng, o.dropoff_lat, o.dropoff_lng, o.items,
			       c.assigned_at, o.ready_at, o.picked_up_at, o.promised_at,
			       p.engine, p.outcome, p.metrics
			FROM slot_claims c
			JOIN orders o ON o.id = c.order_id
			JOIN restaurants r ON r.actor_id = o.restaurant_id
			LEFT JOIN route_proposals p ON p.offer_id = c.offer_id
			WHERE c.rider_id = $1 AND c.state = 'ASSIGNED'
			ORDER BY c.assigned_at, c.id`, riderID)
		if err != nil {
			return fmt.Errorf("assignments: %w", err)
		}
		ws.Assignments, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (readmodel.AssignmentView, error) {
			var v readmodel.AssignmentView
			var items, metrics []byte
			var engine, outcome *string
			if err := r.Scan(&v.OrderID, &v.AssignmentID, &v.OfferID, &v.SlotNo, &v.Status, &v.RestaurantName,
				&v.Pickup.Lat, &v.Pickup.Lng, &v.Dropoff.Lat, &v.Dropoff.Lng, &items,
				&v.AssignedAt, &v.ReadyAt, &v.PickedUpAt, &v.PromisedAt, &engine, &outcome, &metrics); err != nil {
				return v, err
			}
			v.AssignedAt, v.PromisedAt = v.AssignedAt.UTC(), v.PromisedAt.UTC()
			utc(&v.ReadyAt, &v.PickedUpAt)
			var err error
			if v.ItemCount, err = itemCount(items); err != nil {
				return v, err
			}
			v.Plan = planInfo(engine, outcome, metrics)
			return v, nil
		})
		if err != nil {
			return err
		}

		ws.Route.Stops, err = activeStops(ctx, tx, riderID)
		return err
	})
	return ws, err
}

// planInfo describes how an assignment entered the route. Without a proposal
// the baseline FIFO append placed it; a proposal that was not APPLIED fell
// back to FIFO, so the planner is reported as baseline_fifo in that case.
func planInfo(engine, outcome *string, raw []byte) readmodel.PlanInfo {
	if engine == nil {
		return readmodel.PlanInfo{Planner: "baseline_fifo", Outcome: "BASELINE"}
	}
	pi := readmodel.PlanInfo{Planner: *engine, Outcome: "PENDING"}
	if outcome != nil {
		pi.Outcome = *outcome
	}
	var m map[string]any
	if len(raw) > 0 && json.Unmarshal(raw, &m) == nil {
		pi.Metrics = map[string]any{}
		for _, k := range proposalMetricKeys {
			if v, ok := m[k]; ok {
				pi.Metrics[k] = v
			}
		}
	}
	if pi.Outcome == "STALE_FIFO" || pi.Outcome == "INVALID_FIFO" {
		if pi.Metrics == nil {
			pi.Metrics = map[string]any{}
		}
		pi.Metrics["proposed_engine"] = *engine
		pi.Planner = "baseline_fifo"
	}
	return pi
}

func activeStops(ctx context.Context, tx pgx.Tx, riderID uuid.UUID) ([]readmodel.StopView, error) {
	rows, err := tx.Query(ctx, `
		SELECT position, type, order_id, lat, lng FROM route_stops
		WHERE rider_id = $1 AND active ORDER BY position`, riderID)
	if err != nil {
		return nil, fmt.Errorf("stops: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (readmodel.StopView, error) {
		var v readmodel.StopView
		err := r.Scan(&v.Position, &v.Type, &v.OrderID, &v.Lat, &v.Lng)
		return v, err
	})
}

// Plan reads the rider's route_version and active stops together.
func (s *ReadStore) Plan(ctx context.Context, riderID uuid.UUID) (readmodel.RouteView, time.Time, error) {
	var rv readmodel.RouteView
	var asOf time.Time
	err := pgx.BeginTxFunc(ctx, s.Pool, readOnlyRR, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT route_version, clock_timestamp() FROM riders WHERE actor_id = $1`, riderID).Scan(&rv.Version, &asOf)
		if errors.Is(err, pgx.ErrNoRows) {
			return readmodel.ErrNotFound
		}
		if err != nil {
			return err
		}
		rv.Stops, err = activeStops(ctx, tx, riderID)
		return err
	})
	return rv, asOf, err
}

// Riders reads one page of riders ordered by id with authoritative slot use.
func (s *ReadStore) Riders(ctx context.Context, q readmodel.RiderQuery) ([]readmodel.RiderRow, time.Time, error) {
	var out []readmodel.RiderRow
	var asOf time.Time
	err := pgx.BeginTxFunc(ctx, s.Pool, readOnlyRR, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&asOf); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT r.actor_id, a.cohort_id, r.capacity, r.service_enabled, r.route_version,
			       (SELECT count(*) FROM slot_claims c WHERE c.rider_id = r.actor_id AND c.state = 'RESERVED'),
			       (SELECT count(*) FROM slot_claims c WHERE c.rider_id = r.actor_id AND c.state = 'ASSIGNED'),
			       (SELECT count(*) FROM route_stops st WHERE st.rider_id = r.actor_id AND st.active),
			       coalesce((SELECT array_agg(c.order_id ORDER BY c.assigned_at) FROM slot_claims c
			                 WHERE c.rider_id = r.actor_id AND c.state = 'ASSIGNED'), '{}')
			FROM riders r JOIN actors a ON a.id = r.actor_id
			WHERE ($1::uuid IS NULL OR a.cohort_id = $1) AND ($2::uuid IS NULL OR r.actor_id > $2)
			ORDER BY r.actor_id LIMIT $3`, q.Cohort, q.After, q.Limit+1)
		if err != nil {
			return fmt.Errorf("riders: %w", err)
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (readmodel.RiderRow, error) {
			var v readmodel.RiderRow
			err := r.Scan(&v.RiderID, &v.CohortID, &v.Capacity, &v.ServiceEnabled, &v.RouteVersion,
				&v.Reserved, &v.Assigned, &v.ActiveStops, &v.ActiveOrders)
			return v, err
		})
		return err
	})
	return out, asOf.UTC(), err
}

// RiderIDs lists up to limit rider ids, optionally in one cohort.
func (s *ReadStore) RiderIDs(ctx context.Context, cohort *uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT r.actor_id FROM riders r JOIN actors a ON a.id = r.actor_id
		WHERE ($1::uuid IS NULL OR a.cohort_id = $1) ORDER BY r.actor_id LIMIT $2`, cohort, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func groupCounts(ctx context.Context, tx pgx.Tx, sql string, a ...any) (map[string]int, error) {
	rows, err := tx.Query(ctx, sql, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// Overview reads every PostgreSQL section of the operations overview in one
// snapshot. $1 is always the cohort (NULL = all); $2 is the window start
// or, for current-state queries, the snapshot clock.
func (s *ReadStore) Overview(ctx context.Context, q readmodel.OverviewQuery) (readmodel.Overview, error) {
	var ov readmodel.Overview
	err := pgx.BeginTxFunc(ctx, s.Pool, readOnlyRR, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&ov.AsOf); err != nil {
			return err
		}
		ov.AsOf = ov.AsOf.UTC()
		ov.WindowStart = ov.AsOf.Add(-q.Duration)
		c, ws, now := q.Cohort, ov.WindowStart, ov.AsOf
		// Orders whose restaurant is in the cohort (all orders when NULL).
		const inCohort = `($1::uuid IS NULL OR o.restaurant_id IN (SELECT id FROM actors WHERE cohort_id = $1))`
		const riderInCohort = `($1::uuid IS NULL OR %s IN (SELECT id FROM actors WHERE cohort_id = $1))`
		var err error

		o := &ov.Orders
		if o.ActiveByStatus, err = groupCounts(ctx, tx, `
			SELECT o.status, count(*) FROM orders o
			WHERE o.status NOT IN ('DELIVERED','CANCELLED') AND `+inCohort+`
			GROUP BY o.status`, c); err != nil {
			return fmt.Errorf("active by status: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE o.status = 'PLACED' AND o.payment_status = 'PENDING'),
			       count(*) FILTER (WHERE o.status = 'PLACED' AND o.payment_status = 'PAID'),
			       extract(epoch FROM $2 - min(o.paid_at) FILTER (WHERE o.status = 'PLACED' AND o.payment_status = 'PAID'))::float8,
			       count(*) FILTER (WHERE o.status = 'READY' AND NOT x.assigned),
			       count(*) FILTER (WHERE o.status = 'READY' AND NOT x.assigned AND x.offered),
			       extract(epoch FROM $2 - min(o.ready_at) FILTER (WHERE o.status = 'READY' AND NOT x.assigned))::float8,
			       count(*) FILTER (WHERE $2 > o.promised_at)
			FROM orders o
			CROSS JOIN LATERAL (SELECT
				EXISTS (SELECT 1 FROM slot_claims sc WHERE sc.order_id = o.id AND sc.state = 'ASSIGNED') AS assigned,
				EXISTS (SELECT 1 FROM offers f WHERE f.order_id = o.id AND f.state = 'PENDING') AS offered) x
			WHERE o.status NOT IN ('DELIVERED','CANCELLED') AND `+inCohort, c, now).
			Scan(&o.UnpaidPlaced, &o.AwaitingAcceptance, &o.OldestAwaitingAccS, &o.ReadyUnassigned, &o.ReadyWithPendingOffer,
				&o.OldestReadyUnassignedS, &o.ActivePastPromise); err != nil {
			return fmt.Errorf("active details: %w", err)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM orders o WHERE o.created_at >= $2 AND `+inCohort, c, ws).Scan(&o.CreatedInWindow); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*), count(*) FILTER (WHERE o.delivered_at > o.promised_at)
			FROM orders o WHERE o.delivered_at >= $2 AND `+inCohort, c, ws).Scan(&o.DeliveredInWindow, &o.DeliveredLateInWindow); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM orders o WHERE o.cancelled_at >= $2 AND `+inCohort, c, ws).Scan(&o.CancelledInWindow); err != nil {
			return err
		}
		// Top reasons only (reasons may be caller-supplied text; bounded).
		if o.CancelReasonsInWindow, err = groupCounts(ctx, tx, `
			SELECT coalesce(o.cancel_reason, 'unspecified'), count(*) FROM orders o
			WHERE o.cancelled_at >= $2 AND `+inCohort+`
			GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 10`, c, ws); err != nil {
			return err
		}
		if o.PaymentByStatusInWindow, err = groupCounts(ctx, tx, `
			SELECT o.payment_status, count(*) FROM orders o WHERE o.created_at >= $2 AND `+inCohort+` GROUP BY 1`, c, ws); err != nil {
			return err
		}

		d := &ov.Dispatch
		if err := tx.QueryRow(ctx, `
			SELECT count(*),
			       percentile_cont(0.5) WITHIN GROUP (ORDER BY lat),
			       percentile_cont(0.9) WITHIN GROUP (ORDER BY lat),
			       percentile_cont(0.95) WITHIN GROUP (ORDER BY lat),
			       max(lat)
			FROM (SELECT extract(epoch FROM sc.assigned_at - o.ready_at)::float8 AS lat
			      FROM slot_claims sc JOIN orders o ON o.id = sc.order_id
			      WHERE sc.assigned_at >= $2 AND o.ready_at IS NOT NULL AND `+inCohort+`) t`, c, ws).
			Scan(&d.AssignmentsInWindow, &d.ReadyToAssignP50S, &d.ReadyToAssignP90S, &d.ReadyToAssignP95S, &d.ReadyToAssignMaxS); err != nil {
			return fmt.Errorf("dispatch latency: %w", err)
		}
		if d.OffersInWindow, err = groupCounts(ctx, tx, `
			SELECT f.state, count(*) FROM offers f JOIN orders o ON o.id = f.order_id
			WHERE f.created_at >= $2 AND `+inCohort+` GROUP BY 1`, c, ws); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM slot_claims sc JOIN orders o ON o.id = sc.order_id
			WHERE sc.release_reason = 'OFFLINE_REVOKED' AND sc.released_at >= $2 AND `+inCohort, c, ws).Scan(&d.OfflineRevokes); err != nil {
			return err
		}

		rc := &ov.Riders
		rIn := fmt.Sprintf(riderInCohort, "r.actor_id")
		if err := tx.QueryRow(ctx, `
			SELECT count(*), count(*) FILTER (WHERE r.service_enabled), coalesce(sum(r.capacity), 0)
			FROM riders r WHERE `+rIn, c).Scan(&rc.Total, &rc.ServiceEnabled, &rc.SlotsTotal); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE sc.state = 'RESERVED'), count(*) FILTER (WHERE sc.state = 'ASSIGNED')
			FROM slot_claims sc WHERE sc.state IN ('RESERVED','ASSIGNED') AND `+fmt.Sprintf(riderInCohort, "sc.rider_id"), c).Scan(&rc.SlotsReserved, &rc.SlotsAssigned); err != nil {
			return err
		}
		rc.SlotsFree = rc.SlotsTotal - rc.SlotsReserved - rc.SlotsAssigned
		rows, err := tx.Query(ctx, `
			SELECT n, count(*) FROM (
				SELECT (SELECT count(*) FROM slot_claims sc WHERE sc.rider_id = r.actor_id AND sc.state IN ('RESERVED','ASSIGNED')) AS n
				FROM riders r WHERE `+rIn+`) t
			GROUP BY n ORDER BY n`, c)
		if err != nil {
			return err
		}
		rc.Workload, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (readmodel.WorkloadBin, error) {
			var b readmodel.WorkloadBin
			err := r.Scan(&b.LiveClaims, &b.Riders)
			return b, err
		})
		if err != nil {
			return err
		}

		rows, err = tx.Query(ctx, `
			SELECT p.engine, coalesce(p.outcome, 'PENDING'), count(*)
			FROM route_proposals p JOIN orders o ON o.id = p.order_id
			WHERE p.created_at >= $2 AND `+inCohort+` GROUP BY 1, 2 ORDER BY 1, 2`, c, ws)
		if err != nil {
			return err
		}
		ov.Batching.Proposals, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (readmodel.ProposalCount, error) {
			var v readmodel.ProposalCount
			err := r.Scan(&v.Engine, &v.Outcome, &v.Count)
			return v, err
		})
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE coalesce(p.metrics->>'fallback', '') <> ''),
			       count(*) FILTER (WHERE p.metrics->>'matrix' = 'osrm'),
			       count(*) FILTER (WHERE p.metrics->>'matrix' IN ('heuristic', 'heuristic_fallback'))
			FROM route_proposals p JOIN orders o ON o.id = p.order_id
			WHERE p.created_at >= $2 AND `+inCohort, c, ws).
			Scan(&ov.Batching.EngineFallbacks, &ov.Batching.MatrixOSRM, &ov.Batching.MatrixHeuristic); err != nil {
			return err
		}

		if ov.Recovery.WakeEventsByState, err = groupCounts(ctx, tx, `
			SELECT w.state, count(*) FROM wake_events w
			WHERE w.created_at >= $2 AND `+fmt.Sprintf(riderInCohort, "w.rider_id")+` GROUP BY 1`, c, ws); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM wake_events w
			WHERE w.created_at >= $2 AND w.release_reason = 'RECONNECT' AND `+fmt.Sprintf(riderInCohort, "w.rider_id"), c, ws).
			Scan(&ov.Recovery.ReconnectWakes); err != nil {
			return err
		}

		// The durable job queue is global (refund jobs have no cohort).
		j := &ov.Jobs
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE state = 'QUEUED' AND run_at <= $1),
			       extract(epoch FROM $1 - min(run_at) FILTER (WHERE state = 'QUEUED' AND run_at <= $1))::float8,
			       count(*) FILTER (WHERE state = 'RUNNING'),
			       count(*) FILTER (WHERE state = 'QUEUED' AND attempts > 0)
			FROM dispatch_jobs WHERE state IN ('QUEUED','RUNNING')`, now).
			Scan(&j.DueNow, &j.OldestDueLagS, &j.Running, &j.Retrying); err != nil {
			return fmt.Errorf("jobs: %w", err)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM dispatch_jobs WHERE state = 'DEAD'`).Scan(&j.Dead); err != nil {
			return err
		}
		if j.DueByType, err = groupCounts(ctx, tx, `
			SELECT type, count(*) FROM dispatch_jobs WHERE state = 'QUEUED' AND run_at <= $1 GROUP BY 1`, now); err != nil {
			return err
		}
		return nil
	})
	return ov, err
}
