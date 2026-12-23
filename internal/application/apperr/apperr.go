// Package apperr defines classified application errors. Transport maps Kind
// to an HTTP status and renders the single error envelope.
package apperr

import (
	"errors"
	"fmt"
)

// Kind classifies an error for the client.
type Kind int

const (
	KindInternal        Kind = iota
	KindInvalid              // 400 malformed / missing / contradictory
	KindUnauthenticated      // 401
	KindForbidden            // 403
	KindNotFound             // 404
	KindConflict             // 409
	KindUnprocessable        // 422 semantic amount/location
	KindRateLimited          // 429
	KindNotImplemented       // 501 feature not ready
	KindUnavailable          // 503 dependency
	KindTooLarge             // 413 body over limit
)

// Error is a client-visible error with a stable code.
type Error struct {
	Kind    Kind
	Code    string
	Message string
	Details map[string]any
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Cause }

// New builds an Error.
func New(k Kind, code, msg string) *Error { return &Error{Kind: k, Code: code, Message: msg} }

// WithCause returns a copy of e wrapping cause (for logs; never shown to
// clients). e itself is never modified: package-level sentinels are shared
// by concurrent requests, and mutating one was a data race that could also
// attach one request's cause to another request's error.
func (e *Error) WithCause(cause error) *Error { c := *e; c.Cause = cause; return &c }

// WithDetails returns a copy of e with details attached (e is not modified).
func (e *Error) WithDetails(d map[string]any) *Error { c := *e; c.Details = d; return &c }

// Is reports whether target is the same classified error (kind, code and
// message), so errors.Is(err, Sentinel) still matches the copies returned
// by WithCause and WithDetails.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind && t.Code == e.Code && t.Message == e.Message
}

// Invalid is a 400 INVALID_REQUEST with a field detail.
func Invalid(field, msg string) *Error {
	return &Error{Kind: KindInvalid, Code: "INVALID_REQUEST", Message: msg, Details: map[string]any{"field": field}}
}

// As extracts an *Error.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}
