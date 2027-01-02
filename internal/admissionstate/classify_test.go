package admissionstate_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"syscall"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/isotopp/gonn/internal/admissionstate"
)

// codeError is an error with an SQLite result code, as modernc.org/sqlite
// returns it: a code and a message, but no errno.
type codeError struct{ code int }

func (e codeError) Error() string { return fmt.Sprintf("sqlite error (%d)", e.code) }
func (e codeError) Code() int     { return e.code }

// injectedError is shaped like the write fault of a gonnfaults build: an
// SQLite code that unwraps to the errno.
type injectedError struct {
	code  int
	errno syscall.Errno
}

func (e injectedError) Error() string { return fmt.Sprintf("injected (%d): %v", e.code, e.errno) }
func (e injectedError) Code() int     { return e.code }
func (e injectedError) Unwrap() error { return e.errno }

// failure is shaped like a failure of the article store, which says itself that
// it lasts until a restart.
type failure struct{ err error }

func (f failure) Error() string   { return f.err.Error() }
func (f failure) Unwrap() error   { return f.err }
func (f failure) Permanent() bool { return true }

var errDamaged = errors.New("damaged block")

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want admissionstate.Kind
	}{
		{"nil", nil, admissionstate.Unclassified},
		{"plain error", errors.New("no such table"), admissionstate.Unclassified},
		{"ENOSPC", syscall.ENOSPC, admissionstate.Temporary},
		{"EDQUOT", syscall.EDQUOT, admissionstate.Temporary},
		{"EIO", syscall.EIO, admissionstate.Permanent},
		{"EROFS", syscall.EROFS, admissionstate.Permanent},
		{"other errno", syscall.EBADF, admissionstate.Unclassified},
		{"wrapped EIO", fmt.Errorf("database sync failed: %w", &fs.PathError{Op: "sync", Path: "x", Err: syscall.EIO}), admissionstate.Permanent},
		{"wrapped ENOSPC", fmt.Errorf("write buffer article: %w", &fs.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}), admissionstate.Temporary},
		{"SQLITE_FULL", codeError{13}, admissionstate.Temporary},
		{"SQLITE_IOERR", codeError{10}, admissionstate.Permanent},
		{"SQLITE_IOERR_WRITE", codeError{778}, admissionstate.Permanent},
		{"SQLITE_IOERR_FSYNC", codeError{1034}, admissionstate.Permanent},
		{"SQLITE_READONLY", codeError{8}, admissionstate.Permanent},
		{"SQLITE_READONLY_DBMOVED", codeError{1032}, admissionstate.Permanent},
		{"SQLITE_CORRUPT", codeError{11}, admissionstate.Permanent},
		{"SQLITE_CORRUPT_INDEX", codeError{779}, admissionstate.Permanent},
		{"SQLITE_NOTADB", codeError{26}, admissionstate.Permanent},
		{"wrapped SQLITE_CORRUPT", fmt.Errorf("record batch: %w", codeError{11}), admissionstate.Permanent},
		{"SQLITE_BUSY", codeError{5}, admissionstate.Unclassified},
		{"SQLITE_CONSTRAINT_UNIQUE", codeError{2067}, admissionstate.Unclassified},
		{"wrapped SQLITE_FULL", fmt.Errorf("commit: %w", codeError{13}), admissionstate.Temporary},
		// What the article store calls a failure is one with any errno: a sync
		// that failed for lack of space, and damage, which has none.
		{"failure with ENOSPC", fmt.Errorf("record: %w", failure{syscall.ENOSPC}), admissionstate.Permanent},
		{"failure without errno", failure{errDamaged}, admissionstate.Permanent},
		// The errno decides where there is one: a quota exhausted under an
		// injected fault is temporary, though its code is SQLITE_IOERR_WRITE.
		{"injected EDQUOT", injectedError{778, syscall.EDQUOT}, admissionstate.Temporary},
		{"injected ENOSPC", injectedError{13, syscall.ENOSPC}, admissionstate.Temporary},
		{"injected EIO", injectedError{778, syscall.EIO}, admissionstate.Permanent},
		{"injected EROFS", injectedError{778, syscall.EROFS}, admissionstate.Permanent},
	} {
		if got := admissionstate.Classify(c.err); got != c.want {
			t.Errorf("Classify(%s: %v) = %s, want %s", c.name, c.err, got, c.want)
		}
	}
}

// openDatabase opens a modernc.org/sqlite database with one table.
func openDatabase(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// The real errors of modernc.org/sqlite carry only their code.
func TestClassifyRealSQLiteErrors(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "full.sqlite")
	db := openDatabase(t, "file:"+path)
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "CREATE TABLE t (v BLOB)"); err != nil {
		t.Fatal(err)
	}

	// A database that may not grow fails its writes with SQLITE_FULL, as
	// a full disk does.
	if _, err := db.ExecContext(ctx, "PRAGMA max_page_count = 2"); err != nil {
		t.Fatal(err)
	}
	_, err := db.ExecContext(ctx, "INSERT INTO t VALUES (zeroblob(65536))")
	if err == nil {
		t.Fatal("an insert past max_page_count succeeded")
	}
	if got := admissionstate.Classify(err); got != admissionstate.Temporary {
		t.Errorf("Classify(%v) = %s, want temporary", err, got)
	}

	readOnly := openDatabase(t, "file:"+path+"?mode=ro")
	_, err = readOnly.ExecContext(ctx, "INSERT INTO t VALUES (1)")
	if err == nil {
		t.Fatal("an insert into a read-only database succeeded")
	}
	if got := admissionstate.Classify(err); got != admissionstate.Permanent {
		t.Errorf("Classify(%v) = %s, want permanent", err, got)
	}
}

func TestKindString(t *testing.T) {
	for kind, want := range map[admissionstate.Kind]string{
		admissionstate.Unclassified: "unclassified",
		admissionstate.Temporary:    "temporary",
		admissionstate.Permanent:    "permanent",
	} {
		if got := kind.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", kind, got, want)
		}
	}
}
