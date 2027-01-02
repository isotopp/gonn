//go:build gonnfaults

package faults_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/isotopp/gonn/internal/faults"
)

// syncResult runs sync on file in the background and returns its result.
func syncResult(sync func(*os.File) error, file *os.File) <-chan error {
	done := make(chan error, 1)
	go func() { done <- sync(file) }()
	return done
}

func tempFile(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func TestSyncHoldLastsUntilTheFaultIsLifted(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	file := tempFile(t, filepath.Join(dir, "metadata.sqlite-wal"))
	writeFaults(t, dir, "sync metadata hold")
	done := syncResult(set.FileSync("metadata"), file)
	select {
	case err := <-done:
		t.Fatalf("held sync returned %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	writeFaults(t, dir)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("sync after the hold was lifted: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sync still held after the fault was lifted")
	}
}

func TestSyncFailureCarriesTheErrno(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	file := tempFile(t, filepath.Join(dir, "1.segment"))
	writeFaults(t, dir, "sync queue:a fail", "sync queue:b fail EROFS")
	for store, want := range map[string]syscall.Errno{"queue:a": syscall.EIO, "queue:b": syscall.EROFS} {
		err := set.FileSync(store)(file)
		var pathErr *os.PathError
		if !errors.Is(err, want) || !errors.As(err, &pathErr) || pathErr.Op != "sync" {
			t.Errorf("sync of %s: %v; want a sync PathError with %v", store, err, want)
		}
	}
	if err := set.FileSync("metadata")(file); err != nil {
		t.Errorf("sync of a store without a fault: %v", err)
	}
	writeFaults(t, dir)
	if err := set.FileSync("queue:a")(file); err != nil {
		t.Errorf("sync after the fault was lifted: %v", err)
	}
}

func TestCycbuffSyncFaultFindsTheBufferByFile(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	sync := set.CycbuffSync(dir)
	a := tempFile(t, filepath.Join(dir, "a.cycbuff"))
	b := tempFile(t, filepath.Join(dir, "b.cycbuff"))
	// Storage opens a new buffer under a staging name linked to the final one.
	if err := os.Link(filepath.Join(dir, "a.cycbuff"), filepath.Join(dir, "a.staged")); err != nil {
		t.Fatal(err)
	}
	staged := tempFile(t, filepath.Join(dir, "a.staged"))
	writeFaults(t, dir, "sync cycbuff:a fail EIO")
	for _, file := range []*os.File{a, staged} {
		if err := sync(file); !errors.Is(err, syscall.EIO) {
			t.Errorf("sync of %s: %v; want EIO", file.Name(), err)
		}
	}
	if err := sync(b); err != nil {
		t.Errorf("sync of another buffer: %v", err)
	}
}

func TestCycbuffWriteFaultFindsTheBufferByFile(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	write := set.CycbuffWrite(dir)
	a := tempFile(t, filepath.Join(dir, "a.cycbuff"))
	b := tempFile(t, filepath.Join(dir, "b.cycbuff"))
	if err := os.Link(filepath.Join(dir, "a.cycbuff"), filepath.Join(dir, "a.staged")); err != nil {
		t.Fatal(err)
	}
	staged := tempFile(t, filepath.Join(dir, "a.staged"))
	for _, errno := range []string{"ENOSPC", "EDQUOT", "EIO", "EROFS"} {
		writeFaults(t, dir, "write cycbuff:a "+errno)
		want := map[string]syscall.Errno{"ENOSPC": syscall.ENOSPC, "EDQUOT": syscall.EDQUOT, "EIO": syscall.EIO, "EROFS": syscall.EROFS}[errno]
		for _, file := range []*os.File{a, staged} {
			n, err := write(file, []byte("record"), 0)
			var pathErr *os.PathError
			if n != 0 || !errors.Is(err, want) || !errors.As(err, &pathErr) || pathErr.Op != "write" {
				t.Errorf("write to %s with %s = %d, %v; want a failed write with %v", file.Name(), errno, n, err, want)
			}
		}
		if n, err := write(b, []byte("record"), 0); n != 6 || err != nil {
			t.Errorf("write to another buffer = %d, %v; want it written", n, err)
		}
	}
	writeFaults(t, dir)
	if n, err := write(a, []byte("lifted"), 0); n != 6 || err != nil {
		t.Fatalf("write after the fault was lifted = %d, %v", n, err)
	}
	got := make([]byte, 6)
	if _, err := a.ReadAt(got, 0); err != nil || string(got) != "lifted" {
		t.Fatalf("read back %q, %v; want the write to have reached the file", got, err)
	}
}

// openDatabase opens a SQLite database in dir through the store's write
// fault hook, as the metadata store does.
func openDatabase(t *testing.T, set *faults.Set, dir, store string) *sql.DB {
	t.Helper()
	uri := url.URL{Scheme: "file", Path: filepath.Join(dir, "test.sqlite")}
	params := uri.Query()
	params.Add("_pragma", "journal_mode(WAL)")
	uri.RawQuery = params.Encode()
	base, err := sqlite.NewConnector(uri.String())
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(set.Connector(store)(base))
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("CREATE TABLE entries (id INTEGER PRIMARY KEY, value TEXT)"); err != nil {
		t.Fatal(err)
	}
	return db
}

func rows(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM entries").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// expectWriteError checks an injected write error as T-08 will classify
// it: by the errno, and by the SQLite code real SQLite would report.
func expectWriteError(t *testing.T, what string, err error, errno syscall.Errno, code int) {
	t.Helper()
	var coded interface{ Code() int }
	if !errors.Is(err, errno) || !errors.As(err, &coded) || coded.Code() != code {
		t.Fatalf("%s: %v; want %v with SQLite code %d", what, err, errno, code)
	}
}

func TestWriteFaultFailsCommitsThatWrite(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	set := faults.Open(dir)
	db := openDatabase(t, set, dir, "metadata")
	writeFaults(t, dir, "write metadata ENOSPC")

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("INSERT INTO entries (value) VALUES ('in a transaction')"); err != nil {
		t.Fatalf("a write before the commit failed: %v", err)
	}
	expectWriteError(t, "commit", tx.Commit(), syscall.ENOSPC, 13)

	_, err = db.Exec("INSERT INTO entries (value) VALUES ('autocommit')")
	expectWriteError(t, "autocommit insert", err, syscall.ENOSPC, 13)

	stmt, err := db.Prepare("INSERT INTO entries (value) VALUES (?)")
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	_, err = stmt.Exec("prepared")
	expectWriteError(t, "prepared insert", err, syscall.ENOSPC, 13)

	if n := rows(t, db); n != 0 {
		t.Fatalf("%d rows written through failed writes", n)
	}
	read, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := read.QueryRow("SELECT COUNT(*) FROM entries").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if err := read.Commit(); err != nil {
		t.Fatalf("a read-only transaction failed to commit: %v", err)
	}

	writeFaults(t, dir, "write metadata EDQUOT")
	_, err = db.Exec("INSERT INTO entries (value) VALUES ('quota')")
	expectWriteError(t, "insert over quota", err, syscall.EDQUOT, 778)

	writeFaults(t, dir, "write queue:a EIO")
	if _, err := stmt.Exec("another store's fault"); err != nil {
		t.Fatalf("write with another store's fault: %v", err)
	}
	writeFaults(t, dir)
	if _, err := db.Exec("INSERT INTO entries (value) VALUES ('lifted')"); err != nil {
		t.Fatalf("write after the fault was lifted: %v", err)
	}
	if n := rows(t, db); n != 2 {
		t.Fatalf("%d rows; want the two written without a fault", n)
	}
}

func TestWriteFaultErrors(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	db := openDatabase(t, set, dir, "metadata")
	for name, want := range map[string]struct {
		errno syscall.Errno
		code  int
	}{
		"ENOSPC": {syscall.ENOSPC, 13},
		"EDQUOT": {syscall.EDQUOT, 778},
		"EIO":    {syscall.EIO, 778},
		"EROFS":  {syscall.EROFS, 778},
	} {
		writeFaults(t, dir, "write metadata "+name)
		_, err := db.Exec("INSERT INTO entries (value) VALUES ('x')")
		expectWriteError(t, name, err, want.errno, want.code)
	}
}

func TestFreeSpaceFault(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	writeFaults(t, dir, "space metadata 12345")
	if got, err := set.FreeSpace("metadata", dir); err != nil || got != 12345 {
		t.Fatalf("FreeSpace of the faulted store = %d, %v; want 12345", got, err)
	}
	if got, err := set.FreeSpace("queue:a", dir); err != nil || !closeTo(got, statfsAvailable(t, dir)) {
		t.Fatalf("FreeSpace of another store = %d, %v; want statfs", got, err)
	}
	writeFaults(t, dir)
	if got, err := set.FreeSpace("metadata", dir); err != nil || !closeTo(got, statfsAvailable(t, dir)) {
		t.Fatalf("FreeSpace after the fault was lifted = %d, %v; want statfs", got, err)
	}
}

// The hooks for a store that opens its files itself get the name of the file.
func TestStoreHooks(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	sync, write, space := set.StoreSync("articles"), set.StoreWrite("articles"), set.StoreSpace("articles")
	if err := errors.Join(sync("1.log"), write("1.log")); err != nil {
		t.Fatalf("without a fault: %v", err)
	}
	writeFaults(t, dir, "sync articles fail EROFS", "write articles EDQUOT", "space articles 12345")
	var pathErr *os.PathError
	if err := sync("1.log"); !errors.Is(err, syscall.EROFS) || !errors.As(err, &pathErr) || pathErr.Op != "sync" || pathErr.Path != "1.log" {
		t.Errorf("sync: %v", err)
	}
	if err := write("1.log"); !errors.Is(err, syscall.EDQUOT) || !errors.As(err, &pathErr) || pathErr.Op != "write" || pathErr.Path != "1.log" {
		t.Errorf("write: %v", err)
	}
	if free, err := space(dir); err != nil || free != 12345 {
		t.Errorf("space = %d, %v", free, err)
	}
	writeFaults(t, dir, "sync articles hold")
	done := make(chan error, 1)
	go func() { done <- sync("1.log") }()
	select {
	case err := <-done:
		t.Fatalf("held sync returned %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	writeFaults(t, dir)
	if err := <-done; err != nil {
		t.Errorf("sync after the hold was lifted: %v", err)
	}
}

func TestInvalidLinesAreIgnored(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	file := tempFile(t, filepath.Join(dir, "wal"))
	writeFaults(t, dir,
		"# a comment",
		"",
		"sync metadata explode",
		"write cycbuff:default",
		"write metadata ENOMEM",
		"space metadata lots",
		"stall metadata",
		"sync queue:a fail # the one valid line",
	)
	if err := set.FileSync("metadata")(file); err != nil {
		t.Errorf("an invalid line took effect: %v", err)
	}
	if err := set.FileSync("queue:a")(file); !errors.Is(err, syscall.EIO) {
		t.Errorf("the valid line after invalid ones: %v; want EIO", err)
	}
}

// The timer of the samples goes by the number while there is one, and else by the clock.
func TestTheSamplesGoByTheirNumber(t *testing.T) {
	dir := t.TempDir()
	timer := faults.Open(dir).SampleTimer()
	due := func(wait time.Duration, want bool) {
		t.Helper()
		limit := 50 * time.Millisecond
		if want {
			limit = 10 * time.Second
		}
		ticks, stop := timer(wait)
		defer stop()
		select {
		case <-ticks:
			if !want {
				t.Fatal("a sample is due")
			}
		case <-time.After(limit):
			if want {
				t.Fatal("no sample is due")
			}
		}
	}
	due(time.Hour, false)
	due(time.Millisecond, true)
	writeFaults(t, dir, "samples 1")
	due(time.Hour, true)
	due(time.Millisecond, false)
	writeFaults(t, dir, "samples 2")
	due(time.Hour, true)
	writeFaults(t, dir)
	due(time.Millisecond, true)
}
