package articles_test

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gonn/internal/articles"
	"gonn/internal/spool"
)

// BenchmarkFiling files articles of 2 KB as a transit site gets them: 144
// connections, random Message-IDs, 5,000 groups with uneven traffic, an offer
// before each filing and three repeated ones after it, and a sync every
// second.
//
// GONN_BENCH_HISTORY is the number of history entries that the store has at
// the start, over 13 weeks. The newest fifth still have their bodies. To fill
// a store takes longer than to measure it, so GONN_BENCH_DIR names a directory
// in which it is kept for the next run:
//
//	GONN_BENCH_HISTORY=10000000 GONN_BENCH_DIR=/var/tmp/bench \
//	go test -run '^$' -bench Filing -benchtime 1000000x ./internal/articles
func BenchmarkFiling(b *testing.B) {
	history := int64(0)
	if value := os.Getenv("GONN_BENCH_HISTORY"); value != "" {
		var err error
		if history, err = strconv.ParseInt(value, 10, 64); err != nil {
			b.Fatal(err)
		}
	}
	dir := os.Getenv("GONN_BENCH_DIR")
	if dir == "" {
		dir = b.TempDir()
	}
	path := filepath.Join(dir, fmt.Sprintf("%d.pebble", history))
	if _, err := os.Stat(path); err != nil && history > 0 {
		if err := fillForBenchmark(path, history); err != nil {
			b.Fatal(err)
		}
	}
	store := openStore(b, path, articles.Options{})
	ctx := b.Context()

	stop := make(chan struct{})
	var syncing sync.WaitGroup
	syncing.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
				if err := store.Sync(ctx); err != nil {
					b.Error(err)
				}
			}
		}
	})
	// Each run goes on with other Message-IDs, in the same weeks.
	first := history + rand.Int64N(1<<40)
	var next atomic.Int64
	b.SetParallelism(max(144/runtime.GOMAXPROCS(0), 1))
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			n := next.Add(1) - 1
			article := benchArticle(first+n, benchEnd.Add(time.Duration(n)*20*time.Microsecond))
			if known, err := store.KnownForOffer(ctx, article.MessageID, article.ArrivedAt); err != nil || known {
				b.Errorf("offer: known %v, %v", known, err)
			}
			if err := store.Record(ctx, article, nil); err != nil {
				b.Error(err)
			}
			for range 3 {
				// Other peers offer what has just arrived.
				repeated := benchID(first + max(n-200-rand.Int64N(1000), 0))
				if _, err := store.KnownForOffer(ctx, repeated, article.ArrivedAt); err != nil {
					b.Error(err)
				}
			}
		}
	})
	b.StopTimer()
	close(stop)
	syncing.Wait()
	stats := store.FilingStats()
	slowest, _ := stats.Durations.Quantile(1)
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "articles/s")
	b.ReportMetric(float64(stats.Items)/float64(stats.Batches), "articles/commit")
	b.ReportMetric(100*stats.Busy.Seconds()/b.Elapsed().Seconds(), "%busy")
	b.ReportMetric(float64(slowest.Milliseconds()), "ms-slowest-commit")
}

// benchEnd is when the history of the benchmark ends.
var benchEnd = time.Unix(1_790_000_000, 0)

func fillForBenchmark(path string, history int64) error {
	store, err := articles.Open(context.Background(), path, articles.Options{BatchSize: 4096})
	if err != nil {
		return err
	}
	defer store.Close(context.Background())
	const window = 13 * 7 * 24 * time.Hour
	var next atomic.Int64
	var filing sync.WaitGroup
	var failure atomic.Pointer[error]
	for range 4096 {
		filing.Go(func() {
			for n := next.Add(1) - 1; n < history && failure.Load() == nil; n = next.Add(1) - 1 {
				age := time.Duration(float64(window) * float64(history-n) / float64(history))
				article := benchArticle(n, benchEnd.Add(-age))
				if n < history*4/5 {
					article.Body = nil
				}
				if err := store.Record(context.Background(), article, nil); err != nil {
					failure.Store(&err)
				}
			}
		})
	}
	filing.Wait()
	if err := failure.Load(); err != nil {
		return *err
	}
	return store.Close(context.Background())
}

func benchID(n int64) string {
	random := rand.New(rand.NewPCG(uint64(n), 1))
	return fmt.Sprintf("<%016x.%08x@news%d.example.net>", random.Uint64(), random.Uint32(), n%97)
}

// benchArticle is article n, in one to three groups.
func benchArticle(n int64, arrived time.Time) articles.Article {
	random := rand.New(rand.NewPCG(uint64(n), 2))
	var groups []string
	for range 1 + max(random.IntN(20)-16, 0)/2 {
		// A few groups get most of the articles.
		group := int(math.Pow(5000, random.Float64()))
		name := fmt.Sprintf("alt.%s.group-%d", []string{"comp", "binaries", "fan", "culture"}[group%4], group)
		if len(groups) == 0 || groups[0] != name {
			groups = append(groups, name)
		}
	}
	if len(groups) == 3 && groups[1] == groups[2] {
		groups = groups[:2]
	}
	return articles.Article{
		History: articles.History{MessageID: benchID(n), PostedAt: arrived.Add(-time.Minute), ArrivedAt: arrived},
		Body: &articles.BodyMetadata{
			Token:      spool.Token{BufferID: [16]byte{0xb0, byte(n % 4)}, Position: n * 4096, Length: 2300},
			Newsgroups: groups, FiledGroups: groups,
		},
	}
}
