// Package httpapi is the HTTP transport: routing, middleware, parsing and the
// single error envelope. Handlers are thin; decisions live in application.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"tomatolive/internal/application/apperr"
)

type ctxKey int

const (
	ctxRequestID ctxKey = iota
	ctxPrincipal
)

// RequestID returns the request id stored by the middleware.
func RequestID(ctx context.Context) string {
	s, _ := ctx.Value(ctxRequestID).(string)
	return s
}

// ErrorBody is the envelope {"error":{code,message,request_id,details}}.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail is the inner error object.
type ErrorDetail struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	RequestID string         `json:"request_id"`
	Details   map[string]any `json:"details"`
}

func statusFor(k apperr.Kind) int {
	switch k {
	case apperr.KindInvalid:
		return http.StatusBadRequest
	case apperr.KindUnauthenticated:
		return http.StatusUnauthorized
	case apperr.KindForbidden:
		return http.StatusForbidden
	case apperr.KindNotFound:
		return http.StatusNotFound
	case apperr.KindConflict:
		return http.StatusConflict
	case apperr.KindUnprocessable:
		return http.StatusUnprocessableEntity
	case apperr.KindRateLimited:
		return http.StatusTooManyRequests
	case apperr.KindNotImplemented:
		return http.StatusNotImplemented
	case apperr.KindUnavailable:
		return http.StatusServiceUnavailable
	case apperr.KindTooLarge:
		return http.StatusRequestEntityTooLarge
	default:
		return http.StatusInternalServerError
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeEnvelope writes an error envelope with an explicit status.
func writeEnvelope(w http.ResponseWriter, r *http.Request, status int, code, msg string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	writeJSON(w, status, ErrorBody{Error: ErrorDetail{Code: code, Message: msg, RequestID: RequestID(r.Context()), Details: details}})
}

// StatusClientClosedRequest is the de-facto (nginx) status for a request the
// client abandoned before the response.
const StatusClientClosedRequest = 499

// writeError maps any error to the envelope. Unclassified errors become a
// generic 500 and are logged; their text never reaches the client.
func writeError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) && errors.Is(err, context.Canceled) {
		// The client went away mid-request: not a server fault, so it is not
		// logged as an internal error (P3 scenario B evidence). The status is
		// recorded as 499 for metrics; nobody reads the body.
		log.InfoContext(r.Context(), "client closed request", "request_id", RequestID(r.Context()))
		writeEnvelope(w, r, StatusClientClosedRequest, "CLIENT_CLOSED_REQUEST", "The client closed the request.", nil)
		return
	}
	if e, ok := apperr.As(err); ok && e.Kind != apperr.KindInternal {
		if e.Kind == apperr.KindUnavailable && e.Cause != nil {
			log.WarnContext(r.Context(), "dependency error", "request_id", RequestID(r.Context()), "code", e.Code, "err", e.Cause)
		}
		writeEnvelope(w, r, statusFor(e.Kind), e.Code, e.Message, e.Details)
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		writeEnvelope(w, r, http.StatusServiceUnavailable, "TIMEOUT", "The request timed out; retry.", nil)
		return
	}
	log.ErrorContext(r.Context(), "internal error", "request_id", RequestID(r.Context()), "err", err)
	writeEnvelope(w, r, http.StatusInternalServerError, "INTERNAL", "An internal error occurred.", nil)
}

// readBody reads the (size-limited) body.
func readBody(r *http.Request) ([]byte, error) {
	b, err := io.ReadAll(r.Body)
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return nil, apperr.New(apperr.KindTooLarge, "PAYLOAD_TOO_LARGE", "Request body exceeds the size limit.")
	}
	if err != nil {
		return nil, apperr.Invalid("body", "could not read request body")
	}
	return b, nil
}
