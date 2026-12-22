package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Flush supports streaming responses (SSE) through the recorder.
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// withRequestID assigns a fresh server-generated UUID to every request. Client
// supplied ids are not trusted for correlation.
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := uuid.NewString()
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxRequestID, id)))
	})
}

// withSecurityHeaders sets conservative headers on every response.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// withLogging emits one structured line per request. It never logs headers,
// bodies or tokens.
func withLogging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		attrs := []any{
			"request_id", RequestID(r.Context()),
			"method", r.Method,
			"route", routeOf(r),
			"status", rec.status,
			"bytes", rec.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
		}
		if p, ok := PrincipalFrom(r.Context()); ok {
			attrs = append(attrs, "role", string(p.Role), "actor_id", p.ID.String())
		}
		log.InfoContext(r.Context(), "http request", attrs...)
	})
}

// withRecover converts panics into a 500 envelope and logs the stack.
func withRecover(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				log.ErrorContext(r.Context(), "panic", "request_id", RequestID(r.Context()), "panic", v, "stack", string(debug.Stack()))
				writeEnvelope(w, r, http.StatusInternalServerError, "INTERNAL", "An internal error occurred.", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// withLimits bounds the request body and, for non-streaming routes, the
// handler's context lifetime.
func withLimits(maxBody int64, timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if strings.HasSuffix(r.URL.Path, "/track") {
			next.ServeHTTP(w, r) // SSE manages its own lifetime
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// PrincipalFrom returns the authenticated principal, if any.
func PrincipalFrom(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(ctxPrincipal).(auth.Principal)
	return p, ok
}

// Authenticator resolves bearer tokens to principals.
type Authenticator interface {
	Authenticate(ctx context.Context, bearer string) (auth.Principal, error)
}

var (
	errUnauthenticated = apperr.New(apperr.KindUnauthenticated, "UNAUTHENTICATED", "A valid bearer token is required.")
	errForbiddenRole   = apperr.New(apperr.KindForbidden, "FORBIDDEN", "This role may not perform this action.")
)

func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	tok = strings.TrimSpace(tok)
	return tok, tok != ""
}

// requireAuth authenticates the bearer token (Authorization header only; no
// query-string tokens) and enforces the allowed roles.
func (s *Server) requireAuth(roles []auth.Role, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, ok := bearerToken(r)
		if !ok {
			writeError(w, r, s.log, errUnauthenticated)
			return
		}
		p, err := s.auth.Authenticate(r.Context(), tok)
		if errors.Is(err, auth.ErrInvalidToken) {
			writeError(w, r, s.log, errUnauthenticated)
			return
		}
		if err != nil {
			writeError(w, r, s.log, apperr.New(apperr.KindUnavailable, "DEPENDENCY_UNAVAILABLE", "Authentication backend unavailable; retry.").WithCause(err))
			return
		}
		allowed := false
		for _, role := range roles {
			if p.Role == role {
				allowed = true
				break
			}
		}
		r = r.WithContext(context.WithValue(r.Context(), ctxPrincipal, p))
		if !allowed {
			writeError(w, r, s.log, errForbiddenRole)
			return
		}
		next(w, r)
	}
}

// pathUUID parses a UUID path parameter or returns a 400.
func pathUUID(r *http.Request, name string) (uuid.UUID, error) {
	raw := r.PathValue(name)
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		return uuid.Nil, apperr.Invalid(name, name+" must be a UUID")
	}
	return id, nil
}

// sameRider enforces that a rider principal may only act on its own rider id.
func sameRider(r *http.Request) (uuid.UUID, error) {
	id, err := pathUUID(r, "id")
	if err != nil {
		return uuid.Nil, err
	}
	p, _ := PrincipalFrom(r.Context())
	if p.Role != auth.RoleRider || p.ID != id {
		return uuid.Nil, apperr.New(apperr.KindForbidden, "FORBIDDEN", "Riders may only access their own resources.")
	}
	return id, nil
}
