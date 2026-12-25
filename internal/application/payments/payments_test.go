package payments

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
)

var secret = []byte("unit-test-secret-abcdef")

func TestVerifySignature(t *testing.T) {
	body := []byte(`{"id":"evt_1","type":"payment.succeeded","data":{"order_id":"` + uuid.NewString() + `","amount":499.00}}`)
	now := time.Unix(1_800_000_000, 0)
	good := Sign(secret, now.Unix(), body)
	if err := VerifySignature(secret, good, body, now, 300*time.Second, 30*time.Second); err != nil {
		t.Fatalf("valid: %v", err)
	}
	// Hex case is not fixed by the brief: an uppercase or mixed-case encoding of
	// the correct HMAC verifies (D44); the digest bytes are unchanged.
	digest := strings.SplitN(good, "v1=", 2)[1]
	for name, d := range map[string]string{"upper": strings.ToUpper(digest), "mixed": strings.ToUpper(digest[:32]) + digest[32:]} {
		if err := VerifySignature(secret, "t=1800000000,v1="+d, body, now, 300*time.Second, 30*time.Second); err != nil {
			t.Fatalf("%s-case hex of a valid HMAC: %v", name, err)
		}
	}
	// Order of parts and surrounding spaces do not matter; extra unknown parts are ignored.
	parts := strings.SplitN(good, ",", 2)
	if err := VerifySignature(secret, parts[1]+", "+parts[0]+",v0=ignored", body, now, 300*time.Second, 30*time.Second); err != nil {
		t.Fatalf("reordered: %v", err)
	}
	code := func(err error) string {
		e, ok := apperr.As(err)
		if !ok {
			return ""
		}
		return e.Code
	}
	cases := map[string]struct {
		hdr  string
		body []byte
		at   time.Time
		want string
	}{
		"wrong secret":     {Sign([]byte("other-secret-xyz"), now.Unix(), body), body, now, "INVALID_SIGNATURE"},
		"mutated body":     {good, append([]byte(" "), body...), now, "INVALID_SIGNATURE"},
		"empty":            {"", body, now, "INVALID_SIGNATURE"},
		"no v1":            {"t=1800000000", body, now, "INVALID_SIGNATURE"},
		"duplicate t":      {good + ",t=1800000000", body, now, "INVALID_SIGNATURE"},
		"non-hex digest":   {"t=1800000000,v1=" + strings.Repeat("g", 64), body, now, "INVALID_SIGNATURE"},
		"uppercase forged": {"t=1800000000,v1=" + strings.ToUpper(strings.SplitN(Sign([]byte("other-secret-xyz"), now.Unix(), body), "v1=", 2)[1]), body, now, "INVALID_SIGNATURE"},
		"short digest":     {"t=1800000000,v1=abcd", body, now, "INVALID_SIGNATURE"},
		"non-numeric t":    {"t=18e8,v1=" + strings.Repeat("a", 64), body, now, "INVALID_SIGNATURE"},
		"stale 301s":       {good, body, now.Add(301 * time.Second), "STALE_SIGNATURE"},
		"future 31s":       {good, body, now.Add(-31 * time.Second), "STALE_SIGNATURE"},
		"forged and stale": {Sign([]byte("other-secret-xyz"), now.Unix(), body), body, now.Add(time.Hour), "INVALID_SIGNATURE"},
	}
	for name, c := range cases {
		if got := code(VerifySignature(secret, c.hdr, c.body, c.at, 300*time.Second, 30*time.Second)); got != c.want {
			t.Errorf("%s: got %q want %q", name, got, c.want)
		}
	}
	// Boundaries are inclusive.
	if err := VerifySignature(secret, good, body, now.Add(300*time.Second), 300*time.Second, 30*time.Second); err != nil {
		t.Fatalf("300s boundary: %v", err)
	}
	if err := VerifySignature(secret, good, body, now.Add(-30*time.Second), 300*time.Second, 30*time.Second); err != nil {
		t.Fatalf("30s future boundary: %v", err)
	}
}

func TestParseEventAndHash(t *testing.T) {
	oid := uuid.New()
	e1, _, err := ParseEvent([]byte(`{"id":"evt_9","type":"payment.succeeded","data":{"order_id":"` + oid.String() + `","amount":499}}`))
	if err != nil {
		t.Fatal(err)
	}
	e2, _, err := ParseEvent([]byte(`{ "data": {"amount": 499.00, "order_id":"` + oid.String() + `"}, "type":"payment.succeeded", "id":"evt_9" }`))
	if err != nil {
		t.Fatal(err)
	}
	if e1.Hash() != e2.Hash() || e1.Amount.String() != "499.00" {
		t.Fatal("semantically identical events must hash equally")
	}
	e3 := e1
	e3.Amount, _ = e3.Amount.Add(e3.Amount)
	if e3.Hash() == e1.Hash() {
		t.Fatal("amount must affect the hash")
	}
	bad := map[string]string{
		"missing id":     `{"type":"payment.succeeded","data":{"order_id":"` + oid.String() + `","amount":1}}`,
		"quoted amount":  `{"id":"e","type":"payment.succeeded","data":{"order_id":"` + oid.String() + `","amount":"1.00"}}`,
		"3 decimals":     `{"id":"e","type":"payment.succeeded","data":{"order_id":"` + oid.String() + `","amount":1.001}}`,
		"zero":           `{"id":"e","type":"payment.succeeded","data":{"order_id":"` + oid.String() + `","amount":0}}`,
		"bad order":      `{"id":"e","type":"payment.succeeded","data":{"order_id":"abc","amount":1}}`,
		"trailing":       `{"id":"e","type":"payment.succeeded","data":{"order_id":"` + oid.String() + `","amount":1}} {}`,
		"no data":        `{"id":"e","type":"payment.succeeded"}`,
		"missing amount": `{"id":"e","type":"payment.succeeded","data":{"order_id":"` + oid.String() + `"}}`,
	}
	for name, b := range bad {
		if _, _, err := ParseEvent([]byte(b)); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
}
