package tests

import (
	"path/filepath"
	"testing"

	"gonn/internal/metadata"
)

// articleStore is the store of a site's article metadata: history, group
// numbers, owners, storage references and the metabuf state. The control
// tables (metadata.GroupCreation and the like) are not part of it.
type articleStore = *metadata.Store

// recordFrame is the function of articleStore that files an article, as
// waitForGoroutine finds it in a goroutine dump.
const recordFrame = "gonn/internal/metadata.(*Store).Record"

// openArticles opens the article store of the site. Every daemon test that
// looks at article metadata goes through it.
//
// While a daemon runs, the result is for reading only, and it need not show
// what the daemon changes later. So open it at the point of reading, and
// again after each change. A test that changes the store stops the daemon
// first and closes the store before it starts the daemon again. The store is
// closed at the end of the test in any case.
func openArticles(t *testing.T, site string) articleStore {
	t.Helper()
	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
