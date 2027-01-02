package articlestest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spool"
)

// Open opens the article store in the directory dir, as the daemon does in
// the storage directory, and closes it at the end of the test.
func Open(t testing.TB, dir string, options articles.Options) *articles.Store {
	t.Helper()
	store, err := articles.Open(context.Background(), filepath.Join(dir, articles.Dirname), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

// Lookup returns whether a Message-ID is in history, and the article if its
// body is available, or else nil.
func Lookup(t testing.TB, store *articles.Store, messageID string) (known bool, article *articles.IndexedArticle) {
	t.Helper()
	known, err := store.Known(context.Background(), messageID)
	if err != nil {
		t.Fatal(err)
	}
	found, err := store.IndexedArticle(context.Background(), messageID)
	if err != nil {
		t.Fatal(err)
	}
	if found.Token == (spool.Token{}) {
		return known, nil
	}
	return known, &found
}
