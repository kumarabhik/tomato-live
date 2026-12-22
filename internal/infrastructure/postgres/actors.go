package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/auth"
)

// ActorStore implements auth.ActorStore.
type ActorStore struct{ Pool *pgxpool.Pool }

func scanActor(row pgx.Row) (auth.ActorRecord, error) {
	var a auth.ActorRecord
	var role string
	var hash *string
	err := row.Scan(&a.ID, &role, &a.Enabled, &a.TokenVersion, &hash, &a.CohortID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ActorRecord{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.ActorRecord{}, err
	}
	a.Role = auth.Role(role)
	if hash != nil {
		a.PasswordHash = *hash
	}
	return a, nil
}

// GetActor loads an actor by id. Actors in a cohort that never became READY
// are treated as nonexistent so a half-seeded token can never authenticate.
func (s *ActorStore) GetActor(ctx context.Context, id uuid.UUID) (auth.ActorRecord, error) {
	return scanActor(s.Pool.QueryRow(ctx, `
		SELECT a.id, a.role, a.enabled AND (c.id IS NULL OR c.status = 'READY'), a.token_version, a.password_hash, a.cohort_id
		FROM actors a LEFT JOIN eval_cohorts c ON c.id = a.cohort_id
		WHERE a.id = $1`, id))
}

// FindByUsername loads a provisioned (login-capable) actor.
func (s *ActorStore) FindByUsername(ctx context.Context, username string) (auth.ActorRecord, error) {
	return scanActor(s.Pool.QueryRow(ctx, `
		SELECT id, role, enabled, token_version, password_hash, cohort_id FROM actors WHERE username = $1`, username))
}

// UpsertAdmin creates an admin, or resets an existing admin's password and
// bumps its token version (invalidating outstanding tokens). It refuses to
// convert a non-admin username into an admin.
func (s *ActorStore) UpsertAdmin(ctx context.Context, id uuid.UUID, username, hash string) (uuid.UUID, error) {
	var out uuid.UUID
	var role string
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO actors (id, role, username, password_hash)
		VALUES ($1, 'admin', $2, $3)
		ON CONFLICT (username) DO UPDATE
		  SET password_hash = EXCLUDED.password_hash,
		      token_version = actors.token_version + 1
		  WHERE actors.role = 'admin'
		RETURNING id, role`, id, username, hash).Scan(&out, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, errors.New("username belongs to a non-admin actor")
	}
	return out, err
}
