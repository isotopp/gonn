package metadata

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func pendingControl(kind, scope, id string, received time.Time) PendingControl {
	return PendingControl{Kind: kind, Scope: scope, MessageID: id, Received: received}
}

// A schema 9 database gains an empty pending_controls table, and what is
// put there survives a reopen.
func TestPendingControlsUpgradeFromSchemaNine(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "version-nine.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, initialSchema+availabilityMigration+expiryMigration+groupNumberMigration+
		ownershipMigration+metabufStateMigration+`
PRAGMA user_version = 9;
INSERT INTO history (message_id, posted_at, posted_ns, arrived_at, arrived_ns)
VALUES ('<legacy@example.net>', 1740123000, 0, 1740123001, 0);
`); err != nil {
		_ = legacy.Close()
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if known, err := db.Known(ctx, "<legacy@example.net>"); err != nil || !known {
		t.Fatalf("legacy history was lost: %v, %v", known, err)
	}
	if count, err := db.CountPendingControls(ctx); err != nil || count != 0 {
		t.Fatalf("upgraded database has %d pending controls, %v", count, err)
	}
	control := PendingControl{Kind: "newgroup", Scope: "local.review", MessageID: "<new@example.net>", Moderated: true,
		Received: time.Unix(1740123002, 5)}
	if result, err := db.PutPendingControl(ctx, control, 10); err != nil || result != PendingStored {
		t.Fatalf("put = %v, %v", result, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	listed, err := db.PendingControls(ctx, 0)
	if err != nil || len(listed) != 1 || !reflect.DeepEqual(listed[0], control) {
		t.Fatalf("pending after reopen = %+v, %v", listed, err)
	}
}

// One entry is pending per (kind, scope): a newer control for the same key
// replaces the older, and other kinds and scopes are separate entries. The
// list is in order of receipt, and a limit lists the oldest.
func TestPendingControlNewerReplacesOlder(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	put := func(control PendingControl) {
		t.Helper()
		if result, err := db.PutPendingControl(ctx, control, 10); err != nil || result != PendingStored {
			t.Fatalf("put %+v = %v, %v", control, result, err)
		}
	}
	first := pendingControl("newgroup", "local.a", "<first@example.net>", at)
	removal := pendingControl("rmgroup", "local.a", "<removal@example.net>", at.Add(time.Second))
	other := pendingControl("newgroup", "local.b", "<other@example.net>", at.Add(2*time.Second))
	put(first)
	put(removal)
	put(other)
	replacement := pendingControl("newgroup", "local.a", "<replacement@example.net>", at.Add(3*time.Second))
	replacement.Moderated = true
	put(replacement)

	want := []PendingControl{removal, other, replacement}
	if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, want) {
		t.Fatalf("pending = %+v, %v; want %+v", listed, err, want)
	}
	if listed, err := db.PendingControls(ctx, 2); err != nil || !reflect.DeepEqual(listed, want[:2]) {
		t.Fatalf("first two pending = %+v, %v", listed, err)
	}
	if count, err := db.CountPendingControls(ctx); err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if _, found, err := db.PendingControl(ctx, first.MessageID); err != nil || found {
		t.Fatalf("replaced control still found: %v, %v", found, err)
	}
	if got, found, err := db.PendingControl(ctx, replacement.MessageID); err != nil || !found || got != replacement {
		t.Fatalf("lookup = %+v, %v, %v", got, found, err)
	}

	if deleted, err := db.DeletePendingControl(ctx, removal.MessageID); err != nil || !deleted {
		t.Fatalf("delete = %v, %v", deleted, err)
	}
	if deleted, err := db.DeletePendingControl(ctx, removal.MessageID); err != nil || deleted {
		t.Fatalf("second delete = %v, %v", deleted, err)
	}
	if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, want[1:]) {
		t.Fatalf("pending after delete = %+v, %v", listed, err)
	}
}

// Once limit entries are pending, a control for a new key is not stored,
// while a control replacing a pending entry still is. A Message-ID already
// pending is not stored again.
func TestPendingControlLimit(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	for i, want := range []PendingResult{PendingStored, PendingStored, PendingFull, PendingFull} {
		control := pendingControl("newgroup", fmt.Sprintf("local.g%d", i), fmt.Sprintf("<g%d@example.net>", i), at)
		if result, err := db.PutPendingControl(ctx, control, 2); err != nil || result != want {
			t.Fatalf("put %d = %v, %v; want %v", i, result, err, want)
		}
	}
	replacement := pendingControl("newgroup", "local.g1", "<g1-again@example.net>", at.Add(time.Second))
	if result, err := db.PutPendingControl(ctx, replacement, 2); err != nil || result != PendingStored {
		t.Fatalf("replacement while full = %v, %v", result, err)
	}
	duplicate := pendingControl("rmgroup", "local.g9", "<g0@example.net>", at)
	if result, err := db.PutPendingControl(ctx, duplicate, 10); err != nil || result != PendingDuplicate {
		t.Fatalf("duplicate Message-ID = %v, %v", result, err)
	}
	want := []PendingControl{pendingControl("newgroup", "local.g0", "<g0@example.net>", at), replacement}
	if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, want) {
		t.Fatalf("pending = %+v, %v", listed, err)
	}
}

// Importing moves a list in one transaction, without the limit, and
// importing the same list again changes nothing.
func TestImportPendingControls(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	controls := []PendingControl{
		pendingControl("newgroup", "local.a", "<a@example.net>", at),
		pendingControl("rmgroup", "local.b", "<b@example.net>", at.Add(time.Nanosecond)),
		pendingControl("newgroup", "local.c", "<c@example.net>", at.Add(2*time.Nanosecond)),
	}
	for range 2 {
		if err := db.ImportPendingControls(ctx, controls); err != nil {
			t.Fatal(err)
		}
		if listed, err := db.PendingControls(ctx, 0); err != nil || !reflect.DeepEqual(listed, controls) {
			t.Fatalf("imported = %+v, %v", listed, err)
		}
	}
}

// A control costs one write statement, whether none, a hundred or five
// thousand are pending: no statement rewrites or reads back the list.
func TestPendingControlCostsOneWrite(t *testing.T) {
	ctx := t.Context()
	var writes atomic.Int64
	db, err := OpenWithOptions(ctx, filepath.Join(t.TempDir(), "metadata.sqlite"), Options{
		Connector: func(base driver.Connector) driver.Connector {
			return &countingConnector{Connector: base, writes: &writes}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	at := time.Unix(1740123000, 0)
	pending := 0
	for _, target := range []int{0, 100, 5000} {
		var fill []PendingControl
		for ; pending < target; pending++ {
			fill = append(fill, pendingControl("newgroup", fmt.Sprintf("local.fill%d", pending), fmt.Sprintf("<fill%d@example.net>", pending), at))
		}
		if len(fill) > 0 {
			if err := db.ImportPendingControls(ctx, fill); err != nil {
				t.Fatal(err)
			}
		}
		for _, control := range []PendingControl{
			pendingControl("newgroup", fmt.Sprintf("local.new%d", target), fmt.Sprintf("<new%d@example.net>", target), at),
			pendingControl("newgroup", fmt.Sprintf("local.new%d", target), fmt.Sprintf("<again%d@example.net>", target), at),
		} {
			before := writes.Load()
			if result, err := db.PutPendingControl(ctx, control, 10000); err != nil || result != PendingStored {
				t.Fatalf("put with %d pending = %v, %v", pending, result, err)
			}
			if n := writes.Load() - before; n != 1 {
				t.Fatalf("a control with %d pending cost %d write statements, want 1", pending, n)
			}
		}
		pending++
	}
}

// countingConnector counts the statements executed for their effect,
// rather than queried for rows, on every connection of the pool.
type countingConnector struct {
	driver.Connector
	writes *atomic.Int64
}

func (c *countingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &countingConn{Conn: conn, writes: c.writes}, nil
}

type countingConn struct {
	driver.Conn
	writes *atomic.Int64
}

func (c *countingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.writes.Add(1)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c *countingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	stmt, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	return &countingStmt{Stmt: stmt, writes: c.writes}, nil
}

func (c *countingConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
}

type countingStmt struct {
	driver.Stmt
	writes *atomic.Int64
}

func (s *countingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	s.writes.Add(1)
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
}

func (s *countingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
}
