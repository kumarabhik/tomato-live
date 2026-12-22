package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

func pgCode(err error) (code, constraint string) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code, pe.ConstraintName
	}
	return "", ""
}

// isLockTimeout reports lock_timeout expiry (55P03 lock_not_available).
func isLockTimeout(err error) bool {
	c, _ := pgCode(err)
	return c == "55P03"
}

// uniqueViolation returns the violated constraint for a 23505 error.
func uniqueViolation(err error) (string, bool) {
	c, name := pgCode(err)
	return name, c == "23505"
}

// isTransient reports deadlock / serialization failures worth retrying.
func isTransient(err error) bool {
	c, _ := pgCode(err)
	return c == "40P01" || c == "40001"
}
