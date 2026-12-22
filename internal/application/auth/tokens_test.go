package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var testKey = []byte("0123456789abcdef0123456789abcdef-test")

func newTokens(t *testing.T) *Tokens {
	t.Helper()
	tk, err := NewTokens(testKey, "iss", "aud")
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestIssueVerifyRoundTrip(t *testing.T) {
	tk := newTokens(t)
	id := uuid.New()
	for _, r := range []Role{RoleCustomer, RoleRestaurant, RoleRider, RoleAdmin} {
		s, _, err := tk.Issue(id, r, 3, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		gotID, c, err := tk.Verify(s)
		if err != nil || gotID != id || c.Role != r || c.TokenVersion != 3 {
			t.Fatalf("role %s: %v %v %+v", r, err, gotID, c)
		}
	}
}

func TestVerifyRejects(t *testing.T) {
	tk := newTokens(t)
	id := uuid.New()
	good, _, _ := tk.Issue(id, RoleRider, 1, time.Hour)

	other, _ := NewTokens([]byte("ffffffffffffffffffffffffffffffff-other"), "iss", "aud")
	wrongKey, _, _ := other.Issue(id, RoleRider, 1, time.Hour)
	wrongIss, _ := NewTokens(testKey, "evil", "aud")
	badIss, _, _ := wrongIss.Issue(id, RoleRider, 1, time.Hour)
	wrongAud, _ := NewTokens(testKey, "iss", "other")
	badAud, _, _ := wrongAud.Issue(id, RoleRider, 1, time.Hour)

	past := newTokens(t)
	past.now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
	expired, _, _ := past.Issue(id, RoleRider, 1, time.Hour)

	// alg=none and HS512 with the same key must be rejected.
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{Role: RoleAdmin, TokenVersion: 1, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "iss", Subject: id.String(), Audience: jwt.ClaimStrings{"aud"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).
		SignedString(jwt.UnsafeAllowNoneSignatureType)
	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, Claims{Role: RoleAdmin, TokenVersion: 1, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "iss", Subject: id.String(), Audience: jwt.ClaimStrings{"aud"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).
		SignedString(testKey)
	noExp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{Role: RoleAdmin, TokenVersion: 1, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "iss", Subject: id.String(), Audience: jwt.ClaimStrings{"aud"}}}).SignedString(testKey)
	badRole, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{Role: "superuser", TokenVersion: 1, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "iss", Subject: id.String(), Audience: jwt.ClaimStrings{"aud"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString(testKey)

	// Tamper with the payload role while keeping the signature.
	parts := strings.Split(good, ".")
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(payload), `"rider"`, `"admin"`, 1))) + "." + parts[2]

	for name, tok := range map[string]string{
		"wrong key": wrongKey, "issuer": badIss, "audience": badAud, "expired": expired,
		"alg none": none, "hs512": hs512, "no exp": noExp, "bad role": badRole, "tampered": tampered, "garbage": "a.b.c", "empty": "",
	} {
		if _, _, err := tk.Verify(tok); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("%s: expected ErrInvalidToken, got %v", name, err)
		}
	}
	if _, _, err := tk.Verify(good); err != nil {
		t.Fatalf("good token: %v", err)
	}
}

type memStore struct{ actors map[uuid.UUID]ActorRecord }

func (m *memStore) GetActor(_ context.Context, id uuid.UUID) (ActorRecord, error) {
	a, ok := m.actors[id]
	if !ok {
		return ActorRecord{}, ErrNotFound
	}
	return a, nil
}
func (m *memStore) FindByUsername(context.Context, string) (ActorRecord, error) {
	return ActorRecord{}, ErrNotFound
}
func (m *memStore) UpsertAdmin(context.Context, uuid.UUID, string, string) (uuid.UUID, error) {
	return uuid.Nil, nil
}

// Unit-level check of Authenticate's policy; the real store is exercised by
// integration tests.
func TestAuthenticatePolicy(t *testing.T) {
	tk := newTokens(t)
	id := uuid.New()
	st := &memStore{actors: map[uuid.UUID]ActorRecord{id: {ID: id, Role: RoleRider, Enabled: true, TokenVersion: 2}}}
	s := &Service{Tokens: tk, Store: st}
	ctx := context.Background()

	ok, _, _ := tk.Issue(id, RoleRider, 2, time.Hour)
	if p, err := s.Authenticate(ctx, ok); err != nil || p.ID != id || p.Role != RoleRider {
		t.Fatalf("valid: %v %+v", err, p)
	}
	oldVersion, _, _ := tk.Issue(id, RoleRider, 1, time.Hour)
	wrongRole, _, _ := tk.Issue(id, RoleAdmin, 2, time.Hour)
	unknown, _, _ := tk.Issue(uuid.New(), RoleRider, 1, time.Hour)
	for name, tok := range map[string]string{"old version": oldVersion, "role mismatch": wrongRole, "unknown actor": unknown} {
		if _, err := s.Authenticate(ctx, tok); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	a := st.actors[id]
	a.Enabled = false
	st.actors[id] = a
	if _, err := s.Authenticate(ctx, ok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("disabled: %v", err)
	}
}
