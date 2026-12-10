package metadata_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/spool"
)

func bodyFor(position int64, groups ...string) *metadata.BodyMetadata {
	return &metadata.BodyMetadata{
		Token:      spool.Token{BufferID: [16]byte{1}, Position: position, Length: 100},
		Newsgroups: groups, FiledGroups: groups,
	}
}

func TestConcurrentFilingsOfOneIDAdmitOne(t *testing.T) {
	store := openStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	var accepted, known atomic.Int64
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			err := store.File(t.Context(), metadata.Article{History: testHistory("<same@example.net>"), Body: bodyFor(int64(i), "local.test")}, "")
			switch {
			case err == nil:
				accepted.Add(1)
			case errors.Is(err, metadata.ErrKnown):
				known.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 || known.Load() != 49 {
		t.Fatalf("accepted %d and refused %d of 50 filings of one ID", accepted.Load(), known.Load())
	}
}

func TestConcurrentFilingsNumberEveryArticleOnce(t *testing.T) {
	store := openStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	const articles = 300
	var wg sync.WaitGroup
	for i := range articles {
		wg.Go(func() {
			// Every fifth callback fails after its writes, which must not
			// consume an article number or affect its batch neighbours.
			err := store.Record(t.Context(), metadata.Article{
				History: testHistory(fmt.Sprintf("<%d@example.net>", i)),
				Body:    bodyFor(int64(i), "local.a", "local.b"),
			}, "", func(*metadata.Filing) error {
				if i%5 == 0 {
					return errors.New("refused")
				}
				return nil
			})
			if (err != nil) != (i%5 == 0) {
				t.Errorf("article %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	for _, group := range []string{"local.a", "local.b"} {
		summary, err := store.GroupSummary(t.Context(), group)
		if err != nil {
			t.Fatal(err)
		}
		if want := int64(articles * 4 / 5); summary.Count != want || summary.First != 1 || summary.High != want {
			t.Fatalf("%s summary = %+v; want %d articles numbered 1..%d", group, summary, want, want)
		}
	}
}

func TestCancelledFilingIsNotRecorded(t *testing.T) {
	store := openStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	history := testHistory("<cancelled@example.net>")
	if err := store.File(ctx, metadata.Article{History: history, Body: bodyFor(1, "local.test")}, ""); err == nil {
		t.Fatal("filing with a cancelled context succeeded")
	}
	if known, err := store.Known(t.Context(), history.MessageID); err != nil || known {
		t.Fatalf("Known after cancelled filing = %v, %v", known, err)
	}
}

func benchmarkFiling(b *testing.B, parallel bool) {
	store, err := metadata.Open(context.Background(), filepath.Join(b.TempDir(), "metadata.sqlite"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	var next atomic.Int64
	now := time.Now()
	file := func() {
		n := next.Add(1)
		article := metadata.Article{
			History: metadata.History{MessageID: fmt.Sprintf("<%d@bench>", n), PostedAt: now, ArrivedAt: now},
			Body:    bodyFor(n, "local.a", "local.b"),
		}
		if err := store.File(context.Background(), article, ""); err != nil {
			b.Error(err)
		}
	}
	if !parallel {
		for b.Loop() {
			file()
		}
		return
	}
	b.SetParallelism(8)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			file()
		}
	})
}

func BenchmarkFile(b *testing.B)         { benchmarkFiling(b, false) }
func BenchmarkFileParallel(b *testing.B) { benchmarkFiling(b, true) }
