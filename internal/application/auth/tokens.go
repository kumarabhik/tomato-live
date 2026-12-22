// Package auth implements identity: fixed-algorithm JWTs, login for
// provisioned actors, admin provisioning and request principal resolution.
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Role is an actor role; JWTs carry exactly one.
type Role string

const (
	RoleCustomer   Role = "customer"
	RoleRestaurant Role = "restaurant"
	RoleRider      Role = "rider"
	RoleAdmin      Role = "admin"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	switch r {
	case RoleCustomer, RoleRestaurant, RoleRider, RoleAdmin:
		return true
	}
	return false
}

// signingMethod is fixed; tokens with any other alg are rejected.
var signingMethod = jwt.SigningMethodHS256

// ErrInvalidToken covers every verification failure; callers map it to 401
// without revealing which check failed.
var ErrInvalidToken = errors.New("invalid token")

// Claims are the registered claims plus role and token version.
type Claims struct {
	Role         Role `json:"role"`
	TokenVersion int  `json:"tv"`
	jwt.RegisteredClaims
}

// Tokens issues and verifies JWTs with a fixed algorithm, issuer and audience.
type Tokens struct {
	key      []byte
	issuer   string
	audience string
	now      func() time.Time
}

// NewTokens returns a Tokens. key must be at least 32 bytes.
func NewTokens(key []byte, issuer, audience string) (*Tokens, error) {
	if len(key) < 32 {
		return nil, errors.New("jwt key must be at least 32 bytes")
	}
	return &Tokens{key: append([]byte(nil), key...), issuer: issuer, audience: audience, now: time.Now}, nil
}

// Issue signs a token for actor id with role and token version.
func (t *Tokens) Issue(id uuid.UUID, role Role, tokenVersion int, ttl time.Duration) (string, time.Time, error) {
	if !role.Valid() {
		return "", time.Time{}, fmt.Errorf("invalid role %q", role)
	}
	now := t.now().UTC().Truncate(time.Second)
	exp := now.Add(ttl)
	c := Claims{
		Role:         role,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    t.issuer,
			Subject:   id.String(),
			Audience:  jwt.ClaimStrings{t.audience},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        uuid.NewString(),
		},
	}
	s, err := jwt.NewWithClaims(signingMethod, c).SignedString(t.key)
	return s, exp, err
}

// Verify checks signature, algorithm, issuer, audience, expiry, subject and
// role. It does not consult the database (see Service.Authenticate).
func (t *Tokens) Verify(token string) (uuid.UUID, Claims, error) {
	var c Claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return t.key, nil },
		jwt.WithValidMethods([]string{signingMethod.Alg()}),
		jwt.WithIssuer(t.issuer),
		jwt.WithAudience(t.audience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(30*time.Second),
		jwt.WithTimeFunc(t.now),
	)
	if err != nil {
		return uuid.Nil, Claims{}, ErrInvalidToken
	}
	id, err := uuid.Parse(c.Subject)
	if err != nil || !c.Role.Valid() || c.TokenVersion < 1 {
		return uuid.Nil, Claims{}, ErrInvalidToken
	}
	return id, c, nil
}
