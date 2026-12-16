package articles_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
)

// comparable gives the store the operations it does not have yet. They are
// not called, because the comparison leaves them out.
type comparable struct {
	*articles.Store
	missing
}

// missing puts its methods one level deeper than those of the store, so that
// the store's count where both have one.
type missing struct{ articlestest.Store }

// TestSameAnswersAsSQLite files and reads at random in this store and in the
// old one. To repeat one seed, name it: -run 'TestSameAnswersAsSQLite/^17$'.
// GONN_SEEDS sets how many there are.
func TestSameAnswersAsSQLite(t *testing.T) {
	seeds := uint64(times(t, "GONN_SEEDS", 40))
	if os.Getenv("GONN_TEST_DAEMON_RACE") == "1" {
		seeds = 3 // As for two SQLite stores: one goroutine files.
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			dir := t.TempDir()
			want := articlestest.SQLite("sqlite", filepath.Join(dir, "metadata.sqlite"))
			got := articlestest.Side{Name: "pebble", Open: func(ctx context.Context) (articlestest.Store, error) {
				store, err := articles.Open(ctx, filepath.Join(dir, articles.Dirname), articles.Options{})
				return comparable{Store: store}, err
			}}
			if err := articlestest.Compare(t.Context(), seed, want, got, articlestest.Options{WithoutExpiry: true}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
