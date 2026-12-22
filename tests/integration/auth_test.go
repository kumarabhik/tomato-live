//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"testing"

	"tomatolive/internal/application/eval"
	"tomatolive/internal/infrastructure/postgres"
)

type evalStore struct{ s *stack }

func (e *evalStore) create(ctx context.Context, c eval.Cohort) error {
	return (&postgres.EvalStore{Pool: e.s.pool}).CreateCohort(ctx, c)
}

// P0-06: operator-provisioned admin logs in over HTTP; reprovisioning rotates
// the token version; non-admin usernames cannot be escalated; there is no
// public account creation.
func TestAdminProvisionAndLogin(t *testing.T) {
	s := newStack(t, stackOpts{})
	ctx := context.Background()
	const pw1, pw2 = "first-strong-password", "second-strong-password"
	id, err := s.auth.ProvisionAdmin(ctx, "ops-admin", pw1)
	if err != nil {
		t.Fatal(err)
	}
	r := s.call(t, "POST", "/api/auth/login", "", map[string]string{"username": "ops-admin", "password": pw1})
	if r.status != 200 {
		t.Fatalf("login: %d %s", r.status, r.body)
	}
	var lr struct {
		Token, Role, TokenType string
		ActorID                string `json:"actor_id"`
	}
	_ = json.Unmarshal(r.body, &lr)
	if lr.Role != "admin" || lr.ActorID != id.String() {
		t.Fatalf("login response %s", r.body)
	}
	if p, err := s.auth.Authenticate(ctx, lr.Token); err != nil || p.Role != "admin" {
		t.Fatalf("admin token: %v", err)
	}
	expect(t, s.call(t, "POST", "/api/auth/login", "", map[string]string{"username": "ops-admin", "password": "wrong-password-xx"}), 401, "INVALID_CREDENTIALS")
	expect(t, s.call(t, "POST", "/api/auth/login", "", map[string]string{"username": "nobody", "password": pw1}), 401, "INVALID_CREDENTIALS")

	// Reprovision: password changes, old token is revoked via token_version.
	if _, err := s.auth.ProvisionAdmin(ctx, "ops-admin", pw2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.auth.Authenticate(ctx, lr.Token); err == nil {
		t.Fatal("old admin token must be rejected after reprovisioning")
	}
	expect(t, s.call(t, "POST", "/api/auth/login", "", map[string]string{"username": "ops-admin", "password": pw1}), 401, "INVALID_CREDENTIALS")
	if r := s.call(t, "POST", "/api/auth/login", "", map[string]string{"username": "ops-admin", "password": pw2}); r.status != 200 {
		t.Fatalf("new password login: %d", r.status)
	}

	// Weak admin passwords are refused at provisioning.
	if _, err := s.auth.ProvisionAdmin(ctx, "weak-admin", "short"); err == nil {
		t.Fatal("weak password accepted")
	}
	// A non-admin with a username cannot be turned into an admin.
	if _, err := s.pool.Exec(ctx, `INSERT INTO actors(id, role, username, password_hash) VALUES (gen_random_uuid(),'customer','cust-user','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.auth.ProvisionAdmin(ctx, "cust-user", pw1); err == nil {
		t.Fatal("non-admin escalated to admin")
	}
	var role string
	_ = s.pool.QueryRow(ctx, `SELECT role FROM actors WHERE username='cust-user'`).Scan(&role)
	if role != "customer" {
		t.Fatalf("role changed to %s", role)
	}
}
