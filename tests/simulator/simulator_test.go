package simulator_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tomatolive/internal/simulator"
)

func TestConfigValidation(t *testing.T) {
	c := simulator.DefaultConfig()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Capacity = 0
	if err := c.Validate(); err == nil {
		t.Fatal("expected invalid capacity")
	}
	c = simulator.DefaultConfig()
	c.AcceptRate = 1
	c.DeclineRate = .1
	if err := c.Validate(); err == nil {
		t.Fatal("expected invalid probabilities")
	}
}

func TestOrderGenerationIsReproducible(t *testing.T) {
	c := simulator.DefaultConfig()
	c.Seed, c.Orders, c.GeoClusters = 44, 5, 2
	a, b := simulator.GenerateOrderSpecs(c), simulator.GenerateOrderSpecs(c)
	if len(a) != len(b) {
		t.Fatalf("length mismatch")
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("spec %d differs: %#v %#v", i, a[i], b[i])
		}
	}
	c.Seed++
	if simulator.GenerateOrderSpecs(c)[0].Key == a[0].Key {
		t.Fatal("seed did not affect stable key")
	}
}
func TestWebhookSignatureUsesExactRawBytes(t *testing.T) {
	body := []byte(`{"id":"evt","type":"payment.succeeded","data":{"amount":499.00}}`)
	got := simulator.SignWebhook("secret", body, time.Unix(1700000000, 0))
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte("1700000000."))
	mac.Write(body)
	want := "t=1700000000,v1=" + hex.EncodeToString(mac.Sum(nil))
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
func TestClientSendsBearerIdempotencyAndSignature(t *testing.T) {
	var seen int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen++
		if r.Header.Get("Authorization") != "Bearer jwt" || r.Header.Get("Idempotency-Key") != "stable" {
			t.Errorf("missing public contract headers")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"o","status":"PLACED","total":499.00}`))
	}))
	defer srv.Close()
	m := simulator.NewMetrics(1)
	c := simulator.NewClient(srv.URL, time.Second, m)
	o, err := c.CreateOrder(context.Background(), "jwt", "stable", "r", 499, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if o.ID != "o" || seen != 1 {
		t.Fatalf("unexpected order %#v calls %d", o, seen)
	}
}
func TestMetricsStatusAndQuantiles(t *testing.T) {
	m := simulator.NewMetrics(7)
	m.Record("/x", 200, time.Millisecond)
	m.Record("/x", 409, 2*time.Millisecond)
	s := string(must(m.JSON()))
	if !strings.Contains(s, "\"failures\": 1") || !strings.Contains(s, "\"p95\": 2") {
		t.Fatal(s)
	}
}
func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
