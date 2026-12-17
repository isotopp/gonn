// Package userdb keeps what the web readers of a site store, such as their
// settings, read articles and sessions, in one SQLite database for each
// account.
//
// A Set opens the databases. A caller borrows one by its account ID and gives
// it back when its request is done; callers that borrow the same one at the
// same time share it. A database nobody borrows stays open for idleTime, and
// at most maxOpen are open at once.
//
// The databases run in WAL mode with synchronous=NORMAL, outside gonn's sync
// round: a power loss can lose the last changes of a user but does not damage
// the file, and filing articles never waits for readers. Each database has one
// connection, so only the devices of one user ever wait for each other.
//
// # Locks
//
// A Set's lock guards which databases are open. It is not held while one is
// opened, used or closed, so no user waits for another's database. Under it
// the package takes no other lock than that of its log.
package userdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
)

const (
	// maxOpen is how many databases are open at once at most. Each costs
	// memory and three file descriptors.
	maxOpen = 64
	// idleTime is how long a database nobody borrows stays open.
	idleTime = 10 * time.Minute
	// logInterval is how often an account's database errors are logged at
	// most.
	logInterval = time.Minute
)

var (
	// ErrNoDatabase means that the account has no database: none was made
	// yet, it was removed, or the account ID is not one gonn gives.
	ErrNoDatabase = errors.New("no user database")
	// ErrClosed means that the Set is closed.
	ErrClosed = errors.New("user databases are closed")
	// ErrFailed means that an account's database cannot be used, such as a
	// damaged one. The package has logged the cause, so a caller need not.
	ErrFailed = errors.New("user database failed")
)

var (
	accountID = regexp.MustCompile(`^[0-9a-f]{32}$`)
	// fileName matches the files of a database, with the account ID first.
	fileName = regexp.MustCompile(`^([0-9a-f]{32})\.sqlite(-wal|-shm|-journal)?$`)
	// fileSuffixes are the files SQLite puts beside a database, after the
	// database itself.
	fileSuffixes = []string{"", "-wal", "-shm", "-journal"}
)

// Set is the users' databases in one directory. Its methods can be called at
// the same time.
type Set struct {
	dir string

	mu sync.Mutex
	// open are the databases in use by account ID. A removed one leaves it
	// at once, also while it is borrowed.
	open map[string]*database
	// count is how many databases hold one of the maxOpen places: those in
	// open and the removed ones still borrowed.
	count int
	// freed is closed, and replaced, when a waiting Borrow may find a place.
	freed  chan struct{}
	closed bool

	logMu  sync.Mutex
	logged map[string]time.Time
}

// database is an open database, or one being opened or closed. The Set's lock
// guards users, idle, idleSince and closing.
type database struct {
	account string
	// opened is closed when the opening has ended. It set sql or err, which
	// do not change afterwards.
	opened chan struct{}
	sql    *sql.DB
	err    error

	users     int
	idle      *time.Timer
	idleSince time.Time
	// closing is set before the database is closed, and done is closed
	// after it.
	closing bool
	done    chan struct{}
	removed atomic.Bool
}

// DB is a borrowed database. It can be used until Return.
type DB struct {
	set      *Set
	database *database
	returned atomic.Bool
}

// Open returns the databases in dir, which need not exist. It opens none.
func Open(dir string) *Set {
	return &Set{dir: dir, open: make(map[string]*database), freed: make(chan struct{}), logged: make(map[string]time.Time)}
}

// Borrow returns the database of an account, which the caller must give back
// with Return. It creates a missing one, so the caller must know that the
// account exists; BorrowExisting is for an ID from a request. When maxOpen
// databases are borrowed, it waits until one is given back or ctx ends.
func (s *Set) Borrow(ctx context.Context, account string) (*DB, error) {
	return s.borrow(ctx, account, true)
}

// BorrowExisting is Borrow without creating anything: for an account without
// a database, or a string that is no account ID, it returns ErrNoDatabase.
func (s *Set) BorrowExisting(ctx context.Context, account string) (*DB, error) {
	return s.borrow(ctx, account, false)
}

func (s *Set) borrow(ctx context.Context, account string, create bool) (*DB, error) {
	if !accountID.MatchString(account) {
		return nil, fmt.Errorf("%w: invalid account ID %q", ErrNoDatabase, account)
	}
	if !create {
		// Look first, so an invented ID does not close another's database.
		if _, err := os.Lstat(s.path(account)); errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNoDatabase
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrClosed
		}
		var wait <-chan struct{}
		d := s.open[account]
		switch {
		case d != nil && d.closing:
			wait = d.done
		case d != nil:
			d.users++
			if d.idle != nil {
				d.idle.Stop()
			}
			s.mu.Unlock()
			select {
			case <-d.opened:
			case <-ctx.Done():
				s.giveBack(d)
				return nil, ctx.Err()
			}
			if create && errors.Is(d.err, fs.ErrNotExist) {
				continue // opened by a BorrowExisting
			}
			return s.lend(d)
		case s.count < maxOpen:
			d = &database{account: account, users: 1, opened: make(chan struct{}), done: make(chan struct{})}
			s.open[account] = d
			s.count++
			s.mu.Unlock()
			s.openDatabase(d, create)
			return s.lend(d)
		default:
			if idle := s.longestIdle(); idle != nil {
				idle.closing = true
				s.mu.Unlock()
				_ = s.closeDatabase(idle)
				continue
			}
			wait = s.freed
		}
		s.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Count returns how many databases are open, at most maxOpen. Those being
// opened or closed count too.
func (s *Set) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count
}

// openDatabase opens d, and takes it out of the Set again if that fails.
func (s *Set) openDatabase(d *database, create bool) {
	db, err := openFile(s.path(d.account), create)
	switch {
	case err == nil:
	case !create && errors.Is(err, fs.ErrNotExist):
		err = fmt.Errorf("%w: %w", ErrNoDatabase, err)
	default:
		s.logFailure(d.account, err)
		err = fmt.Errorf("%w: account %s: open it: %w", ErrFailed, d.account, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d.sql, d.err = db, err
	if err != nil {
		delete(s.open, d.account)
		s.release()
	}
	close(d.opened)
}

// lend returns d to a borrower already counted in its users, or the error
// with which its opening ended.
func (s *Set) lend(d *database) (*DB, error) {
	if d.err != nil {
		return nil, d.err
	}
	return &DB{set: s, database: d}, nil
}

// longestIdle requires the lock. It returns the open database unused for the
// longest time, or nil when all are in use.
func (s *Set) longestIdle() *database {
	var longest *database
	for _, d := range s.open {
		if d.users == 0 && !d.closing && (longest == nil || d.idleSince.Before(longest.idleSince)) {
			longest = d
		}
	}
	return longest
}

// release requires the lock. It frees the place of a database that is no
// longer open.
func (s *Set) release() {
	s.count--
	s.wake()
}

// wake requires the lock. It lets the waiting borrowers look for a place.
func (s *Set) wake() {
	close(s.freed)
	s.freed = make(chan struct{})
}

// Return gives the database back. Only the first call counts.
func (d *DB) Return() {
	if !d.returned.Swap(true) {
		d.set.giveBack(d.database)
	}
}

// giveBack ends one use of d. After the last one d becomes idle, or is closed
// if it was removed or the Set is closed.
func (s *Set) giveBack(d *database) {
	s.mu.Lock()
	d.users--
	if d.users > 0 || d.err != nil {
		s.mu.Unlock()
		return
	}
	if s.closed || d.removed.Load() {
		d.closing = true
		s.mu.Unlock()
		_ = s.closeDatabase(d)
		return
	}
	d.idleSince = time.Now()
	d.idle = time.AfterFunc(idleTime, func() { s.closeIdle(d) })
	s.wake()
	s.mu.Unlock()
}

// closeIdle closes d unless it was used since its timer was set.
func (s *Set) closeIdle(d *database) {
	s.mu.Lock()
	if d.users > 0 || d.closing || time.Since(d.idleSince) < idleTime {
		s.mu.Unlock()
		return
	}
	d.closing = true
	s.mu.Unlock()
	_ = s.closeDatabase(d)
}

// closeDatabase closes d, whose closing the caller has set, and frees its
// place.
func (s *Set) closeDatabase(d *database) error {
	if d.idle != nil {
		d.idle.Stop()
	}
	err := d.sql.Close()
	if err != nil {
		s.logFailure(d.account, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[d.account] == d {
		delete(s.open, d.account)
	}
	s.release()
	close(d.done)
	return err
}

// settling requires the lock. While d is being opened or closed, it returns a
// channel that is closed when that has ended, otherwise nil.
func (d *database) settling() <-chan struct{} {
	switch {
	case d.closing:
		return d.done
	case d.sql == nil:
		return d.opened
	default:
		return nil
	}
}

// Remove deletes the database of an account with the files beside it. A
// missing one is no error. Whoever has borrowed it gets ErrNoDatabase from
// then on.
func (s *Set) Remove(account string) error {
	if !accountID.MatchString(account) {
		return fmt.Errorf("invalid account ID %q", account)
	}
	s.mu.Lock()
	d := s.open[account]
	// While SQLite opens or closes the database, it can create and delete
	// files itself.
	for d != nil {
		wait := d.settling()
		if wait == nil {
			break
		}
		s.mu.Unlock()
		<-wait
		s.mu.Lock()
		d = s.open[account]
	}
	// The files go under the lock, so no Borrow creates a new database in
	// between. SQLite does not touch them when it closes the old one, as it
	// sees that its file is no longer the one at that path.
	var err error
	for _, suffix := range fileSuffixes {
		if removeErr := os.Remove(s.path(account) + suffix); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}
	if d == nil {
		s.mu.Unlock()
		return err
	}
	d.removed.Store(true)
	delete(s.open, account)
	idle := d.users == 0
	d.closing = idle
	s.mu.Unlock()
	if idle {
		_ = s.closeDatabase(d)
	}
	return err
}

// RemoveExcept removes the databases of all accounts but those given. It
// touches only regular files with the exact name of a database or of a file
// SQLite puts beside one. The caller must be sure of its list: an empty one
// removes every database.
func (s *Set) RemoveExcept(accounts []string) error {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var others []string
	for _, entry := range entries {
		match := fileName.FindStringSubmatch(entry.Name())
		if match == nil || !entry.Type().IsRegular() || slices.Contains(accounts, match[1]) || slices.Contains(others, match[1]) {
			continue
		}
		others = append(others, match[1])
	}
	err = nil
	for _, account := range others {
		if removeErr := s.Remove(account); removeErr != nil {
			err = errors.Join(err, removeErr)
			continue
		}
		slog.Info("removed the user database of a missing account", "account", account)
	}
	return err
}

// Close closes the databases nobody has borrowed and refuses to lend any
// more. A borrowed one is closed when it is given back, for which Close does
// not wait.
func (s *Set) Close() error {
	s.mu.Lock()
	s.closed = true
	s.wake()
	var idle, closing []*database
	for _, d := range s.open {
		switch {
		case d.closing:
			closing = append(closing, d)
		case d.users == 0:
			d.closing = true
			idle = append(idle, d)
		}
	}
	s.mu.Unlock()
	var err error
	for _, d := range idle {
		err = errors.Join(err, s.closeDatabase(d))
	}
	for _, d := range closing {
		<-d.done
	}
	return err
}

// transact runs fn in one transaction, which it rolls back if fn fails. The
// transaction has the database's only connection, so fn must use tx alone and
// do nothing slow. An error of the database is logged; one fn makes itself
// is only returned.
func (d *DB) transact(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if d.returned.Load() {
		return errors.New("the user database was already given back")
	}
	if d.database.removed.Load() {
		return ErrNoDatabase
	}
	failed, err := runTransaction(ctx, d.database.sql, fn)
	switch {
	case d.database.removed.Load():
		return ErrNoDatabase
	case failed && ctx.Err() != nil:
		return ctx.Err()
	case failed:
		d.set.logFailure(d.database.account, err)
		return fmt.Errorf("%w: account %s: %w", ErrFailed, d.database.account, err)
	}
	return err
}

// runTransaction is transact without its checks. failed tells an error of the
// database from one fn made.
func runTransaction(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) (failed bool, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return true, err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		_, ofDatabase := errors.AsType[*sqlite.Error](err)
		return ofDatabase || ctx.Err() != nil && errors.Is(err, ctx.Err()), err
	}
	err = tx.Commit()
	return err != nil, err
}

// logFailure logs an error of an account's database unless one was logged
// within logInterval. Its file tells the operator what to repair.
func (s *Set) logFailure(account string, err error) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	now := time.Now()
	for other, at := range s.logged {
		if now.Sub(at) >= logInterval {
			delete(s.logged, other)
		}
	}
	if _, recent := s.logged[account]; recent {
		return
	}
	s.logged[account] = now
	slog.Error("user database failed", "account", account, "file", s.path(account), "error", err)
}

func (s *Set) path(account string) string {
	return filepath.Join(s.dir, account+".sqlite")
}
