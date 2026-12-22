// Package postgres is the PostgreSQL adapter: pool, migrations, repositories.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/observability"
)

// Open creates a pool with bounded size and conservative statement/lock
// timeouts so no request can hold locks indefinitely.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := PoolConfig(url)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return pool, nil
}

// DefaultMaxConns is the pool size used when DATABASE_URL does not set
// pool_max_conns. pgxpool's own default is max(4, NumCPU), which silently
// capped the API at 6 connections on a 6-CPU host (P3 batch 7 evidence:
// tomato_db_pool_empty_acquire_total).
const DefaultMaxConns = 20

// PoolConfig parses DATABASE_URL and applies the pool size, timeouts and
// tracer. An explicit pool_max_conns in the URL always wins.
func PoolConfig(url string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if !strings.Contains(url, "pool_max_conns=") {
		cfg.MaxConns = DefaultMaxConns
	}
	cfg.MaxConnIdleTime = 5 * time.Minute
	rp := cfg.ConnConfig.RuntimeParams
	if _, ok := rp["statement_timeout"]; !ok {
		rp["statement_timeout"] = "10000"
	}
	if _, ok := rp["lock_timeout"]; !ok {
		rp["lock_timeout"] = "5000"
	}
	if _, ok := rp["idle_in_transaction_session_timeout"]; !ok {
		rp["idle_in_transaction_session_timeout"] = "30000"
	}
	rp["timezone"] = "UTC"
	// Counts failed statements by error class (deadlock, lock timeout, ...);
	// never records statement text or arguments.
	cfg.ConnConfig.Tracer = observability.PGTracer{}
	return cfg, nil
}

// SQLState returns the PostgreSQL error code, or "".
func SQLState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// IsUniqueViolation reports a 23505 error, optionally for a named constraint.
func IsUniqueViolation(err error, constraint string) bool {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23505" {
		return false
	}
	return constraint == "" || pe.ConstraintName == constraint
}
