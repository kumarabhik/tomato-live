package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestLoginBcryptBound: when every bcrypt slot is busy, a login whose request
// ends while waiting gets ErrLoginBusy (503) and never a credential verdict;
// a normal login releases its slot.
func TestLoginBcryptBound(t *testing.T) {
	s := &Service{Tokens: newTokens(t), Store: &memStore{}}
	// Unknown user still pays one dummy comparison and must free its slot.
	if _, err := s.Login(context.Background(), "nobody", "pw"); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("unknown user: %v", err)
	}
	if n := len(bcryptSlots); n != 0 {
		t.Fatalf("slot leaked: %d in use", n)
	}
	for i := 0; i < cap(bcryptSlots); i++ {
		bcryptSlots <- struct{}{}
	}
	defer func() {
		for len(bcryptSlots) > 0 {
			<-bcryptSlots
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.Login(ctx, "nobody", "pw"); !errors.Is(err, ErrLoginBusy) {
		t.Fatalf("saturated: got %v, want ErrLoginBusy", err)
	}
}
