package articles_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
)

// compared gives the store the signatures of articlestest.Store.
type compared struct{ *articles.Store }

func (s compared) PruneHistory(ctx context.Context, cutoff time.Time) error {
	_, err := s.Store.PruneHistory(ctx, cutoff)
	return err
}

func (s compared) Close() error { return s.Store.Close(context.Background()) }

// TestSameAnswersAsSQLite files, reads and expires at random in this store and
// in the old one. To repeat one seed, name it: -run 'TestSameAnswersAsSQLite/^17$'.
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
				return compared{store}, err
			}}
			if err := articlestest.Compare(t.Context(), seed, want, got, articlestest.Options{RemembersLonger: true}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
