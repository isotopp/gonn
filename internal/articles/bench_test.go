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

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spool"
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
//
// GONN_BENCH_STATS=1ms reads DiskStats after each pause of that length.
func BenchmarkFiling(b *testing.B) {
	history := benchHistory(b, 0)
	dir := os.Getenv("GONN_BENCH_DIR")
	if dir == "" {
		dir = b.TempDir()
	}
	path := filepath.Join(dir, fmt.Sprintf("%d.pebble", history))
	if _, err := os.Stat(path); err != nil && history > 0 {
		if err := fillForBenchmark(path, history, 13*week); err != nil {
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
	if value := os.Getenv("GONN_BENCH_STATS"); value != "" {
		pause, err := time.ParseDuration(value)
		if err != nil {
			b.Fatal(err)
		}
		syncing.Go(func() {
			var slowest time.Duration
			readings, unknown := 0, 0
			for {
				select {
				case <-stop:
					b.Logf("%d readings, the slowest took %s, %d without a compaction debt", readings, slowest, unknown)
					return
				case <-time.After(pause):
					began := time.Now()
					if stats := store.DiskStats(); stats.CompactionDebtErr != nil {
						unknown++
					}
					readings, slowest = readings+1, max(slowest, time.Since(began))
				}
			}
		})
	}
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

func benchHistory(b *testing.B, usual int64) int64 {
	value := os.Getenv("GONN_BENCH_HISTORY")
	if value == "" {
		return usual
	}
	history, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		b.Fatal(err)
	}
	return history
}

// fillForBenchmark files history entries that arrived in the time of length
// window before benchEnd. The newest fifth have bodies.
func fillForBenchmark(path string, history int64, window time.Duration) error {
	store, err := articles.Open(context.Background(), path, articles.Options{BatchSize: 4096})
	if err != nil {
		return err
	}
	defer store.Close(context.Background())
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

// BenchmarkExpiry expires a store while 144 connections file at full speed,
// and prints what they and the readers notice. All history, 100,000 entries or
// GONN_BENCH_HISTORY, is in one week, and a fifth of it has bodies:
//
//	GONN_BENCH_HISTORY=10000000 go test -run '^$' -bench Expiry -benchtime 1x ./internal/articles
func BenchmarkExpiry(b *testing.B) {
	history := benchHistory(b, 100_000)
	for b.Loop() {
		benchExpiry(b, history)
	}
}

func benchExpiry(b *testing.B, history int64) {
	path := filepath.Join(b.TempDir(), articles.Dirname)
	// benchEnd is in the middle of a week, and later is in the next one. At
	// later the first one ended more than a day ago.
	if err := fillForBenchmark(path, history, 2*day); err != nil {
		b.Fatal(err)
	}
	store := openStore(b, path, articles.Options{})
	ctx, later := b.Context(), benchEnd.Add(week)

	stop := make(chan struct{})
	var filing sync.WaitGroup
	var next, longest atomic.Int64
	for range 144 {
		filing.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				n := next.Add(1)
				article := benchArticle(history+n, later.Add(time.Duration(n)*20*time.Microsecond))
				article.Body.Token.BufferID[1] = 9
				started := time.Now()
				if err := store.Record(ctx, article, nil); err != nil {
					b.Error(err)
					return
				}
				took := int64(time.Since(started))
				for old := longest.Load(); took > old && !longest.CompareAndSwap(old, took); old = longest.Load() {
				}
			}
		})
	}
	filing.Go(func() {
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
	phase := func(name string, run func() error) {
		before, started := next.Load(), time.Now()
		longest.Store(0)
		if err := run(); err != nil {
			b.Error(err)
		}
		took := time.Since(started)
		fmt.Printf("%-34s %8.1f ms, %7.0f articles/s, longest wait %.1f ms\n", name, ms(took),
			float64(next.Load()-before)/took.Seconds(), ms(time.Duration(longest.Load())))
	}
	const busy = "alt.binaries.group-1" // Group 1 gets more than any other.
	read := func(when string) {
		for _, call := range []string{"first", "second"} {
			began := time.Now()
			marks, err := store.GroupWatermarks(ctx, busy)
			watermarks := time.Since(began)
			if err != nil {
				b.Error(err)
			}
			began = time.Now()
			if _, err := store.GroupArticles(ctx, busy, 1, marks.High, 100); err != nil {
				b.Error(err)
			}
			page := time.Since(began)
			began = time.Now()
			if _, err := store.BufferReferencesAfter(ctx, [16]byte{0xb0}, 0, math.MaxInt64, 100); err != nil {
				b.Error(err)
			}
			fmt.Printf("%s, %s call: GroupWatermarks %.2f ms, GroupArticles %.2f ms, BufferReferencesAfter %.2f ms\n",
				when, call, ms(watermarks), ms(page), ms(time.Since(began)))
		}
	}
	pause := func() error { time.Sleep(3 * time.Second); return nil }
	prune := func() error {
		_, err := store.PruneHistory(ctx, later)
		return err
	}
	overwrite := func(buffer byte) func() error {
		return func() error {
			var reading time.Duration
			defer func() { fmt.Printf("of that, reading the references: %.1f ms\n", ms(reading)) }()
			for {
				began := time.Now()
				page, err := store.BufferReferencesAfter(ctx, [16]byte{0xb0, buffer}, 0, math.MaxInt64, 2048)
				reading += time.Since(began)
				if err != nil || len(page) == 0 {
					return err
				}
				if _, err := store.ClearOverwrittenReferences(ctx, "ring", page); err != nil {
					return err
				}
			}
		}
	}
	phase("filing alone", pause)
	read("before")
	phase("forgetting the week", prune)
	read("after that")
	phase("filing after that", pause)
	for buffer := range byte(4) {
		phase(fmt.Sprintf("overwriting buffer %d", buffer), overwrite(buffer))
	}
	read("after that")
	phase("filing after that", pause)
	read("later")
	phase("forgetting the overwritten", prune)
	phase("filing after that", pause)
	close(stop)
	filing.Wait()
	if err := store.Close(context.Background()); err != nil {
		b.Error(err)
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
