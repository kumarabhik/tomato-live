// Package money implements an exact decimal amount with at most two
// fractional digits, stored as integer minor units. float64 is never used.
package money

import (
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"
)

// MaxMinor bounds amounts to 10,000,000.00 units (fits NUMERIC(18,2)).
const MaxMinor int64 = 1_000_000_000

var (
	ErrNotNumber  = errors.New("amount must be a JSON number")
	ErrTooPrecise = errors.New("amount must have at most 2 fractional digits")
	ErrOutOfRange = errors.New("amount out of range")
	ErrNegative   = errors.New("amount must not be negative")
)

// Amount is an exact quantity of the documented opaque mock currency unit,
// held as hundredths. 499, 499.0 and 499.00 are the same Amount.
type Amount struct{ minor int64 }

// FromMinor constructs an Amount from hundredths.
func FromMinor(m int64) Amount { return Amount{minor: m} }

// Minor returns the amount in hundredths.
func (a Amount) Minor() int64 { return a.minor }

// IsPositive reports whether a > 0.
func (a Amount) IsPositive() bool { return a.minor > 0 }

// Add returns a+b and false on overflow beyond MaxMinor.
func (a Amount) Add(b Amount) (Amount, bool) {
	s := a.minor + b.minor
	if s > MaxMinor || s < 0 {
		return Amount{}, false
	}
	return Amount{s}, true
}

// Mul returns a*n and false on overflow beyond MaxMinor.
func (a Amount) Mul(n int64) (Amount, bool) {
	if n < 0 {
		return Amount{}, false
	}
	if n != 0 && a.minor > MaxMinor/n {
		return Amount{}, false
	}
	return Amount{a.minor * n}, true
}

// Parse parses a decimal literal (JSON number syntax, exponent allowed) whose
// value has at most two fractional digits once normalized. Negative values
// are rejected.
func Parse(s string) (Amount, error) {
	s = strings.TrimSpace(s)
	if s == "" || !json.Valid([]byte(s)) || s[0] == '"' || s == "true" || s == "false" || s == "null" || s[0] == '{' || s[0] == '[' {
		return Amount{}, ErrNotNumber
	}
	if len(s) > 64 {
		return Amount{}, ErrOutOfRange
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return Amount{}, ErrNotNumber
	}
	if r.Sign() < 0 {
		return Amount{}, ErrNegative
	}
	r.Mul(r, big.NewRat(100, 1))
	if !r.IsInt() {
		return Amount{}, ErrTooPrecise
	}
	n := r.Num()
	if !n.IsInt64() || n.Int64() > MaxMinor {
		return Amount{}, ErrOutOfRange
	}
	return Amount{minor: n.Int64()}, nil
}

// ParseJSON parses a raw JSON value that must be a number.
func ParseJSON(raw json.RawMessage) (Amount, error) {
	t := strings.TrimSpace(string(raw))
	if t == "" || t[0] == '"' {
		return Amount{}, ErrNotNumber
	}
	return Parse(t)
}

// String renders the canonical two-decimal representation, e.g. "499.00".
func (a Amount) String() string {
	m := a.minor
	neg := m < 0
	if neg {
		m = -m
	}
	whole := strconv.FormatInt(m/100, 10)
	frac := m % 100
	out := whole + "." + string(rune('0'+frac/10)) + string(rune('0'+frac%10))
	if neg {
		return "-" + out
	}
	return out
}

// MarshalJSON emits a JSON number with exactly two fractional digits.
func (a Amount) MarshalJSON() ([]byte, error) { return []byte(a.String()), nil }

// UnmarshalJSON accepts only JSON numbers.
func (a *Amount) UnmarshalJSON(b []byte) error {
	v, err := ParseJSON(b)
	if err != nil {
		return err
	}
	*a = v
	return nil
}
