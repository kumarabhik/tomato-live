package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/eval"
)

// EvalStore implements eval.Store.
type EvalStore struct{ Pool *pgxpool.Pool }

// CreateCohort inserts the cohort and all its actors, role rows and capacity
// slots in one transaction, leaving the cohort SEEDING.
func (s *EvalStore) CreateCohort(ctx context.Context, c eval.Cohort) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var capacity *int
		if c.Capacity > 0 {
			capacity = &c.Capacity
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO eval_cohorts (id, near_lat, near_lng, rider_count, restaurant_count, customer_count, rider_capacity)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			c.ID, c.Near.Lat, c.Near.Lng, len(c.Riders), len(c.Restaurants), len(c.Customers), capacity); err != nil {
			return err
		}
		var actors [][]any
		for _, r := range c.Riders {
			actors = append(actors, []any{r.ID, "rider", c.ID})
		}
		for _, r := range c.Restaurants {
			actors = append(actors, []any{r.ID, "restaurant", c.ID})
		}
		for _, cu := range c.Customers {
			actors = append(actors, []any{cu.ID, "customer", c.ID})
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"actors"}, []string{"id", "role", "cohort_id"}, pgx.CopyFromRows(actors)); err != nil {
			return err
		}
		riders := make([][]any, 0, len(c.Riders))
		var slots [][]any
		for _, r := range c.Riders {
			riders = append(riders, []any{r.ID, r.Capacity, r.Position.Lat, r.Position.Lng})
			for n := 1; n <= r.Capacity; n++ {
				slots = append(slots, []any{r.ID, n})
			}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"riders"}, []string{"actor_id", "capacity", "seed_lat", "seed_lng"}, pgx.CopyFromRows(riders)); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"rider_slots"}, []string{"rider_id", "slot_no"}, pgx.CopyFromRows(slots)); err != nil {
			return err
		}
		rest := make([][]any, 0, len(c.Restaurants))
		for _, r := range c.Restaurants {
			rest = append(rest, []any{r.ID, r.Name, r.Pickup.Lat, r.Pickup.Lng})
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"restaurants"}, []string{"actor_id", "name", "pickup_lat", "pickup_lng"}, pgx.CopyFromRows(rest)); err != nil {
			return err
		}
		cust := make([][]any, 0, len(c.Customers))
		for _, cu := range c.Customers {
			cust = append(cust, []any{cu.ID, cu.Dropoff.Lat, cu.Dropoff.Lng})
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"customers"}, []string{"actor_id", "default_dropoff_lat", "default_dropoff_lng"}, pgx.CopyFromRows(cust))
		return err
	})
}

// MarkReady transitions SEEDING -> READY exactly once.
func (s *EvalStore) MarkReady(ctx context.Context, id uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE eval_cohorts SET status='READY' WHERE id=$1 AND status='SEEDING'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("cohort not in SEEDING state")
	}
	return nil
}

// Discard deletes a cohort that never became READY; actors and their role
// rows/slots cascade. Seeded actors have no orders at this point.
func (s *EvalStore) Discard(ctx context.Context, id uuid.UUID) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM eval_cohorts WHERE id=$1 AND status <> 'READY'`, id)
	return err
}
