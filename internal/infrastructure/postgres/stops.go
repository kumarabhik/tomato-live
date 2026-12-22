package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tomatolive/internal/domain/geo"
)

// Rider-owned baseline stop plan (design §10, D19, I17). Every function here
// is lock level 5: the caller already holds the order row and the rider row,
// so all plan mutations of one rider serialize on that rider lock. Each
// mutation bumps riders.route_version once.

// appendStops appends the order's PICKUP then DROPOFF after the rider's
// current active stops (baseline FIFO plan; pickup before dropoff).
func appendStops(ctx context.Context, tx pgx.Tx, riderID, orderID, claimID uuid.UUID, pickup, dropoff geo.Point) error {
	var next int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), -1) + 1 FROM route_stops WHERE rider_id=$1 AND active`, riderID).Scan(&next); err != nil {
		return fmt.Errorf("next stop position: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO route_stops (id, rider_id, order_id, claim_id, type, position, lat, lng)
		VALUES ($1, $3, $4, $5, 'PICKUP',  $6,     $7,  $8),
		       ($2, $3, $4, $5, 'DROPOFF', $6 + 1, $9, $10)`,
		uuid.New(), uuid.New(), riderID, orderID, claimID, next, pickup.Lat, pickup.Lng, dropoff.Lat, dropoff.Lng); err != nil {
		return fmt.Errorf("insert stops: %w", err)
	}
	return bumpRouteVersion(ctx, tx, riderID)
}

// endOrderStops deactivates the order's active stops of the given type (all
// types when typ is empty) with a reason, renumbers the rider's remaining
// active stops 0..n-1 in their existing order and bumps the route version if
// anything changed. Returns the number of stops ended.
func endOrderStops(ctx context.Context, tx pgx.Tx, riderID, orderID uuid.UUID, typ, reason string) (int64, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE route_stops SET active=false, completed_at=clock_timestamp(), end_reason=$4
		WHERE rider_id=$1 AND order_id=$2 AND active AND ($3 = '' OR type = $3)`, riderID, orderID, typ, reason)
	if err != nil {
		return 0, fmt.Errorf("end stops: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE route_stops s SET position = r.rn - 1
		FROM (SELECT id, row_number() OVER (ORDER BY position, created_at, id) AS rn
		      FROM route_stops WHERE rider_id=$1 AND active) r
		WHERE s.id = r.id AND s.position <> r.rn - 1`, riderID); err != nil {
		return 0, fmt.Errorf("renumber stops: %w", err)
	}
	return tag.RowsAffected(), bumpRouteVersion(ctx, tx, riderID)
}

func bumpRouteVersion(ctx context.Context, tx pgx.Tx, riderID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE riders SET route_version = route_version + 1 WHERE actor_id=$1`, riderID); err != nil {
		return fmt.Errorf("bump route_version: %w", err)
	}
	return nil
}
