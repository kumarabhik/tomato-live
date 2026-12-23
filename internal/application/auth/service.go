package auth

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"tomatolive/internal/application/apperr"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	ID   uuid.UUID
	Role Role
	// CohortID is the actor's eval cohort (nil for normal-mode actors). It
	// selects the rider's location scope server-side.
	CohortID *uuid.UUID
	// SessionEpoch is set for session-aware rider tokens only.
	SessionEpoch *int64
	// TokenVersion is the verified token version (needed to re-issue).
	TokenVersion int
	// ExpiresAt is the verified token expiry (zero if the token had none);
	// long-lived streams end when it stops authenticating (ExpiresAt +
	// ClockLeeway, design §11).
	ExpiresAt time.Time
}

// ActorRecord is the authority for whether a token is still acceptable.
type ActorRecord struct {
	ID           uuid.UUID
	Role         Role
	Enabled      bool
	TokenVersion int
	PasswordHash string // empty for seeded actors without login
	CohortID     *uuid.UUID
}

// ActorStore is the persistence port used by Service.
type ActorStore interface {
	GetActor(ctx context.Context, id uuid.UUID) (ActorRecord, error)
	FindByUsername(ctx context.Context, username string) (ActorRecord, error)
	UpsertAdmin(ctx context.Context, id uuid.UUID, username, passwordHash string) (uuid.UUID, error)
}

// ErrNotFound is returned by ActorStore for unknown actors.
var ErrNotFound = errors.New("actor not found")

// ErrBadCredentials is returned by Login for any credential failure.
var ErrBadCredentials = errors.New("invalid credentials")

const bcryptCost = 12

// dummyHash equalises login timing for unknown usernames.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("tomato-live-dummy-password"), bcryptCost)

// bcryptSlots bounds concurrent password comparisons to GOMAXPROCS-1 (at
// least 1). Measured in batch 9 (artifacts/P5/batch-09/p4-hardening): with 2
// CPUs, 60 concurrent failed logins delayed an unrelated short task by p99
// 36 ms unbounded (and with a bound of 2) but < 1 ms with a bound of 1.
var bcryptSlots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)-1))

// ErrLoginBusy: the login waited for a bcrypt slot until its request ended.
var ErrLoginBusy = apperr.New(apperr.KindUnavailable, "LOGIN_BUSY", "Too many concurrent logins; retry shortly.")

// Service resolves principals and performs login and provisioning.
type Service struct {
	Tokens *Tokens
	Store  ActorStore
	TTL    time.Duration
}

// Authenticate verifies a bearer token and confirms the actor still exists,
// is enabled, has the token's role and the current token version.
func (s *Service) Authenticate(ctx context.Context, bearer string) (Principal, error) {
	id, c, err := s.Tokens.Verify(bearer)
	if err != nil {
		return Principal{}, ErrInvalidToken
	}
	a, err := s.Store.GetActor(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrInvalidToken
	}
	if err != nil {
		return Principal{}, fmt.Errorf("load actor: %w", err)
	}
	if !a.Enabled || a.Role != c.Role || a.TokenVersion != c.TokenVersion {
		return Principal{}, ErrInvalidToken
	}
	var exp time.Time
	if c.ExpiresAt != nil {
		exp = c.ExpiresAt.Time
	}
	return Principal{ID: id, Role: a.Role, CohortID: a.CohortID, SessionEpoch: c.SessionEpoch, TokenVersion: c.TokenVersion, ExpiresAt: exp}, nil
}

// Revalidate re-checks an already authenticated principal against the
// current actor record (enabled, role, token version), for long-lived
// requests such as tracking streams: a disabled actor or a token-version bump
// revokes access without waiting for token expiry. It returns ErrInvalidToken
// when access is revoked and a wrapped error when the store is unavailable.
func (s *Service) Revalidate(ctx context.Context, p Principal) error {
	a, err := s.Store.GetActor(ctx, p.ID)
	if errors.Is(err, ErrNotFound) {
		return ErrInvalidToken
	}
	if err != nil {
		return fmt.Errorf("load actor: %w", err)
	}
	if !a.Enabled || a.Role != p.Role || a.TokenVersion != p.TokenVersion {
		return ErrInvalidToken
	}
	return nil
}

// LoginResult is returned by Login.
type LoginResult struct {
	Token     string
	ExpiresAt time.Time
	ActorID   uuid.UUID
	Role      Role
}

// Login authenticates a provisioned actor by username and password.
func (s *Service) Login(ctx context.Context, username, password string) (LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" || len(password) > 72 {
		return LoginResult{}, ErrBadCredentials
	}
	a, err := s.Store.FindByUsername(ctx, username)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return LoginResult{}, err
	}
	hash := dummyHash
	if err == nil && a.PasswordHash != "" {
		hash = []byte(a.PasswordHash)
	}
	// Bounded bcrypt (batch 9 P4 hardening, ADR D39): at most
	// GOMAXPROCS-1 comparisons run at once, so a login flood cannot occupy
	// every CPU and starve location pings, dispatch and the rate limiter's
	// Redis deadline. A waiting login that outlives its request gets 503.
	select {
	case bcryptSlots <- struct{}{}:
	case <-ctx.Done():
		return LoginResult{}, ErrLoginBusy
	}
	cmpErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	<-bcryptSlots
	if err != nil || a.PasswordHash == "" || cmpErr != nil || !a.Enabled {
		return LoginResult{}, ErrBadCredentials
	}
	tok, exp, ierr := s.Tokens.Issue(a.ID, a.Role, a.TokenVersion, s.TTL)
	if ierr != nil {
		return LoginResult{}, ierr
	}
	return LoginResult{Token: tok, ExpiresAt: exp, ActorID: a.ID, Role: a.Role}, nil
}

// ProvisionAdmin creates or resets the password of an admin. It is invoked
// only from the operator CLI, never over HTTP.
func (s *Service) ProvisionAdmin(ctx context.Context, username, password string) (uuid.UUID, error) {
	username = strings.TrimSpace(username)
	if len(username) < 3 || len(username) > 64 {
		return uuid.Nil, errors.New("username must be 3..64 characters")
	}
	if len(password) < 12 || len(password) > 72 {
		return uuid.Nil, errors.New("admin password must be 12..72 bytes")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return uuid.Nil, err
	}
	return s.Store.UpsertAdmin(ctx, uuid.New(), username, string(h))
}
