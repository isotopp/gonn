package userdb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

const (
	// SessionLifetime is how long a session lasts without use.
	SessionLifetime = 30 * 24 * time.Hour
	// MaxSessions is how many sessions an account has at most.
	MaxSessions = 50
	// sessionUseInterval is how often the time of last use is written at
	// most, so that reading news does not write with each request.
	sessionUseInterval = time.Hour
)

// ErrNoSession means that the account has no such session, or that it has
// ended.
var ErrNoSession = errors.New("no such session")

// AddSession keeps a new session: the SHA-256 of its secret, and the mark of
// the password it was made with. It deletes the sessions that have expired,
// those made with another password, and, when there would be more than
// MaxSessions, the ones unused for the longest time.
func (d *DB) AddSession(ctx context.Context, secretHash [sha256.Size]byte, passwordMark string) error {
	now := time.Now()
	return d.transact(ctx, func(tx *sql.Tx) error {
		if err := expireSessions(ctx, tx, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE password <> ?1 OR secret_hash IN (
			SELECT secret_hash FROM sessions WHERE password = ?1
			ORDER BY last_used DESC, created DESC, rowid DESC LIMIT -1 OFFSET ?2)`,
			[]byte(passwordMark), MaxSessions-1); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO sessions (secret_hash, password, created, last_used) VALUES (?, ?, ?3, ?3)",
			secretHash[:], []byte(passwordMark), now.Unix())
		return err
	})
}

// UseSession returns the password mark of a session and notes its use. It
// writes the time only once an hour, and then says that it renewed the
// session. Without the session, or after SessionLifetime without use, the
// error is ErrNoSession.
//
// A time that cannot be written, as on a full disk, is logged and no error,
// so that the user can still read. The next use tries again.
func (d *DB) UseSession(ctx context.Context, secretHash [sha256.Size]byte) (passwordMark string, renewed bool, err error) {
	now := time.Now()
	var mark []byte
	var unused time.Duration
	err = d.transact(ctx, func(tx *sql.Tx) error {
		var lastUsed int64
		err := tx.QueryRowContext(ctx, "SELECT password, last_used FROM sessions WHERE secret_hash = ?", secretHash[:]).Scan(&mark, &lastUsed)
		unused = now.Sub(time.Unix(lastUsed, 0))
		if errors.Is(err, sql.ErrNoRows) || err == nil && unused >= SessionLifetime {
			return ErrNoSession
		}
		return err
	})
	if err != nil {
		return "", false, err
	}
	if unused < sessionUseInterval {
		return string(mark), false, nil
	}
	err = d.transact(ctx, func(tx *sql.Tx) error {
		if err := expireSessions(ctx, tx, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE sessions SET last_used = ? WHERE secret_hash = ?", now.Unix(), secretHash[:])
		return err
	})
	return string(mark), err == nil, nil
}

// RemoveSession ends a session. A missing one is no error.
func (d *DB) RemoveSession(ctx context.Context, secretHash [sha256.Size]byte) error {
	return d.transact(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE secret_hash = ?", secretHash[:])
		return err
	})
}

func expireSessions(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE last_used <= ?", now.Add(-SessionLifetime).Unix())
	return err
}

// CountSessions counts the sessions that were made with a password and have not ended.
func (d *DB) CountSessions(ctx context.Context, passwordMark string) (count int, err error) {
	err = d.transact(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT count(*) FROM sessions WHERE password = ? AND last_used > ?",
			[]byte(passwordMark), time.Now().Add(-SessionLifetime).Unix()).Scan(&count)
	})
	return count, err
}
