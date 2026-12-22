// Package jsonx has strict JSON helpers.
package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
)

// ErrNotNumber is returned when a value is not a bare JSON number.
var ErrNotNumber = errors.New("value must be a JSON number")

// Number is a JSON number that, unlike json.Number, rejects quoted strings
// such as "1" (encoding/json accepts those into json.Number).
type Number struct{ json.Number }

// UnmarshalJSON accepts only an unquoted JSON number literal.
func (n *Number) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] == '"' || bytes.Equal(b, []byte("null")) {
		return ErrNotNumber
	}
	var v json.Number
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return ErrNotNumber
	}
	n.Number = v
	return nil
}
