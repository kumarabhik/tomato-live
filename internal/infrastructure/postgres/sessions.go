package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tomatolive/internal/application/location"
)

// SessionStore implements location.SessionStore: the durable rider session
// epoch (riders.session_epoch) plus per-rider coordination of rotation and
// cold cache hydration (design §6, D11, I16).
//
// Coordination uses a session-level advisory lock on a dedicated pooled
// connection with a bounded wait. No order/rider business row lock is held
// across the Redis calls made inside fn: Rotate's UPDATE runs as its own
// autocommit statement on this connection.
type SessionStore struct {
	Pool *pgxpool.Pool
	// LockWait bounds the advisory-lock wait (default 2s).
	LockWait time.Duration
}

const sessionLockNS = "tomato.rider_session:"

// ErrSessionLockTimeout means another rotation/hydration held the rider's
// coordination lock for longer than LockWait.
var ErrSessionLockTimeout = errors.New("rider session coordination lock timeout")

// WithSessionLock runs fn while holding the rider's coordination lock.
func (s *SessionStore) WithSessionLock(ctx context.Context, rider uuid.UUID, fn func(ctx context.Context, tx location.SessionTx) error) (err error) {
	wait := s.LockWait
	if wait <= 0 {
		wait = 2 * time.Second
	}
	actx, cancel := context.WithTimeout(ctx, wait+time.Second)
	defer cancel()
	conn, err := s.Pool.Acquire(actx)
	if err != nil {
		return fmt.Errorf("acquire session connection: %w", err)
	}
	healthy := true
	defer func() {
		if !healthy {
			// Unlock state unknown: never return this session to the pool.
			_ = conn.Conn().Close(context.Background())
		}
		conn.Release()
	}()
	key := sessionLockNS + rider.String()
	if _, err := conn.Exec(actx, `SELECT set_config('lock_timeout', $1, false)`, fmt.Sprintf("%dms", wait.Milliseconds())); err != nil {
		healthy = false
		return err
	}
	if _, err := conn.Exec(actx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, key); err != nil {
		healthy = isLockTimeout(err) // a timed-out lock attempt leaves nothing held
		if isLockTimeout(err) {
			return ErrSessionLockTimeout
		}
		return fmt.Errorf("session lock: %w", err)
	}
	defer func() {
		uctx, ucancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer ucancel()
		var ok bool
		if uerr := conn.QueryRow(uctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, key).Scan(&ok); uerr != nil || !ok {
			healthy = false
		}
		if _, rerr := conn.Exec(uctx, `RESET lock_timeout`); rerr != nil {
			healthy = false
		}
	}()
	return fn(ctx, sessionTx{conn: conn.Conn(), rider: rider})
}

type sessionTx struct {
	conn  *pgx.Conn
	rider uuid.UUID
}

// CurrentEpoch reads the durable epoch.
func (t sessionTx) CurrentEpoch(ctx context.Context) (int64, error) {
	var e int64
	err := t.conn.QueryRow(ctx, `SELECT session_epoch FROM riders WHERE actor_id=$1`, t.rider).Scan(&e)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, location.ErrUnknownRider
	}
	return e, err
}

// Rotate increments the durable epoch (one short autocommit statement).
func (t sessionTx) Rotate(ctx context.Context) (int64, error) {
	var e int64
	err := t.conn.QueryRow(ctx, `UPDATE riders SET session_epoch = session_epoch + 1 WHERE actor_id=$1 RETURNING session_epoch`, t.rider).Scan(&e)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, location.ErrUnknownRider
	}
	return e, err
}
