package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tomatolive/internal/application/dispatch"
	"tomatolive/internal/domain/batch"
	"tomatolive/internal/domain/geo"
)

// Optional route-aware batching (FEATURE_BATCHING, P5-02, ADR D38).
//
// Fence: every route_stops mutation runs under the rider row lock and bumps
// riders.route_version (appendStops, endOrderStops, applyProposal). So a
// proposal computed on base_route_version is still exact iff the version is
// unchanged while the rider row is locked. This is what lets the accept
// transaction revalidate other orders' stops without locking those orders
// (which the universal lock order forbids after the rider lock).

// BatchContext reads the new order and each rider's plan in one REPEATABLE
// READ snapshot so a route_version always belongs to its stops (hints only;
// the transactions revalidate).
func (s *DispatchStore) BatchContext(ctx context.Context, orderID uuid.UUID, riders []uuid.UUID) (dispatch.NewOrderInfo, map[uuid.UUID]dispatch.RiderPlan, error) {
	var nw dispatch.NewOrderInfo
	plans := make(map[uuid.UUID]dispatch.RiderPlan, len(riders))
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, promised_at, ready_at FROM orders WHERE id=$1`, orderID).
			Scan(&nw.Pickup.Lat, &nw.Pickup.Lng, &nw.Dropoff.Lat, &nw.Dropoff.Lng, &nw.Promise, &nw.ReadyAt); err != nil {
			return fmt.Errorf("batch order: %w", err)
		}
		rows, err := tx.Query(ctx, `
			SELECT r.actor_id, r.route_version,
			       r.capacity - (SELECT count(*) FROM slot_claims c WHERE c.rider_id = r.actor_id AND c.state = 'RESERVED')
			FROM riders r WHERE r.actor_id = ANY($1)`, riders)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			var p dispatch.RiderPlan
			if err := rows.Scan(&id, &p.RouteVersion, &p.Capacity); err != nil {
				rows.Close()
				return err
			}
			p.Orders = map[uuid.UUID]dispatch.OrderCommit{}
			plans[id] = p
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		srows, err := tx.Query(ctx, `
			SELECT s.rider_id, s.id, s.order_id, s.type, s.lat, s.lng, o.promised_at, o.ready_at, o.status
			FROM route_stops s JOIN orders o ON o.id = s.order_id
			WHERE s.rider_id = ANY($1) AND s.active
			ORDER BY s.rider_id, s.position`, riders)
		if err != nil {
			return err
		}
		defer srows.Close()
		for srows.Next() {
			var rider uuid.UUID
			var st dispatch.PlanStop
			var typ, status string
			var oc dispatch.OrderCommit
			if err := srows.Scan(&rider, &st.ID, &st.OrderID, &typ, &st.Point.Lat, &st.Point.Lng, &oc.Promise, &oc.ReadyAt, &status); err != nil {
				return err
			}
			st.Kind = batch.Kind(typ)
			p := plans[rider]
			p.Stops = append(p.Stops, st)
			oc.PickedUp = status == "PICKED_UP"
			p.Orders[st.OrderID] = oc
			plans[rider] = p
		}
		return srows.Err()
	})
	if err != nil {
		return nw, nil, err
	}
	// A picked-up order must have no pickup stop; an unpicked one must have
	// both. Anything else is a plan the planner must not see: drop the rider
	// (it keeps its baseline position and gets no proposal).
	for id, p := range plans {
		n := map[uuid.UUID]int{}
		bad := false
		for _, st := range p.Stops {
			n[st.OrderID]++
			if st.Kind == batch.Pickup && p.Orders[st.OrderID].PickedUp {
				bad = true
			}
		}
		for oid, c := range n {
			want := 2
			if p.Orders[oid].PickedUp {
				want = 1
			}
			if c != want {
				bad = true
			}
		}
		if bad {
			delete(plans, id)
		}
	}
	return nw, plans, nil
}

// riderRouteVersion reads the version of a rider whose row the caller holds.
func riderRouteVersion(ctx context.Context, tx pgx.Tx, riderID uuid.UUID) (int64, error) {
	var v int64
	err := tx.QueryRow(ctx, `SELECT route_version FROM riders WHERE actor_id=$1`, riderID).Scan(&v)
	return v, err
}

// insertProposal stores the offer's proposal (reservation transaction, after
// the offer row exists).
func insertProposal(ctx context.Context, tx pgx.Tx, offerID, orderID, riderID uuid.UUID, p *dispatch.Proposal) error {
	seq, err := json.Marshal(p.Stops)
	if err != nil {
		return err
	}
	metrics, err := json.Marshal(p.Metrics)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO route_proposals (offer_id, order_id, rider_id, base_route_version, sequence, engine, metrics)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, offerID, orderID, riderID, p.BaseRouteVersion, seq, p.Engine, metrics)
	return err
}

// planOutcome reports what the accept transaction did with the plan.
type planOutcome struct {
	Outcome     string // BASELINE (no proposal), APPLIED, STALE_FIFO, INVALID_FIFO
	StopsBefore int    // stops of other orders before this order's dropoff
	Engine      string
}

// placeAssignmentStops writes the accepted order's stops (lock level 5; the
// caller holds the order, rider, slot, offer and claim locks). Without a
// proposal this is the baseline FIFO append. With one, the proposal is
// applied only if the rider's route_version still equals its base version
// and its existing stops are exactly the rider's active stops; otherwise the
// baseline FIFO append is used and the reason recorded. Either way the
// route_version is bumped once.
func placeAssignmentStops(ctx context.Context, tx pgx.Tx, riderID, orderID, claimID, offerID uuid.UUID, pickup, dropoff geo.Point) (planOutcome, error) {
	var base int64
	var raw []byte
	var engine string
	err := tx.QueryRow(ctx, `SELECT base_route_version, sequence, engine FROM route_proposals WHERE offer_id=$1 FOR UPDATE`, offerID).
		Scan(&base, &raw, &engine)
	if errors.Is(err, pgx.ErrNoRows) {
		return planOutcome{Outcome: "BASELINE"}, appendStops(ctx, tx, riderID, orderID, claimID, pickup, dropoff)
	}
	if err != nil {
		return planOutcome{}, fmt.Errorf("read proposal: %w", err)
	}
	out := planOutcome{Engine: engine}
	cur, err := riderRouteVersion(ctx, tx, riderID)
	if err != nil {
		return out, err
	}
	var seq []dispatch.ProposalStop
	valid := json.Unmarshal(raw, &seq) == nil
	if cur != base {
		out.Outcome = "STALE_FIFO"
	} else if !valid {
		out.Outcome = "INVALID_FIFO"
	} else if ok, err := applyProposal(ctx, tx, riderID, orderID, claimID, pickup, dropoff, seq); err != nil {
		return out, err
	} else if ok {
		out.Outcome = "APPLIED"
		for _, st := range seq {
			if st.OrderID == orderID && st.Kind == string(batch.Dropoff) {
				break
			}
			if st.OrderID != orderID {
				out.StopsBefore++
			}
		}
	} else {
		out.Outcome = "INVALID_FIFO"
	}
	if out.Outcome != "APPLIED" {
		if err := appendStops(ctx, tx, riderID, orderID, claimID, pickup, dropoff); err != nil {
			return out, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE route_proposals SET outcome=$2, decided_at=clock_timestamp() WHERE offer_id=$1 AND outcome IS NULL`,
		offerID, out.Outcome); err != nil {
		return out, fmt.Errorf("decide proposal: %w", err)
	}
	return out, nil
}

// applyProposal rewrites the rider's active stop positions to the proposed
// sequence and inserts the new order's two stops. It returns false (and
// changes nothing) unless the proposal's existing stops are exactly the
// rider's active stops, the new order appears exactly as PICKUP before
// DROPOFF, and every other order keeps pickup before dropoff.
func applyProposal(ctx context.Context, tx pgx.Tx, riderID, orderID, claimID uuid.UUID, pickup, dropoff geo.Point, seq []dispatch.ProposalStop) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT id, order_id, type FROM route_stops WHERE rider_id=$1 AND active`, riderID)
	if err != nil {
		return false, err
	}
	type stopKey struct {
		order uuid.UUID
		kind  string
	}
	active := map[uuid.UUID]stopKey{}
	for rows.Next() {
		var id uuid.UUID
		var k stopKey
		if err := rows.Scan(&id, &k.order, &k.kind); err != nil {
			rows.Close()
			return false, err
		}
		active[id] = k
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if len(seq) != len(active)+2 {
		return false, nil
	}
	seen := map[uuid.UUID]bool{}
	pos := map[stopKey]int{}
	newP, newD := -1, -1
	for i, st := range seq {
		if st.New {
			if st.OrderID != orderID || st.StopID != nil {
				return false, nil
			}
			switch st.Kind {
			case string(batch.Pickup):
				if newP >= 0 {
					return false, nil
				}
				newP = i
			case string(batch.Dropoff):
				if newD >= 0 {
					return false, nil
				}
				newD = i
			default:
				return false, nil
			}
			continue
		}
		if st.StopID == nil || seen[*st.StopID] {
			return false, nil
		}
		k, ok := active[*st.StopID]
		if !ok || k.order != st.OrderID || k.kind != st.Kind {
			return false, nil
		}
		seen[*st.StopID] = true
		pos[k] = i
	}
	if newP < 0 || newD < 0 || newP > newD || len(seen) != len(active) {
		return false, nil
	}
	for k, i := range pos {
		if k.kind == string(batch.Dropoff) {
			if p, ok := pos[stopKey{k.order, string(batch.Pickup)}]; ok && p > i {
				return false, nil
			}
		}
	}
	for i, st := range seq {
		if st.New {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE route_stops SET position=$2 WHERE id=$1 AND rider_id=$3 AND active`, *st.StopID, i, riderID); err != nil {
			return false, fmt.Errorf("reposition stop: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO route_stops (id, rider_id, order_id, claim_id, type, position, lat, lng)
		VALUES ($1, $3, $4, $5, 'PICKUP',  $6, $8, $9),
		       ($2, $3, $4, $5, 'DROPOFF', $7, $10, $11)`,
		uuid.New(), uuid.New(), riderID, orderID, claimID, newP, newD, pickup.Lat, pickup.Lng, dropoff.Lat, dropoff.Lng); err != nil {
		return false, fmt.Errorf("insert proposed stops: %w", err)
	}
	return true, bumpRouteVersion(ctx, tx, riderID)
}
