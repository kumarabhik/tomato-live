//go:build integration

// Package integration exercises the HTTP stack wired to real PostgreSQL and
// Redis, the same way cmd/tomato composes it.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"tomatolive/api"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/application/eval"
	"tomatolive/internal/infrastructure/postgres"
	redisx "tomatolive/internal/infrastructure/redis"
	"tomatolive/internal/testutil"
	httpapi "tomatolive/internal/transport/http"
)

var jwtKey = []byte("integration-test-jwt-key-0123456789abcdef")

type stack struct {
	srv    *httptest.Server
	pool   *pgxpool.Pool
	rdb    *redis.Client
	tokens *auth.Tokens
	auth   *auth.Service
}

type stackOpts struct {
	evalMode bool
	presence eval.Presence // override (failure injection); default real Redis
}

func newStack(t *testing.T, o stackOpts) *stack {
	t.Helper()
	pool, _ := testutil.FreshDB(t)
	rdb := testutil.Redis(t)
	tokens, err := auth.NewTokens(jwtKey, "tomato-live", "tomato-live-api")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	authSvc := &auth.Service{Tokens: tokens, Store: &postgres.ActorStore{Pool: pool}, TTL: time.Hour}
	var es *eval.Service
	if o.evalMode {
		pres := o.presence
		if pres == nil {
			pres = &redisx.Presence{Client: rdb}
		}
		es = &eval.Service{Store: &postgres.EvalStore{Pool: pool}, Presence: pres, Tokens: tokens, TokenTTL: time.Hour, Log: log}
	}
	h, _ := httpapi.New(httpapi.Deps{
		Log: log, Auth: authSvc, Eval: es, EvalMode: o.evalMode,
		Postgres:       httpapi.PingFunc(pool.Ping),
		Redis:          httpapi.PingFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() }),
		OpenAPI:        api.OpenAPI,
		MaxBodyBytes:   1 << 20,
		RequestTimeout: 30 * time.Second,
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &stack{srv: srv, pool: pool, rdb: rdb, tokens: tokens, auth: authSvc}
}

type resp struct {
	status int
	body   []byte
	header http.Header
}

func (s *stack) call(t *testing.T, method, path, token string, body any) resp {
	t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = bytes.NewReader([]byte(b))
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, s.srv.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, body: b, header: res.Header}
}

func errCode(t *testing.T, r resp) string {
	t.Helper()
	var e httpapi.ErrorBody
	if err := json.Unmarshal(r.body, &e); err != nil || e.Error.RequestID == "" {
		t.Fatalf("not an error envelope (%d): %s", r.status, r.body)
	}
	return e.Error.Code
}

func expect(t *testing.T, r resp, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("want %d got %d: %s", status, r.status, r.body)
	}
	if code != "" {
		if got := errCode(t, r); got != code {
			t.Fatalf("want code %s got %s", code, got)
		}
	}
}
