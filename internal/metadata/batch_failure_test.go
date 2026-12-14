package metadata

import (
	"bytes"
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gonn/internal/spool"
)

// Filings that share a transaction share its fate when the disk fails: a
// write that fails in the middle of a batch, or at its commit, leaves none
// of the batch's filings visible, and none of them consumes an article
// number. The cycbuff has taken the bodies by then, and keeps them: its
// write position stays past them, the retried filings get new tokens, and
// every token the metadata knows reads its own body, also after both stores
// are reopened (US-05 of the test review).
//
// The fault is a connector in front of SQLite (failingConnector). This test
// is in the package so that it can queue filings behind a held one with
// the batcher's Submit, which puts them into one batch for certain.

func TestFailedBatchLeavesNoFilingAndTheSpoolConsistent(t *testing.T) {
	for _, point := range []failurePoint{failInStatement, failAtCommit} {
		t.Run(point.String(), func(t *testing.T) {
			ctx := t.Context()
			dir := t.TempDir()
			spoolPath, metadataPath := filepath.Join(dir, "default.cycbuff"), filepath.Join(dir, "metadata.sqlite")
			if err := spool.Create(spoolPath, 1<<20); err != nil {
				t.Fatal(err)
			}
			buffer, err := spool.Open(spoolPath)
			if err != nil {
				t.Fatal(err)
			}
			faults := &failingConnector{}
			store, err := OpenWithOptions(ctx, metadataPath, Options{Connector: faults.wrap})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = store.Close() }()
			defer func() { _ = buffer.Close() }()

			bodies := map[string][]byte{}
			// article stores a body for id in the cycbuff and returns the
			// filing of it.
			article := func(id, text string) Article {
				t.Helper()
				body := []byte("Newsgroups: local.test\r\nMessage-ID: " + id + "\r\n\r\n" + text + "\r\n")
				token, err := buffer.Store(body)
				if err != nil {
					t.Fatal(err)
				}
				bodies[id] = body
				return Article{History: failureHistory(id), Body: &BodyMetadata{
					Token: token, Newsgroups: []string{"local.test"}, FiledGroups: []string{"local.test"},
				}}
			}
			if err := store.File(ctx, article("<before@example.net>", "filed alone"), ""); err != nil {
				t.Fatal(err)
			}

			// Hold the filing goroutine in a filing of its own, so that the
			// batch queues up behind it and runs as one transaction.
			held, release := make(chan struct{}), make(chan struct{})
			holder := store.filings.Submit(ctx, &recordRequest{ctx: ctx, article: article("<holder@example.net>", "holds the writer"),
				apply: func(*Filing) error { close(held); <-release; return nil }})
			<-held
			before := store.FilingStats()
			var ids []string
			var waits []func() error
			for i := range 5 {
				id := fmt.Sprintf("<batch-%d@example.net>", i)
				ids = append(ids, id)
				waits = append(waits, store.filings.Submit(ctx, &recordRequest{ctx: ctx, article: article(id, "fails with its batch")}))
			}
			// The third filing's write fails, or the commit after all five.
			faults.set(ids[2], point)
			close(release)
			if err := holder(); err != nil {
				t.Fatalf("the holding filing, in a batch of its own: %v", err)
			}
			for i, wait := range waits {
				if err := wait(); err == nil {
					t.Errorf("%s reported filed, in a batch whose write failed", ids[i])
				}
			}
			// The holder's batch is counted once it has run, so it is one of
			// the two batches since before.
			if after := store.FilingStats(); after.Batches-before.Batches != 2 || after.Items-before.Items != 6 {
				t.Fatalf("the holder and the five filings ran in %d batches of %d items; want the five in one",
					after.Batches-before.Batches, after.Items-before.Items)
			}
			faults.set("", failNowhere)

			for _, id := range ids {
				if known, err := store.Known(ctx, id); err != nil || known {
					t.Fatalf("Known(%s) after its batch failed = %v, %v", id, known, err)
				}
				if _, err := store.Lookup(ctx, id); !errors.Is(err, ErrUnknown) {
					t.Fatalf("Lookup(%s) after its batch failed = %v; want unknown", id, err)
				}
			}
			expectGroup(t, store, 2)
			// The cycbuff kept the failed batch's bodies, so its write
			// position is past them.
			orphansEnd := buffer.End()

			// Retried, the filings get new tokens past the old bodies and
			// the next article numbers.
			for _, id := range ids {
				if err := store.File(ctx, article(id, "filed on the retry"), ""); err != nil {
					t.Fatalf("retry of %s: %v", id, err)
				}
			}
			expectGroup(t, store, 7)
			expectBodies(t, store, buffer, bodies, orphansEnd, ids)
			end := buffer.End()

			// Both stores reopen to the same state, and filing goes on
			// after the last body.
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			if err := buffer.Close(); err != nil {
				t.Fatal(err)
			}
			if buffer, err = spool.Open(spoolPath); err != nil {
				t.Fatal(err)
			}
			if store, err = OpenWithOptions(ctx, metadataPath, Options{}); err != nil {
				t.Fatal(err)
			}
			if buffer.End() < end {
				t.Fatalf("reopened cycbuff resumes at %d, before its last body ended at %d", buffer.End(), end)
			}
			expectBodies(t, store, buffer, bodies, orphansEnd, ids)
			if err := store.File(ctx, article("<after@example.net>", "filed after the reopen"), ""); err != nil {
				t.Fatal(err)
			}
			expectGroup(t, store, 8)
			expectBodies(t, store, buffer, bodies, end, []string{"<after@example.net>"})
			expectBodies(t, store, buffer, bodies, 0, []string{"<before@example.net>", "<holder@example.net>"})
		})
	}
}

func failureHistory(id string) History {
	at := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	return History{MessageID: id, PostedAt: at, ArrivedAt: at}
}

// expectGroup checks that local.test holds count articles, numbered 1 to
// count.
func expectGroup(t *testing.T, store *Store, count int64) {
	t.Helper()
	summary, err := store.GroupSummary(t.Context(), "local.test")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Count != count || summary.First != 1 || summary.High != count {
		t.Fatalf("local.test = %+v; want %d articles numbered 1 to %d", summary, count, count)
	}
}

// expectBodies checks that each article's token starts at or after from
// and reads the body last stored for it.
func expectBodies(t *testing.T, store *Store, buffer *spool.Buffer, bodies map[string][]byte, from int64, ids []string) {
	t.Helper()
	for _, id := range ids {
		article, err := store.Lookup(t.Context(), id)
		if err != nil {
			t.Fatalf("Lookup(%s): %v", id, err)
		}
		token := article.Body.Token
		if token.Position < from {
			t.Fatalf("%s is at %d, before %d", id, token.Position, from)
		}
		body, err := buffer.Read(token)
		if err != nil || !bytes.Equal(body, bodies[id]) {
			t.Fatalf("body of %s = %q, %v; want %q", id, body, err, bodies[id])
		}
	}
}

// failurePoint is where failingConnector fails a filing's transaction.
type failurePoint int

const (
	failNowhere failurePoint = iota
	// failInStatement fails the history insert of the chosen filing, and
	// rolls back the whole transaction, as SQLite may on an I/O error.
	failInStatement
	// failAtCommit fails the commit of the transaction that holds the
	// chosen filing, and rolls it back, where SQLite writes the log.
	failAtCommit
)

func (p failurePoint) String() string {
	return [...]string{"nowhere", "in a statement", "at the commit"}[p]
}

// diskError is the error SQLite returns for a failed write,
// SQLITE_IOERR_WRITE.
type diskError struct{}

func (diskError) Error() string { return "disk I/O error (778): injected" }
func (diskError) Code() int     { return 778 }

// failingConnector fails the transaction that files one Message-ID.
type failingConnector struct {
	mu    sync.Mutex
	id    string
	point failurePoint
}

func (f *failingConnector) set(id string, point failurePoint) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.id, f.point = id, point
}

// matches reports where a statement with args fails, if it files the
// chosen Message-ID.
func (f *failingConnector) matches(args []driver.NamedValue) failurePoint {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, arg := range args {
		if value, ok := arg.Value.(string); ok && f.point != failNowhere && value == f.id {
			return f.point
		}
	}
	return failNowhere
}

func (f *failingConnector) wrap(base driver.Connector) driver.Connector {
	return &failingBase{Connector: base, faults: f}
}

type failingBase struct {
	driver.Connector
	faults *failingConnector
}

func (c *failingBase) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &failingConn{Conn: conn, faults: c.faults}, nil
}

// failingConn is one connection; doomed is set while its transaction
// holds the chosen filing and must fail at its commit.
type failingConn struct {
	driver.Conn
	faults *failingConnector
	doomed bool
}

func (c *failingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *failingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *failingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	stmt, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	return &failingStmt{Stmt: stmt, conn: c}, nil
}

func (c *failingConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	c.doomed = false
	return &failingTx{Tx: tx, conn: c}, nil
}

// fail checks a statement's arguments, and rolls back the transaction and
// returns the disk error if the statement must fail.
func (c *failingConn) fail(ctx context.Context, args []driver.NamedValue) error {
	switch c.faults.matches(args) {
	case failInStatement:
		if _, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, "ROLLBACK", nil); err != nil {
			return errors.Join(diskError{}, err)
		}
		return diskError{}
	case failAtCommit:
		c.doomed = true
	}
	return nil
}

type failingTx struct {
	driver.Tx
	conn *failingConn
}

func (t *failingTx) Commit() error {
	if !t.conn.doomed {
		return t.Tx.Commit()
	}
	t.conn.doomed = false
	if err := t.Tx.Rollback(); err != nil {
		return errors.Join(diskError{}, err)
	}
	return diskError{}
}

type failingStmt struct {
	driver.Stmt
	conn *failingConn
}

func (s *failingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if err := s.conn.fail(ctx, args); err != nil {
		return nil, err
	}
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
}

func (s *failingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if err := s.conn.fail(ctx, args); err != nil {
		return nil, err
	}
	return s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
}
