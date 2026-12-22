// Package testutil provides real-dependency fixtures for integration tests.
// Tests that use it are built with the `integration` tag and FAIL (never
// skip) when TEST_DATABASE_URL or TEST_REDIS_URL are missing.
package testutil

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"tomatolive/internal/infrastructure/postgres"
	"tomatolive/migrations"
)

func mustEnv(t testing.TB, k string) string {
	t.Helper()
	v := os.Getenv(k)
	if v == "" {
		t.Fatalf("%s is required for integration tests (see Makefile: make deps)", k)
	}
	return v
}

// FreshDB creates an empty database on the test server, applies all
// migrations from scratch, and drops it when the test ends.
func FreshDB(t testing.TB) (*pgxpool.Pool, string) {
	t.Helper()
	adminURL := mustEnv(t, "TEST_DATABASE_URL")
	pool, dsn := EmptyDB(t, adminURL)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := postgres.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("migrate fresh db: %v", err)
	}
	return pool, dsn
}

// EmptyDB creates an empty (unmigrated) database and returns a pool on it.
func EmptyDB(t testing.TB, adminURL string) (*pgxpool.Pool, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := "tomato_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect admin db: %v", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create db: %v", err)
	}
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dsn := u.String()
	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		a, err := pgx.Connect(c, adminURL)
		if err != nil {
			return
		}
		defer a.Close(c)
		_, _ = a.Exec(c, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	return pool, dsn
}

// Redis returns a client on the test Redis database. Tests use unique keys
// (cohort/rider UUIDs) and never flush shared state.
func Redis(t testing.TB) *redis.Client {
	t.Helper()
	opt, err := redis.ParseURL(mustEnv(t, "TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	c := redis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Ping(ctx).Err(); err != nil {
		t.Fatalf("redis ping: %v", err)
	}
	pol, err := c.ConfigGet(ctx, "maxmemory-policy").Result()
	if err != nil || pol["maxmemory-policy"] != "noeviction" {
		t.Fatalf("test redis must run with maxmemory-policy=noeviction, got %v (%v)", pol, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// Count runs a SELECT count(*) style query and returns the integer.
func Count(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

// Describe formats a value for failure messages.
func Describe(v any) string { return fmt.Sprintf("%+v", v) }
