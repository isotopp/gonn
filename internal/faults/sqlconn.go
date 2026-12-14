//go:build gonnfaults

package faults

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"syscall"
)

// SQLite's result codes for a failed write, as its unix VFS returns them:
// a write that fails with ENOSPC, or writes short, is SQLITE_FULL, and any
// other failed write is SQLITE_IOERR_WRITE. modernc.org/sqlite returns them
// as *sqlite.Error, with Code() and the text below, but without the errno.
const (
	sqliteFull       = 13
	sqliteIOErrWrite = 10 | 3<<8
)

// writeError is an injected write failure. It reports the SQLite code
// through Code(), as *sqlite.Error does, and also unwraps to the errno, so
// that errors.Is(err, syscall.ENOSPC) holds. A real *sqlite.Error carries
// the code only.
type writeError struct {
	store string
	errno syscall.Errno
}

func (e *writeError) Code() int {
	if e.errno == syscall.ENOSPC {
		return sqliteFull
	}
	return sqliteIOErrWrite
}

func (e *writeError) Error() string {
	text := "disk I/O error"
	if e.Code() == sqliteFull {
		text = "database or disk is full"
	}
	return fmt.Sprintf("%s (%d): injected %s for %s: %v", text, e.Code(), errnoName(e.errno), e.store, e.errno)
}

func (e *writeError) Unwrap() error { return e.errno }

// connector opens connections whose writes the store's write fault fails.
type connector struct {
	base  driver.Connector
	set   *Set
	store string
}

func (c *connector) Connect(ctx context.Context) (driver.Conn, error) {
	base, err := c.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &conn{Conn: base, set: c.set, store: c.store}, nil
}

func (c *connector) Driver() driver.Driver { return c.base.Driver() }

// conn forwards to a modernc.org/sqlite connection and the optional
// interfaces it implements. database/sql uses a connection from one
// goroutine at a time, so its fields need no lock.
type conn struct {
	driver.Conn
	set   *Set
	store string
	inTx  bool
}

// Unwrap lets modernc.org/sqlite see the connection underneath.
func (c *conn) Unwrap() driver.Conn { return c.Conn }

// fault returns the error that a write outside a transaction fails with
// now, or nil.
func (c *conn) fault() error {
	if c.inTx {
		return nil
	}
	if errno := c.set.writeFault(c.store); errno != 0 {
		return &writeError{store: c.store, errno: errno}
	}
	return nil
}

// totalChanges is the number of rows the connection has changed since it
// opened.
func (c *conn) totalChanges(ctx context.Context) (int64, error) {
	rows, err := c.query(ctx, "SELECT total_changes()", nil)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	value := make([]driver.Value, 1)
	if err := rows.Next(value); err != nil {
		return 0, err
	}
	n, ok := value[0].(int64)
	if !ok {
		return 0, fmt.Errorf("total_changes() returned %T", value[0])
	}
	return n, nil
}

// guard runs a statement outside a transaction in a savepoint, and rolls it
// back and returns injected if it changed rows.
func (c *conn) guard(ctx context.Context, injected error, run func() (driver.Result, error)) (driver.Result, error) {
	before, err := c.totalChanges(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := c.exec(ctx, "SAVEPOINT gonnfaults", nil); err != nil {
		return nil, err
	}
	result, err := run()
	if after, countErr := c.totalChanges(ctx); err == nil && (countErr != nil || after != before) {
		_, rollbackErr := c.exec(ctx, "ROLLBACK TO gonnfaults", nil)
		_, releaseErr := c.exec(ctx, "RELEASE gonnfaults", nil)
		if rollbackErr != nil || releaseErr != nil {
			return nil, errors.Join(injected, rollbackErr, releaseErr)
		}
		return nil, injected
	}
	if _, releaseErr := c.exec(ctx, "RELEASE gonnfaults", nil); err == nil && releaseErr != nil {
		return nil, releaseErr
	}
	return result, err
}

func (c *conn) exec(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	execer, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return execer.ExecContext(ctx, query, args)
}

func (c *conn) query(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	queryer, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return queryer.QueryContext(ctx, query, args)
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if injected := c.fault(); injected != nil {
		return c.guard(ctx, injected, func() (driver.Result, error) { return c.exec(ctx, query, args) })
	}
	return c.exec(ctx, query, args)
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.query(ctx, query, args)
}

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *conn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	var s driver.Stmt
	var err error
	if preparer, ok := c.Conn.(driver.ConnPrepareContext); ok {
		s, err = preparer.PrepareContext(ctx, query)
	} else {
		s, err = c.Conn.Prepare(query)
	}
	if err != nil {
		return nil, err
	}
	return &stmt{Stmt: s, conn: c}, nil
}

func (c *conn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *conn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	changes, err := c.totalChanges(ctx)
	if err != nil {
		return nil, err
	}
	var t driver.Tx
	if beginner, ok := c.Conn.(driver.ConnBeginTx); ok {
		t, err = beginner.BeginTx(ctx, options)
	} else {
		t, err = c.Conn.Begin()
	}
	if err != nil {
		return nil, err
	}
	c.inTx = true
	return &tx{Tx: t, conn: c, changes: changes}, nil
}

func (c *conn) Ping(ctx context.Context) error {
	if pinger, ok := c.Conn.(driver.Pinger); ok {
		return pinger.Ping(ctx)
	}
	return nil
}

func (c *conn) ResetSession(ctx context.Context) error {
	if resetter, ok := c.Conn.(driver.SessionResetter); ok {
		return resetter.ResetSession(ctx)
	}
	return nil
}

func (c *conn) IsValid() bool {
	if validator, ok := c.Conn.(driver.Validator); ok {
		return validator.IsValid()
	}
	return true
}

// tx fails its commit while the store has a write fault, if the
// transaction changed rows. SQLite writes a transaction's log frames at
// its commit, which is where a full or failing disk shows. The failed
// commit leaves nothing behind, as SQLite's does.
type tx struct {
	driver.Tx
	conn    *conn
	changes int64
}

func (t *tx) Commit() error {
	t.conn.inTx = false
	if errno := t.conn.set.writeFault(t.conn.store); errno != 0 {
		changes, err := t.conn.totalChanges(context.Background())
		if err != nil || changes != t.changes {
			injected := &writeError{store: t.conn.store, errno: errno}
			if rollbackErr := t.Tx.Rollback(); rollbackErr != nil {
				return errors.Join(injected, rollbackErr)
			}
			return injected
		}
	}
	return t.Tx.Commit()
}

func (t *tx) Rollback() error {
	t.conn.inTx = false
	return t.Tx.Rollback()
}

// stmt fails its writes outside a transaction as conn.ExecContext does.
type stmt struct {
	driver.Stmt
	conn *conn
}

func (s *stmt) exec(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if execer, ok := s.Stmt.(driver.StmtExecContext); ok {
		return execer.ExecContext(ctx, args)
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	return s.Stmt.Exec(values)
}

func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	named := make([]driver.NamedValue, len(args))
	for i, value := range args {
		named[i] = driver.NamedValue{Ordinal: i + 1, Value: value}
	}
	return s.ExecContext(context.Background(), named)
}

func (s *stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if injected := s.conn.fault(); injected != nil {
		return s.conn.guard(ctx, injected, func() (driver.Result, error) { return s.exec(ctx, args) })
	}
	return s.exec(ctx, args)
}

func (s *stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if queryer, ok := s.Stmt.(driver.StmtQueryContext); ok {
		return queryer.QueryContext(ctx, args)
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	return s.Stmt.Query(values)
}
