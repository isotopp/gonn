package walsync_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/isotopp/gonn/internal/walsync"
)

// fileSyncs stands in for the system call with which a Syncer flushes a
// file. It records the base names of the files it was given and fails while
// fail is set.
type fileSyncs struct {
	mu    sync.Mutex
	names []string
	fail  error
}

func (f *fileSyncs) sync(file *os.File) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.names = append(f.names, filepath.Base(file.Name()))
	return f.fail
}

// take returns the files synced since the last call.
func (f *fileSyncs) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := f.names
	f.names = nil
	return names
}

func (f *fileSyncs) setFail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

// fixture is a database in WAL mode with synchronous=NORMAL, as the stores
// open theirs, and a Syncer watching it.
type fixture struct {
	path   string
	db     *sql.DB
	syncer *walsync.Syncer
	syncs  *fileSyncs
	// wal and dir are the base names the Syncer syncs.
	wal, dir string
}

func openDatabase(t *testing.T, path string, wal bool) *sql.DB {
	t.Helper()
	uri := url.URL{Scheme: "file", Path: path}
	params := uri.Query()
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "synchronous(NORMAL)")
	if wal {
		params.Add("_pragma", "journal_mode(WAL)")
	}
	walsync.AddPragmas(params, 10000)
	uri.RawQuery = params.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func openFixture(t *testing.T, wal bool) *fixture {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.sqlite")
	f := &fixture{
		path: path, db: openDatabase(t, path, wal), syncs: &fileSyncs{},
		wal: "test.sqlite-wal", dir: filepath.Base(dir),
	}
	syncer, err := walsync.Open(t.Context(), f.db, path, f.syncs.sync)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syncer.Close() })
	f.syncer = syncer
	return f
}

func (f *fixture) exec(t *testing.T, query string) {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) commit(t *testing.T) {
	t.Helper()
	f.exec(t, "CREATE TABLE IF NOT EXISTS t (v INTEGER)")
	f.exec(t, "INSERT INTO t (v) VALUES (1)")
}

func (f *fixture) sync(t *testing.T) {
	t.Helper()
	if err := f.syncer.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) wantSynced(t *testing.T, want ...string) {
	t.Helper()
	if got := f.syncs.take(); !slices.Equal(got, want) {
		t.Fatalf("synced %q; want %q", got, want)
	}
}

func TestChangedFollowsCommitsAndSyncs(t *testing.T) {
	f := openFixture(t, true)
	if f.syncer.Changed() {
		t.Fatal("Changed = true right after Open; want false")
	}
	f.commit(t)
	if !f.syncer.Changed() {
		t.Fatal("Changed = false after a commit; want true")
	}
	f.sync(t)
	if f.syncer.Changed() {
		t.Fatal("Changed = true after Sync; want false")
	}
	f.commit(t)
	if !f.syncer.Changed() {
		t.Fatal("Changed = false after a commit following Sync; want true")
	}
}

func TestSyncWithoutCommitsSyncsNoFile(t *testing.T) {
	f := openFixture(t, true)
	f.sync(t)
	f.sync(t)
	f.wantSynced(t)
	if got := f.syncer.Stats().Syncs; got != 0 {
		t.Fatalf("Stats().Syncs = %d without commits; want 0", got)
	}
}

func TestSyncFlushesLogAndDirectoryOfANewLog(t *testing.T) {
	f := openFixture(t, true)
	f.commit(t)
	f.sync(t)
	f.wantSynced(t, f.wal, f.dir)

	// The same log needs no directory sync, even after a checkpoint has
	// reset it to the start.
	f.commit(t)
	f.sync(t)
	f.wantSynced(t, f.wal)
	f.exec(t, "PRAGMA wal_checkpoint(TRUNCATE)")
	f.commit(t)
	f.sync(t)
	f.wantSynced(t, f.wal)
	f.sync(t)
	f.wantSynced(t)
}

func TestSyncFlushesDirectoryOfAReplacedLog(t *testing.T) {
	f := openFixture(t, true)
	f.commit(t)
	f.sync(t)
	f.wantSynced(t, f.wal, f.dir)

	// SQLite reuses its log for as long as a connection is open, and the
	// Syncer holds one. Leaving WAL mode, which would delete the log, needs
	// the only connection. So stand in a copy of the log, a new file at the
	// same path, as a new log would be.
	f.commit(t)
	log := filepath.Join(filepath.Dir(f.path), f.wal)
	content, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log+".new", content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(log+".new", log); err != nil {
		t.Fatal(err)
	}
	f.sync(t)
	f.wantSynced(t, f.wal, f.dir)
	f.commit(t)
	f.sync(t)
	f.wantSynced(t, f.wal)
}

func TestFailedSyncIsReturnedByEveryLaterSync(t *testing.T) {
	f := openFixture(t, true)
	f.commit(t)
	injected := errors.New("injected sync failure")
	f.syncs.setFail(injected)
	first := f.syncer.Sync(t.Context())
	if !errors.Is(first, injected) {
		t.Fatalf("Sync = %v; want %v", first, injected)
	}
	if !f.syncer.Changed() {
		t.Fatal("Changed = false after a failed sync; want true")
	}

	// The failure stays, though the next sync would succeed.
	f.syncs.setFail(nil)
	f.syncs.take()
	for range 2 {
		if err := f.syncer.Sync(t.Context()); err != first {
			t.Fatalf("Sync after a failure = %v; want %v", err, first)
		}
	}
	f.commit(t)
	if err := f.syncer.Sync(t.Context()); err != first {
		t.Fatalf("Sync after a failure and a commit = %v; want %v", err, first)
	}
	f.wantSynced(t)
	if !f.syncer.Changed() {
		t.Fatal("Changed = false after a failed sync; want true")
	}
	if got := f.syncer.Stats().Syncs; got != 1 {
		t.Fatalf("Stats().Syncs = %d; want 1 for the failed sync", got)
	}
}

func TestFailedDirectorySyncFailsSync(t *testing.T) {
	f := openFixture(t, true)
	f.commit(t)
	injected := errors.New("injected directory sync failure")
	hook := func(file *os.File) error {
		if filepath.Base(file.Name()) == f.dir {
			return injected
		}
		return nil
	}
	syncer, err := walsync.Open(t.Context(), f.db, f.path, hook)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()
	f.commit(t)
	if err := syncer.Sync(t.Context()); !errors.Is(err, injected) {
		t.Fatalf("Sync = %v; want %v", err, injected)
	}
	if err := syncer.Sync(t.Context()); !errors.Is(err, injected) {
		t.Fatalf("second Sync = %v; want %v", err, injected)
	}
}

func TestReaderSnapshotLeavesCheckpointPending(t *testing.T) {
	f := openFixture(t, true)
	f.commit(t)
	f.sync(t)
	if f.syncer.CheckpointPending() {
		t.Fatal("CheckpointPending = true without readers; want false")
	}
	f.syncs.take()

	reader, err := f.db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	var n int
	if err := reader.QueryRowContext(t.Context(), "SELECT count(*) FROM t").Scan(&n); err != nil {
		t.Fatal(err)
	}
	f.commit(t)
	f.sync(t)
	f.wantSynced(t, f.wal)
	if !f.syncer.CheckpointPending() {
		t.Fatal("CheckpointPending = false while a reader holds an old snapshot; want true")
	}
	if f.syncer.Changed() {
		t.Fatal("Changed = true after Sync with a pending checkpoint; want false")
	}

	// Still held back: Sync tries again without syncing a file.
	f.sync(t)
	f.wantSynced(t)
	if !f.syncer.CheckpointPending() {
		t.Fatal("CheckpointPending = false while the reader goes on; want true")
	}

	if err := reader.Rollback(); err != nil {
		t.Fatal(err)
	}
	f.sync(t)
	f.wantSynced(t)
	if f.syncer.CheckpointPending() {
		t.Fatal("CheckpointPending = true after the reader finished and Sync ran; want false")
	}
	if got := f.syncer.Stats().Syncs; got != 2 {
		t.Fatalf("Stats().Syncs = %d; want 2", got)
	}
}

func TestFailedCheckpointIsReturnedOnceAndRetried(t *testing.T) {
	f := openFixture(t, true)
	f.commit(t)

	// The log sync runs between reading the version and the checkpoint, so
	// canceling there fails only the checkpoint.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	syncer, err := walsync.Open(t.Context(), f.db, f.path, func(*os.File) error {
		cancel()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()
	f.commit(t)
	err = syncer.Sync(ctx)
	var checkpoint *walsync.CheckpointError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &checkpoint) {
		t.Fatalf("Sync = %v; want the checkpoint to fail with %v", err, context.Canceled)
	}
	if !syncer.CheckpointPending() {
		t.Fatal("CheckpointPending = false after a failed checkpoint; want true")
	}
	if syncer.Changed() {
		t.Fatal("Changed = true after the log was synced; want false")
	}
	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatalf("Sync after a failed checkpoint = %v; want nil", err)
	}
	if syncer.CheckpointPending() {
		t.Fatal("CheckpointPending = true after the retried checkpoint; want false")
	}
}

func TestMissingLogIsNotAnError(t *testing.T) {
	// In rollback journal mode there is never a "-wal" file.
	f := openFixture(t, false)
	f.commit(t)
	if !f.syncer.Changed() {
		t.Fatal("Changed = false after a commit; want true")
	}
	f.sync(t)
	f.wantSynced(t)
	if f.syncer.Changed() {
		t.Fatal("Changed = true after Sync; want false")
	}
	if f.syncer.CheckpointPending() {
		t.Fatal("CheckpointPending = true without a log; want false")
	}
}

func TestStats(t *testing.T) {
	f := openFixture(t, true)
	darwin := runtime.GOOS == "darwin"
	stats := f.syncer.Stats()
	if stats.Syncs != 0 || stats.Time != 0 || stats.Durations.Count != 0 {
		t.Fatalf("Stats after Open = %+v; want no syncs", stats)
	}
	if stats.FullFsync != darwin || stats.CheckpointFullFsync != darwin {
		t.Fatalf("FullFsync, CheckpointFullFsync = %v, %v; want %v on %s",
			stats.FullFsync, stats.CheckpointFullFsync, darwin, runtime.GOOS)
	}
	for range 3 {
		f.commit(t)
		f.sync(t)
		f.sync(t)
	}
	stats = f.syncer.Stats()
	if stats.Syncs != 3 || stats.Durations.Count != 3 {
		t.Fatalf("Syncs, Durations.Count = %d, %d; want 3, 3", stats.Syncs, stats.Durations.Count)
	}
	if stats.Time <= 0 || stats.Durations.Sum != stats.Time {
		t.Fatalf("Time = %v, Durations.Sum = %v; want equal and positive", stats.Time, stats.Durations.Sum)
	}
}

func TestStatsWithoutPragmasReportNoFullFsync(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.sqlite")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	syncer, err := walsync.Open(t.Context(), db, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()
	if stats := syncer.Stats(); stats.FullFsync || stats.CheckpointFullFsync {
		t.Fatalf("FullFsync, CheckpointFullFsync = %v, %v without AddPragmas; want false",
			stats.FullFsync, stats.CheckpointFullFsync)
	}
}

func TestSyncWithTheRealSystemCall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "real.sqlite")
	db := openDatabase(t, path, true)
	syncer, err := walsync.Open(t.Context(), db, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer syncer.Close()
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE t (v INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if syncer.Changed() {
		t.Fatal("Changed = true after Sync; want false")
	}
	if got := syncer.Stats().Syncs; got != 1 {
		t.Fatalf("Stats().Syncs = %d; want 1", got)
	}
}

func TestClosedSyncerReportsChangedAndFailsSync(t *testing.T) {
	f := openFixture(t, true)
	if err := f.syncer.Close(); err != nil {
		t.Fatal(err)
	}
	if !f.syncer.Changed() {
		t.Fatal("Changed = false when the version cannot be read; want true")
	}
	if err := f.syncer.Sync(t.Context()); err == nil {
		t.Fatal("Sync on a closed Syncer = nil; want an error")
	}
}

func TestOpenFailsOnACanceledContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canceled.sqlite")
	db := openDatabase(t, path, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if syncer, err := walsync.Open(ctx, db, path, nil); err == nil {
		_ = syncer.Close()
		t.Fatal("Open with a canceled context = nil; want an error")
	}
}

func TestAddPragmas(t *testing.T) {
	params := url.Values{}
	params.Add("_pragma", "busy_timeout(1000)")
	walsync.AddPragmas(params, 4321)
	want := []string{"busy_timeout(1000)", "wal_autocheckpoint(4321)"}
	if runtime.GOOS == "darwin" {
		want = append(want, "fullfsync(ON)", "checkpoint_fullfsync(ON)")
	}
	if got := params["_pragma"]; !slices.Equal(got, want) {
		t.Fatalf("_pragma = %q; want %q", got, want)
	}
	if len(params) != 1 {
		t.Fatalf("AddPragmas set %v; want only _pragma", params)
	}
}

func TestAddPragmasTakeEffect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pragmas.sqlite")
	db := openDatabase(t, path, true)
	var pages int
	if err := db.QueryRowContext(t.Context(), "PRAGMA wal_autocheckpoint").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if pages != 10000 {
		t.Fatalf("wal_autocheckpoint = %d; want 10000", pages)
	}
}
