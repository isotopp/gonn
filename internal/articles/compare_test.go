package articles_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
)

// compared gives the store the signatures of articlestest.Store.
type compared struct{ *articles.Store }

func (s compared) PruneHistory(ctx context.Context, cutoff time.Time) error {
	_, err := s.Store.PruneHistory(ctx, cutoff)
	return err
}

func (s compared) Close() error { return s.Store.Close(context.Background()) }

// TestSameAnswersAsTheModel files, reads and expires at random in the store and
// in the model of articlestest, and then checks the rules of the store's keys.
// To repeat one seed, name it: -run 'TestSameAnswersAsTheModel/^17$'.
// GONN_SEEDS sets how many there are.
func TestSameAnswersAsTheModel(t *testing.T) {
	t.Parallel()
	seeds := uint64(times(t, "GONN_SEEDS", 40))
	if os.Getenv("GONN_TEST_DAEMON_RACE") == "1" {
		seeds = 3 // One goroutine files, so there is little to find.
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), articles.Dirname)
			open := func(ctx context.Context) (*articles.Store, error) {
				return articles.Open(ctx, path, articles.Options{CacheSize: 1 << 20, MemTableSize: 1 << 20})
			}
			got := articlestest.Side{Name: "store", Open: func(ctx context.Context) (articlestest.Store, error) {
				store, err := open(ctx)
				return compared{store}, err
			}}
			if err := articlestest.Compare(t.Context(), seed, articlestest.Model(), got, articlestest.Options{RemembersLonger: true}); err != nil {
				t.Fatal(err)
			}
			store, err := open(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close(context.Background())
			if _, _, err := store.CheckRules(t.Context()); err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
		})
	}
}
