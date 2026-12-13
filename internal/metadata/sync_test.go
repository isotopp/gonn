package metadata_test

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"gonn/internal/metadata"
)

// fileSyncs stands in for the system call with which Sync flushes a file. It
// records the files it was given and fails while fail is set.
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

func (f *fileSyncs) synced() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.names...)
}

func (f *fileSyncs) setFail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

func openSyncStore(t *testing.T, path string) (*metadata.Store, *fileSyncs) {
	t.Helper()
	syncs := &fileSyncs{}
	store, err := metadata.OpenWithOptions(t.Context(), path, metadata.Options{FileSync: syncs.sync})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, syncs
}

func remember(t *testing.T, store *metadata.Store, id string) {
	t.Helper()
	if err := store.Remember(t.Context(), testHistory(id)); err != nil {
		t.Fatal(err)
	}
}

func syncedLog(names []string) bool {
	for _, name := range names {
		if strings.HasSuffix(name, ".sqlite-wal") {
			return true
		}
	}
	return false
}

func TestSyncLeavesStoreCleanUntilTheNextCommit(t *testing.T) {
	store, syncs := openSyncStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	remember(t, store, "<first@example.net>")
	if !store.Changed() {
		t.Fatal("Changed = false after a commit; want true")
	}
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if store.Changed() {
		t.Fatal("Changed = true after Sync; want false")
	}
	if names := syncs.synced(); !syncedLog(names) {
		t.Fatalf("Sync synced %q; want the write-ahead log", names)
	}

	remember(t, store, "<second@example.net>")
	if !store.Changed() {
		t.Fatal("Changed = false after a commit made after Sync; want true")
	}
}

func TestSyncWithoutCommitsSyncsNoFile(t *testing.T) {
	store, syncs := openSyncStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	remember(t, store, "<only@example.net>")
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := len(syncs.synced())
	stats := store.SyncStats()
	for range 3 {
		if err := store.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if after := len(syncs.synced()); after != before {
		t.Fatalf("idle Syncs synced %d more files; want none", after-before)
	}
	if got := store.SyncStats(); got.Syncs != stats.Syncs || got.Durations.Count != stats.Durations.Count {
		t.Fatalf("idle Syncs were timed: %+v, before %+v", got, stats)
	}
}

func TestReopenedStoreIsClean(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store, _ := openSyncStore(t, path)
	remember(t, store, "<kept@example.net>")
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, syncs := openSyncStore(t, path)
	if store.Changed() {
		t.Fatal("Changed = true on a reopened store without commits; want false")
	}
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if names := syncs.synced(); len(names) != 0 {
		t.Fatalf("Sync of a reopened store synced %q; want nothing", names)
	}
}

// openReader opens a second connection to the database at path and starts a
// read transaction on it, which holds a snapshot until the test ends.
func openReader(t *testing.T, path string) {
	t.Helper()
	uri := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var count int
	if err := tx.QueryRow("SELECT COUNT(*) FROM history").Scan(&count); err != nil {
		t.Fatal(err)
	}
}

func TestSyncCoversCommitsWhileAReaderHoldsASnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store, syncs := openSyncStore(t, path)
	remember(t, store, "<before@example.net>")
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	openReader(t, path)
	remember(t, store, "<while-reading@example.net>")
	before := len(syncs.synced())
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if names := syncs.synced()[before:]; !syncedLog(names) {
		t.Fatalf("Sync under an open reader synced %q; want the write-ahead log", names)
	}
	if store.Changed() {
		t.Fatal("Changed = true after Sync under an open reader; want false")
	}
}

func TestFailedSyncIsReturnedAndKeepsStoreChanged(t *testing.T) {
	store, syncs := openSyncStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	remember(t, store, "<lost@example.net>")
	failure := errors.New("injected sync failure")
	syncs.setFail(failure)
	if err := store.Sync(t.Context()); !errors.Is(err, failure) {
		t.Fatalf("Sync = %v; want %v", err, failure)
	}
	if !store.Changed() {
		t.Fatal("Changed = false after a failed Sync; want true")
	}

	// The kernel may have dropped the pages a failed sync could not write,
	// so a later sync that succeeds proves nothing about them.
	syncs.setFail(nil)
	if err := store.Sync(t.Context()); !errors.Is(err, failure) {
		t.Fatalf("Sync after a failure = %v; want %v again", err, failure)
	}
	if !store.Changed() {
		t.Fatal("Changed = false after a repeated failed Sync; want true")
	}
}

func TestSyncIsTimed(t *testing.T) {
	store, _ := openSyncStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	for _, id := range []string{"<one@example.net>", "<two@example.net>"} {
		remember(t, store, id)
		if err := store.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if stats := store.SyncStats(); stats.Syncs != 2 || stats.Durations.Count != 2 || stats.Time <= 0 {
		t.Fatalf("SyncStats = %+v; want two timed syncs", stats)
	}
}

func TestFullFsyncOnlyOnDarwin(t *testing.T) {
	store, _ := openSyncStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	want := runtime.GOOS == "darwin"
	if stats := store.SyncStats(); stats.FullFsync != want || stats.CheckpointFullFsync != want {
		t.Fatalf("fullfsync = %t, checkpoint_fullfsync = %t; want %t on %s",
			stats.FullFsync, stats.CheckpointFullFsync, want, runtime.GOOS)
	}
}

func TestSyncWithThePlatformFileSync(t *testing.T) {
	store := openStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	defer store.Close()
	remember(t, store, "<real@example.net>")
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if store.Changed() || store.SyncStats().Syncs != 1 {
		t.Fatalf("after Sync: Changed = %t, %+v; want clean after one sync", store.Changed(), store.SyncStats())
	}
}

func TestSyncDuringConcurrentCommits(t *testing.T) {
	store, _ := openSyncStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	var writers sync.WaitGroup
	for w := range 4 {
		writers.Go(func() {
			for n := range 50 {
				if err := store.Remember(t.Context(), testHistory(fmt.Sprintf("<%d.%d@example.net>", w, n))); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	done := make(chan struct{})
	go func() { writers.Wait(); close(done) }()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		if err := store.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if store.Changed() {
		t.Fatal("Changed = true after the last Sync; want false")
	}
}
