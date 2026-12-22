package money

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestParseEquivalentRepresentations(t *testing.T) {
	for _, s := range []string{"499", "499.0", "499.00", "4.99e2", "4990E-1", "499.000"} {
		a, err := Parse(s)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if a.Minor() != 49900 || a.String() != "499.00" {
			t.Fatalf("%q: got %d %s", s, a.Minor(), a.String())
		}
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]error{
		`"499.00"`:    ErrNotNumber,
		"499.001":     ErrTooPrecise,
		"0.005":       ErrTooPrecise,
		"-1":          ErrNegative,
		"1e30":        ErrOutOfRange,
		"10000000.01": ErrOutOfRange,
		"abc":         ErrNotNumber,
		"":            ErrNotNumber,
		"null":        ErrNotNumber,
		"[1]":         ErrNotNumber,
		"01":          ErrNotNumber,
	}
	for s, want := range cases {
		_, err := Parse(s)
		if !errors.Is(err, want) {
			t.Fatalf("%q: want %v got %v", s, want, err)
		}
	}
}

func TestBoundaryAndArithmetic(t *testing.T) {
	a, err := Parse("10000000.00")
	if err != nil || a.Minor() != MaxMinor {
		t.Fatalf("max: %v %d", err, a.Minor())
	}
	if _, ok := a.Add(FromMinor(1)); ok {
		t.Fatal("expected overflow on add")
	}
	if _, ok := FromMinor(MaxMinor/2 + 1).Mul(2); ok {
		t.Fatal("expected overflow on mul")
	}
	p, _ := Parse("0.10")
	s, ok := p.Mul(3)
	if !ok || s.String() != "0.30" {
		t.Fatalf("0.10*3 = %s", s.String())
	}
	if FromMinor(5).String() != "0.05" || FromMinor(0).String() != "0.00" {
		t.Fatal("formatting")
	}
}

func TestJSONRoundTrip(t *testing.T) {
	var v struct {
		Total Amount `json:"total"`
	}
	if err := json.Unmarshal([]byte(`{"total":449.5}`), &v); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(v)
	if string(out) != `{"total":449.50}` {
		t.Fatalf("got %s", out)
	}
	if err := json.Unmarshal([]byte(`{"total":"449.5"}`), &v); err == nil {
		t.Fatal("string amount must be rejected")
	}
}
