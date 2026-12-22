// Package location ingests rider pings and manages durable session epochs
// (design §6, D11/D12, ROADMAP P1-05..P1-07).
//
// Steady-state pings touch only Redis: one atomic Lua call validates the
// epoch/sequence and updates presence, the latest sample and GEO together. No
// PostgreSQL write ever happens per ping; PostgreSQL is read only on a cold
// session-cache miss (hydrate) under the per-rider coordination lock.
package location

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
	"tomatolive/internal/domain/geo"
)

// PoorAccuracyM is the default accuracy filter: a reported horizontal
// accuracy above it is a heartbeat only (rider stays ONLINE, position and
// good timestamp are not refreshed). Service.MaxAccuracyM overrides it
// (LOCATION_MAX_ACCURACY_M); pings without an accuracy are always trusted,
// so the evaluator's lat/lng-only pings are unaffected.
const PoorAccuracyM = 100.0

// GlobalScope holds genuinely pinging riders from every scope. It is used
// only for the zero-rider eval cohort fallback (design §3.2, D08); seed
// samples are never written to it.
const GlobalScope = "global"

// Ingest rejection reasons returned by the cache.
const (
	ReasonSessionUnknown  = "SESSION_UNKNOWN"  // cache miss or activation in progress: hydrate from SQL
	ReasonStaleSession    = "STALE_SESSION"    // token epoch is not the current epoch
	ReasonSessionRequired = "SESSION_REQUIRED" // legacy token for a rider that switched to strict sessions
	ReasonStaleSequence   = "STALE_SEQUENCE"   // duplicate/older sequence in the current epoch
	// ReasonRecoveryRequired: the strict epoch was re-hydrated after its
	// sequence state was lost (Redis flush/eviction); rotate to continue.
	ReasonRecoveryRequired = "SESSION_RECOVERY_REQUIRED"
)

// IngestInput is one validated ping, ready for the atomic cache update.
type IngestInput struct {
	RiderID uuid.UUID
	Scope   string
	Point   geo.Point
	Strict  bool  // session-aware token
	Epoch   int64 // token epoch (strict only)
	Seq     int64 // client sequence (strict only)
	Good    bool  // trustworthy fix (updates position and good timestamp)
}

// IngestResult reports acceptance or the rejection reason.
type IngestResult struct {
	Accepted bool
	Reason   string
	ServerMS int64
	// Reconnected: before this ping the rider had no heartbeat (UNKNOWN) or
	// a known-offline one.
	Reconnected bool
}

// WakeHinter commits a coalesced durable RECONNECT wake when a rider with a
// free slot comes back (design §6.1, §8.1). Called only on transitions.
type WakeHinter interface {
	ReconnectHint(ctx context.Context, riderID uuid.UUID, scope string) (bool, error)
}

// Logger is the minimal logging port.
type Logger interface {
	Warn(msg string, args ...any)
}

// ErrUnknownRider is returned by SessionTx for a rider without a riders row.
var ErrUnknownRider = errors.New("unknown rider")

// SessionTx is the durable epoch, used only under the coordination lock.
type SessionTx interface {
	CurrentEpoch(ctx context.Context) (int64, error)
	Rotate(ctx context.Context) (int64, error)
}

// SessionStore serialises rotation and cold hydration per rider.
type SessionStore interface {
	WithSessionLock(ctx context.Context, rider uuid.UUID, fn func(ctx context.Context, tx SessionTx) error) error
}

// Cache is the Redis side (implemented by redisx.Location).
type Cache interface {
	Ingest(ctx context.Context, in IngestInput) (IngestResult, error)
	MarkSessionPending(ctx context.Context, rider uuid.UUID) error
	ActivateEpoch(ctx context.Context, rider uuid.UUID, epoch int64) (int64, error)
	HydrateEpoch(ctx context.Context, rider uuid.UUID, epoch int64) (int64, error)
}

// TokenIssuer issues session-aware rider tokens.
type TokenIssuer interface {
	IssueSession(id uuid.UUID, tokenVersion int, epoch int64, ttl time.Duration) (string, time.Time, error)
}

// Service is the location use case.
type Service struct {
	Cache    Cache
	Sessions SessionStore
	Tokens   TokenIssuer
	TokenTTL time.Duration
	// Hints, when set, receives reconnect transitions; Log reports hint
	// failures (the ping itself already succeeded; polling covers a lost hint).
	Hints WakeHinter
	Log   Logger
	// MaxAccuracyM is the accuracy filter in metres: 0 means the default
	// PoorAccuracyM; a negative value disables the filter (every fix counts
	// as trustworthy).
	MaxAccuracyM float64
}

func (s *Service) trustworthy(acc *float64) bool {
	limit := s.MaxAccuracyM
	switch {
	case acc == nil || limit < 0:
		return true
	case limit == 0:
		limit = PoorAccuracyM
	}
	return *acc <= limit
}

// ScopeFor maps a cohort to its location scope ("default" for normal mode).
func ScopeFor(cohort *uuid.UUID) string {
	if cohort == nil {
		return "default"
	}
	return "c:" + cohort.String()
}

// Ping is a validated location sample.
type Ping struct {
	Point    geo.Point
	Seq      *int64
	Accuracy *float64
}

// ParsePing strictly validates a ping body. lat/lng are required JSON
// numbers within the Redis GEO range (no eval geofence). Optional telemetry
// is bounded. Unrecognised fields are ignored (the evaluator sends lat/lng
// only; clients may add timestamps); recognised fields must be well-formed.
func ParsePing(body []byte) (Ping, error) {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return Ping{}, apperr.Invalid("body", "body must be a JSON object with numeric lat and lng")
	}
	if dec.More() {
		return Ping{}, apperr.Invalid("body", "body must contain a single JSON object")
	}
	num := func(k string, required bool) (*float64, error) {
		v, ok := raw[k]
		if !ok || string(v) == "null" {
			if required {
				return nil, apperr.Invalid(k, k+" is required")
			}
			return nil, nil
		}
		// json.Number also decodes quoted strings; coordinates must be bare
		// JSON numbers (strict coordinates, no unit or format guessing).
		if t := bytes.TrimSpace(v); len(t) == 0 || (t[0] != '-' && (t[0] < '0' || t[0] > '9')) {
			return nil, apperr.Invalid(k, k+" must be a JSON number")
		}
		var n json.Number
		d := json.NewDecoder(bytes.NewReader(v))
		d.UseNumber()
		if err := d.Decode(&n); err != nil {
			return nil, apperr.Invalid(k, k+" must be a JSON number")
		}
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, apperr.Invalid(k, k+" must be a finite number")
		}
		return &f, nil
	}
	lat, err := num("lat", true)
	if err != nil {
		return Ping{}, err
	}
	lng, err := num("lng", true)
	if err != nil {
		return Ping{}, err
	}
	p := Ping{Point: geo.Point{Lat: *lat, Lng: *lng}}
	if err := p.Point.Validate(); err != nil {
		return Ping{}, apperr.New(apperr.KindInvalid, "INVALID_COORDINATES", "lat must be within ±85.05112878 and lng within ±180.").
			WithDetails(map[string]any{"field": "lat/lng"})
	}
	for _, k := range []string{"seq", "sequence"} {
		f, err := num(k, false)
		if err != nil {
			return Ping{}, err
		}
		if f == nil {
			continue
		}
		if *f < 0 || *f != math.Trunc(*f) || *f > 1<<53 {
			return Ping{}, apperr.Invalid(k, k+" must be a non-negative integer")
		}
		n := int64(*f)
		if p.Seq != nil && *p.Seq != n {
			return Ping{}, apperr.Invalid(k, "seq and sequence disagree")
		}
		p.Seq = &n
	}
	bounded := func(k string, lo, hi float64) (*float64, error) {
		f, err := num(k, false)
		if err != nil || f == nil {
			return f, err
		}
		if *f < lo || *f > hi {
			return nil, apperr.Invalid(k, fmt.Sprintf("%s must be within [%g, %g]", k, lo, hi))
		}
		return f, nil
	}
	if p.Accuracy, err = bounded("accuracy", 0, 100000); err != nil {
		return Ping{}, err
	}
	if _, err = bounded("speed_mps", 0, 100); err != nil {
		return Ping{}, err
	}
	if _, err = bounded("heading", 0, 360); err != nil {
		return Ping{}, err
	}
	return p, nil
}

// Result of an accepted ping.
type Result struct {
	ServerTime time.Time
	Quality    string // "good" or "poor"
	Strict     bool
}

var (
	errUnavailable = apperr.New(apperr.KindUnavailable, "LOCATION_UNAVAILABLE",
		"The location could not be recorded right now; retry.")
	errSessionSuperseded = apperr.New(apperr.KindUnauthenticated, "SESSION_SUPERSEDED",
		"This rider session was replaced by a newer one; use the newest session token.")
	errSessionRequired = apperr.New(apperr.KindUnauthenticated, "SESSION_REQUIRED",
		"This rider uses session-aware tokens; legacy tokens can no longer report location.")
	errStaleSample = apperr.New(apperr.KindConflict, "STALE_LOCATION_SAMPLE",
		"The sample's sequence is not newer than the last accepted sample; it was ignored.")
	errSessionRecovery = apperr.New(apperr.KindUnauthenticated, "SESSION_RECOVERY_REQUIRED",
		"The server lost this session's sequence state; rotate the session (POST /api/riders/{id}/session) and continue with the new token.")
	errSeqRequired = apperr.Invalid("seq", "session-aware location pings must include a sequence number")
)

// Ingest records one ping for the authenticated rider.
func (s *Service) Ingest(ctx context.Context, p auth.Principal, ping Ping) (Result, error) {
	strict := p.SessionEpoch != nil
	in := IngestInput{RiderID: p.ID, Scope: ScopeFor(p.CohortID), Point: ping.Point, Strict: strict,
		Good: s.trustworthy(ping.Accuracy)}
	if strict {
		if ping.Seq == nil {
			return Result{}, errSeqRequired
		}
		in.Epoch, in.Seq = *p.SessionEpoch, *ping.Seq
	}
	res, err := s.Cache.Ingest(ctx, in)
	if err == nil && !res.Accepted && res.Reason == ReasonSessionUnknown {
		if herr := s.hydrate(ctx, p.ID); herr != nil {
			return Result{}, errUnavailable.WithCause(herr)
		}
		res, err = s.Cache.Ingest(ctx, in)
	}
	if err != nil {
		return Result{}, errUnavailable.WithCause(err)
	}
	if !res.Accepted {
		switch res.Reason {
		case ReasonStaleSession:
			return Result{}, errSessionSuperseded
		case ReasonSessionRequired:
			return Result{}, errSessionRequired
		case ReasonStaleSequence:
			return Result{}, errStaleSample
		case ReasonRecoveryRequired:
			return Result{}, errSessionRecovery
		default: // still unknown after hydrate: fail closed
			return Result{}, errUnavailable
		}
	}
	if res.Reconnected && s.Hints != nil {
		if _, herr := s.Hints.ReconnectHint(ctx, p.ID, in.Scope); herr != nil && s.Log != nil {
			s.Log.Warn("reconnect wake hint failed", "rider_id", p.ID, "err", herr)
		}
	}
	q := "good"
	if !in.Good {
		q = "poor"
	}
	return Result{ServerTime: time.UnixMilli(res.ServerMS).UTC(), Quality: q, Strict: strict}, nil
}

// hydrate fills the epoch cache from PostgreSQL under the coordination lock.
// The cache is never seeded from a JWT (I16).
func (s *Service) hydrate(ctx context.Context, rider uuid.UUID) error {
	return s.Sessions.WithSessionLock(ctx, rider, func(ctx context.Context, tx SessionTx) error {
		e, err := tx.CurrentEpoch(ctx)
		if err != nil {
			return err
		}
		_, err = s.Cache.HydrateEpoch(ctx, rider, e)
		return err
	})
}

// Session is a newly issued session-aware token.
type Session struct {
	Token     string
	Epoch     int64
	ExpiresAt time.Time
}

// Rotate starts a new rider session: mark activation pending (strict pings
// fail closed), increment the durable epoch, activate it monotonically in the
// cache, and only then issue the epoch-bound token. If activation fails the
// marker stays and the next ping re-hydrates from PostgreSQL; no token is
// issued, so the new session never becomes active half-way.
func (s *Service) Rotate(ctx context.Context, p auth.Principal) (Session, error) {
	var out Session
	err := s.Sessions.WithSessionLock(ctx, p.ID, func(ctx context.Context, tx SessionTx) error {
		if err := s.Cache.MarkSessionPending(ctx, p.ID); err != nil {
			return errUnavailable.WithCause(err)
		}
		e, err := tx.Rotate(ctx)
		if err != nil {
			return err
		}
		if _, err := s.Cache.ActivateEpoch(ctx, p.ID, e); err != nil {
			return errUnavailable.WithCause(err)
		}
		tok, exp, err := s.Tokens.IssueSession(p.ID, p.TokenVersion, e, s.TokenTTL)
		if err != nil {
			return err
		}
		out = Session{Token: tok, Epoch: e, ExpiresAt: exp}
		return nil
	})
	if errors.Is(err, ErrUnknownRider) {
		return Session{}, apperr.New(apperr.KindNotFound, "NOT_FOUND", "No such rider.")
	}
	if _, ok := apperr.As(err); !ok && err != nil {
		return Session{}, errUnavailable.WithCause(err)
	}
	return out, err
}
