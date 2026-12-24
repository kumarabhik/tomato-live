package readmodel

// Page cursors (ADR D42). A cursor is opaque, versioned and integrity
// protected:
//
//	"1." + base64url(position) + "." + base64url(HMAC-SHA256(key, context)[:16])
//
// The position is the keyset of the last returned row. The MAC covers the
// version, the endpoint, the authenticated subject and role, the sort order,
// the normalized filters (cohort included) and the position, so a cursor
// replayed by another user or role, on another endpoint, or with different
// filters fails verification and is rejected with INVALID_REQUEST. The page
// size is not bound: continuing with a different limit is a valid keyset read.
//
// The cursor is a convenience, never an authorization: every page query keeps
// its own role and ownership scope in SQL.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/application/auth"
)

const (
	cursorVersion  = "1"
	maxCursorLen   = 256
	cursorMACBytes = 16

	endpointOrders = "GET /api/orders"
	endpointRiders = "GET /api/admin/riders"
	sortOrders     = "created_at desc, id desc"
	sortRiders     = "id asc"
)

var errBadCursor = apperr.Invalid("cursor", "cursor is not valid for this query; restart from the first page")

// DeriveCursorKey derives the cursor MAC key from a server secret with a
// fixed label (one-way, domain separated), so the cursor key needs no new
// deployment secret and reveals nothing about its source.
func DeriveCursorKey(secret []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("tomato-live/read-cursor/v1"))
	return m.Sum(nil)
}

var (
	processKeyOnce sync.Once
	processKey     []byte
)

// cursorKey returns the configured key, or a random per-process key when the
// service was built without one (tests). A random key only means cursors do
// not survive a restart; it never weakens verification.
func (s *Service) cursorKey() []byte {
	if len(s.CursorKey) > 0 {
		return s.CursorKey
	}
	processKeyOnce.Do(func() {
		processKey = make([]byte, 32)
		if _, err := rand.Read(processKey); err != nil {
			panic("readmodel: no randomness for cursor key: " + err.Error())
		}
	})
	return processKey
}

// cursorContext is everything a cursor is bound to, in canonical form.
func cursorContext(endpoint, sort string, p auth.Principal, filters string) string {
	return strings.Join([]string{"v" + cursorVersion, endpoint, sort, string(p.Role), p.ID.String(), filters}, "\n")
}

func (s *Service) mac(context, position string) []byte {
	m := hmac.New(sha256.New, s.cursorKey())
	m.Write([]byte(context))
	m.Write([]byte{0})
	m.Write([]byte(position))
	return m.Sum(nil)[:cursorMACBytes]
}

func (s *Service) sealCursor(context, position string) string {
	enc := base64.RawURLEncoding
	return cursorVersion + "." + enc.EncodeToString([]byte(position)) + "." + enc.EncodeToString(s.mac(context, position))
}

// openCursor verifies a cursor against the current request context and
// returns its position. Every failure is the same INVALID_REQUEST so the
// response does not reveal which binding differed.
func (s *Service) openCursor(context, token string) (string, error) {
	if len(token) == 0 || len(token) > maxCursorLen {
		return "", errBadCursor
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != cursorVersion {
		return "", errBadCursor
	}
	enc := base64.RawURLEncoding
	pos, err1 := enc.DecodeString(parts[1])
	tag, err2 := enc.DecodeString(parts[2])
	if err1 != nil || err2 != nil || len(tag) != cursorMACBytes {
		return "", errBadCursor
	}
	if !hmac.Equal(tag, s.mac(context, string(pos))) {
		return "", errBadCursor
	}
	return string(pos), nil
}

// CheckCursorShape is the syntactic check done while parsing a query; the
// binding is verified by the service, which knows the caller.
func CheckCursorShape(token string) error {
	if len(token) == 0 || len(token) > maxCursorLen || strings.Count(token, ".") != 2 || !strings.HasPrefix(token, cursorVersion+".") {
		return errBadCursor
	}
	for _, r := range token {
		if !(r == '.' || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return errBadCursor
		}
	}
	return nil
}

// filterKey is the normalized filter set of an order query (cohort
// included; limit excluded).
func (q OrderQuery) filterKey() string {
	st := make([]string, 0, len(q.Statuses))
	for _, s := range q.Statuses {
		st = append(st, string(s))
	}
	slices.Sort(st)
	active := "any"
	if q.Active != nil {
		active = map[bool]string{true: "true", false: "false"}[*q.Active]
	}
	since := "-"
	if q.Since != nil {
		since = q.Since.UTC().Format(time.RFC3339Nano)
	}
	return "status=" + strings.Join(st, ",") + ";active=" + active + ";since=" + since + ";cohort=" + uuidOrDash(q.Cohort)
}

func (q RiderQuery) filterKey() string { return "cohort=" + uuidOrDash(q.Cohort) }

func uuidOrDash(u *uuid.UUID) string {
	if u == nil {
		return "-"
	}
	return u.String()
}

func orderPosition(c Cursor) string {
	return c.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()
}

func parseOrderPosition(pos string) (Cursor, error) {
	ts, id, ok := strings.Cut(pos, "|")
	if !ok {
		return Cursor{}, errBadCursor
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return Cursor{}, errBadCursor
	}
	u, err := uuid.Parse(id)
	if err != nil || len(id) != 36 {
		return Cursor{}, errBadCursor
	}
	return Cursor{CreatedAt: t.UTC(), ID: u}, nil
}

func parseRiderPosition(pos string) (uuid.UUID, error) {
	u, err := uuid.Parse(pos)
	if err != nil || len(pos) != 36 {
		return uuid.Nil, errBadCursor
	}
	return u, nil
}
