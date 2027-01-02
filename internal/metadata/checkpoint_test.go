package metadata_test

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
)

// Commits never checkpoint while Sync keeps up: the round's Sync copies the
// log into the database after it syncs the log. These tests watch the
// database file, which only a checkpoint writes.

// The commits fill more log pages than the old autocheckpoint setting,
// 1000 pages, so a commit would have checkpointed before this change, but
// fewer than DefaultCheckpointPages.
const (
	checkpointTestCommits = 400
	oldCheckpointPages    = 1000
)

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func openCheckpointStore(t *testing.T, path string, options metadata.Options) *metadata.Store {
	t.Helper()
	store, err := metadata.OpenWithOptions(t.Context(), path, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	// Start from a database that holds the schema.
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	return store
}

// commitMany makes n commits of some pages each: the checkgroups of n scopes,
// with a group list of 8 KB.
func commitMany(t *testing.T, store *metadata.Store, prefix string, n int) {
	t.Helper()
	list := []groups.Group{{Name: "local.large", Description: strings.Repeat("x", 8<<10)}}
	for i := range n {
		control := metadata.PendingControl{
			Kind: "checkgroups", Scope: fmt.Sprintf("%s-%d", prefix, i), MessageID: fmt.Sprintf("<%s-%d@example.net>", prefix, i),
			Received: time.Unix(1797000000, 0), Checkgroups: &metadata.PendingCheckgroups{Groups: list},
		}
		result, err := store.PutPendingControl(t.Context(), control, n, metadata.DefaultMaxPendingCheckgroupsBytes)
		if err != nil || result != metadata.PendingStored {
			t.Fatalf("put %d = %v, %v", i, result, err)
		}
	}
}

func TestCommitsDoNotCheckpointAndSyncDoes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store := openCheckpointStore(t, path, metadata.Options{})
	database := fileSize(t, path)
	commitMany(t, store, "uncopied", checkpointTestCommits)
	if wal := fileSize(t, path+"-wal"); wal <= oldCheckpointPages*4096 {
		t.Fatalf("the log holds %d bytes; the test needs more than SQLite's default autocheckpoint", wal)
	}
	if got := fileSize(t, path); got != database {
		t.Fatalf("commits checkpointed: the database grew from %d to %d bytes", database, got)
	}
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := fileSize(t, path); got <= database {
		t.Fatalf("Sync did not checkpoint: the database stayed at %d bytes", got)
	}
	if store.CheckpointPending() {
		t.Fatal("CheckpointPending after a checkpoint without readers")
	}
}

func TestSyncRetriesACheckpointAReaderHeldBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store := openCheckpointStore(t, path, metadata.Options{})
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reader, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := reader.QueryRow("SELECT COUNT(*) FROM pending_controls").Scan(&count); err != nil {
		t.Fatal(err)
	}
	database := fileSize(t, path)
	commitMany(t, store, "held", checkpointTestCommits)
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if store.Changed() {
		t.Fatal("Changed after Sync under a reader; the log sync covers the commits")
	}
	if !store.CheckpointPending() {
		t.Fatal("no checkpoint pending although a reader's snapshot held it back")
	}
	if got := fileSize(t, path); got != database {
		t.Fatalf("the checkpoint copied past the reader's snapshot: %d to %d bytes", database, got)
	}
	if err := reader.Rollback(); err != nil {
		t.Fatal(err)
	}
	syncs := store.SyncStats().Syncs
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if store.CheckpointPending() {
		t.Fatal("the retried checkpoint is still pending after the reader ended")
	}
	if got := fileSize(t, path); got <= database {
		t.Fatal("the retried checkpoint copied nothing")
	}
	if got := store.SyncStats().Syncs; got != syncs {
		t.Fatalf("the retry synced the log again (%d syncs, was %d); nothing was committed", got, syncs)
	}
}

func TestLogStaysBoundedWithoutSync(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.sqlite")
	store := openCheckpointStore(t, path, metadata.Options{CheckpointPages: 50})
	database := fileSize(t, path)
	commitMany(t, store, "unsynced", checkpointTestCommits)
	// The log restarts after each fallback checkpoint, so it never holds
	// much more than the limit and one transaction.
	if wal := fileSize(t, path+"-wal"); wal > 100*4096 {
		t.Fatalf("the log grew to %d bytes with a limit of 50 pages", wal)
	}
	if got := fileSize(t, path); got <= database {
		t.Fatal("no fallback checkpoint copied the log into the database")
	}
}
