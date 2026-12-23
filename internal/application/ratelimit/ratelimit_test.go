package ratelimit

import (
	"strings"
	"testing"
	"time"
)

func TestKeysSeparateCategoryAndScope(t *testing.T) {
	if Key(OfferPoll, "a") == Key(RiderPing, "a") {
		t.Fatal("categories share a key")
	}
	if got := Key(Login, "10.0.0.1"); got != "rl:login:ip:10.0.0.1" {
		t.Fatalf("login key %q", got)
	}
	if got := Key(OrderCreate, "u1"); got != "rl:order_create:actor:u1" {
		t.Fatalf("actor key %q", got)
	}
}

func TestOnlyPreAuthCategoriesAreIPScoped(t *testing.T) {
	for _, c := range Categories() {
		want := ScopeActor
		if c == Login || c == EvalHook || c == Webhook {
			want = ScopeIP
		}
		if ScopeOf(c) != want {
			t.Errorf("%s scope %s, want %s", c, ScopeOf(c), want)
		}
	}
}

func TestDefaultsCoverEvaluatorWorkload(t *testing.T) {
	b := DefaultBudgets()
	// 1 s offer polls and 5 s pings per rider must never be limited.
	if b[OfferPoll].PerSecond() < 1 || b[RiderPing].PerSecond() < 0.2 {
		t.Fatal("poll/ping budgets below the evaluator cadence")
	}
	// 300 webhooks in 120 s through one shared IP, with retries.
	if b[Webhook].PerSecond() < 10 {
		t.Fatal("webhook budget too small for a shared evaluator IP")
	}
	for c, v := range b {
		if !v.valid() {
			t.Errorf("default %s invalid: %v", c, v)
		}
	}
}

func TestParseBudgets(t *testing.T) {
	b, err := ParseBudgets(" offer_poll=10/1s:20 , login=6/1m:3")
	if err != nil {
		t.Fatal(err)
	}
	if b[OfferPoll] != (Budget{10, time.Second, 20}) || b[Login] != (Budget{6, time.Minute, 3}) {
		t.Fatalf("parsed %v %v", b[OfferPoll], b[Login])
	}
	if b[RiderPing] != DefaultBudgets()[RiderPing] {
		t.Fatal("untouched default changed")
	}
	for _, bad := range []string{"nope=1/1s:1", "offer_poll=0/1s:1", "offer_poll=1/1ms:1", "offer_poll=1/1s:0", "offer_poll=1s", "offer_poll"} {
		if _, err := ParseBudgets(bad); err == nil || !strings.Contains(err.Error(), "") {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestRetryAfterSecondsRoundsUp(t *testing.T) {
	for d, want := range map[time.Duration]int{0: 1, time.Millisecond: 1, time.Second: 1, 1001 * time.Millisecond: 2, 4500 * time.Millisecond: 5} {
		if got := RetryAfterSeconds(d); got != want {
			t.Errorf("%v -> %d want %d", d, got, want)
		}
	}
}
