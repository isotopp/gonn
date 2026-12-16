package tests

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"gonn/internal/articles"
)

// articleStore is the store of a site's article metadata: history, group
// numbers, owners, storage references and the metabuf state. The control
// tables (metadata.GroupCreation and the like) are not part of it.
type articleStore struct{ *articles.Store }

func (s articleStore) Close() error { return s.Store.Close(context.Background()) }

// recordFrame is the function of articleStore that files an article, as
// waitForGoroutine finds it in a goroutine dump.
const recordFrame = "gonn/internal/articles.(*Store).Record"

// openArticles opens the article store of the site. Every daemon test that
// looks at article metadata goes through it.
//
// Only one process can open the store. While a daemon runs, the result is
// therefore a copy (copyArticles) with everything the daemon had acknowledged
// before the call. It does not show what the daemon changes later. So open it
// at the point of reading, and again after each change. A test that changes
// the store stops the daemon first and closes the store before it starts the
// daemon again. The store is closed at the end of the test in any case.
//
// It has a small cache and small memtables: many tests run at once in this
// process, and each start of a daemon forks it.
func openArticles(t *testing.T, site string) articleStore {
	t.Helper()
	dir := filepath.Join(site, "storage", articles.Dirname)
	if daemonRuns(t, site) {
		dir = copyArticles(t, dir)
	}
	store, err := articles.Open(context.Background(), dir, articles.Options{CacheSize: 1 << 20, MemTableSize: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	db := articleStore{store}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// daemonRuns reports whether a daemon holds the lock of the site.
func daemonRuns(t *testing.T, site string) bool {
	t.Helper()
	lock, err := os.Open(filepath.Join(site, ".serve.lock"))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil && !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatal(err)
	}
	return err != nil
}

// copyArticles copies the files of an article store that a daemon has open,
// and returns the new directory.
//
// The files make a store that can be opened, as after kill -9, if the
// directory has the same files before and after the copy. Pebble writes a
// table once and then only reads it, and never uses the name of a file again.
// The manifest, which lists the tables, and the log only grow. So the copy has
// every table that the copied part of the manifest can name, and every log
// that is not yet in tables. Older logs are complete. The last record of the
// log in use can be cut off, which is also how a kill leaves it. What the
// daemon has acknowledged is in the log before, because it writes the log
// first (package pebblefs). If files have come or gone, the copy is made
// again.
func copyArticles(t *testing.T, dir string) string {
	t.Helper()
	// The lock is the daemon's, and a new one is made.
	names := func() []string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			if !entry.IsDir() && entry.Name() != "LOCK" {
				names = append(names, entry.Name())
			}
		}
		return names
	}
	var result string
	waitUntil(t, "a copy of the article store", func() (bool, any) {
		target := filepath.Join(t.TempDir(), articles.Dirname)
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatal(err)
		}
		before := names()
		for _, name := range before {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if errors.Is(err, fs.ErrNotExist) {
				return false, name + " is gone"
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(target, name), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		after := names()
		result = target
		return slices.Equal(before, after), strings.Join(after, " ")
	})
	return result
}

// reference returns the storage reference of an article whose body is
// available.
func (s articleStore) reference(t *testing.T, id string) articles.BufferReference {
	t.Helper()
	token, err := s.Token(t.Context(), id)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	var found articles.BufferReference
	if err := s.VisitBufferReferences(t.Context(), token.BufferID, func(ref articles.BufferReference) error {
		if ref.MessageID == id {
			found = ref
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if found.MessageID == "" {
		t.Fatalf("%s has a body and no reference", id)
	}
	return found
}

// arrival returns when the article with the history ID arrived.
func (s articleStore) arrival(t *testing.T, historyID int64) time.Time {
	t.Helper()
	arrived, found, err := s.HistoryArrival(t.Context(), historyID)
	if err != nil || !found {
		t.Fatalf("arrival of article %d: %v, %v", historyID, found, err)
	}
	return arrived
}
