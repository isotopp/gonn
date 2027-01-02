package headerfile

import (
	"bytes"
	"context"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/threads"
)

// BenchmarkBuild makes the header file for the articles of a site: it asks the
// article store for the new arrivals and their numbers, reads each article from
// its buffer, and decodes and folds its header. A buffer and a store are filled
// first, with 20,000 articles or GONN_BENCH_ARTICLES; 300,000 take 1 GB.
//
//	GONN_BENCH_ARTICLES=300000 GONN_BENCH_READERS=1,4 \
//	go test -mod=vendor -run '^$' -bench Build -benchtime 3x ./internal/headerfile
//
// With GONN_BENCH_READERS goroutines it reads and decodes that many articles at
// once; the rows are still added in order. GONN_BENCH_COLD=1 drops the buffer
// from the file cache first, but not the files of the store.
func BenchmarkBuild(b *testing.B) {
	count := benchNumbers(b, "GONN_BENCH_ARTICLES", "20000")[0]
	corpus := newBenchCorpus(count)
	path := filepath.Join(b.TempDir(), "buffer")
	if err := spool.Create(path, 64<<20+int64(count)*6<<10); err != nil {
		b.Fatal(err)
	}
	buffer, err := spool.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer buffer.Close()
	store, err := articles.Open(b.Context(), filepath.Join(b.TempDir(), articles.Dirname), articles.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close(context.Background())
	benchFill(b, corpus, buffer, store)

	for _, readers := range benchNumbers(b, "GONN_BENCH_READERS", "4") {
		b.Run(fmt.Sprintf("articles=%d/readers=%d", count, readers), func(b *testing.B) {
			var finding, reading, adding time.Duration
			var size int64
			for b.Loop() {
				if os.Getenv("GONN_BENCH_COLD") != "" {
					if err := dropFileCache(path); err != nil {
						b.Fatal(err)
					}
				}
				began := time.Now()
				rows, tokens := benchArrivals(b, store, count)
				finding += time.Since(began)
				began = time.Now()
				var next atomic.Int64
				var wait sync.WaitGroup
				for range readers {
					wait.Go(func() {
						for i := int(next.Add(1)) - 1; i < len(rows); i = int(next.Add(1)) - 1 {
							raw, err := buffer.Read(tokens[i])
							if err != nil {
								b.Error(err)
								return
							}
							readHeader(raw, &rows[i])
						}
					})
				}
				wait.Wait()
				reading += time.Since(began)
				began = time.Now()
				file, err := Open(filepath.Join(b.TempDir(), "headers"), Options{})
				if err != nil {
					b.Fatal(err)
				}
				for _, row := range rows {
					if err := file.Append(row); err != nil {
						b.Fatal(err)
					}
				}
				if err := file.Close(); err != nil {
					b.Fatal(err)
				}
				size = file.Stats().Bytes
				adding += time.Since(began)
			}
			n := float64(count) * float64(b.N)
			b.ReportMetric(n/(finding+reading+adding).Seconds(), "rows/s")
			b.ReportMetric(finding.Seconds()/n*1e6, "µs-find/row")
			b.ReportMetric(reading.Seconds()/n*1e6, "µs-read/row")
			b.ReportMetric(adding.Seconds()/n*1e6, "µs-add/row")
			b.ReportMetric(float64(size)/float64(count), "bytes/row")
			b.ReportMetric(benchLoad(b), "load")
		})
	}
}

// benchFill files the articles of a corpus, 64 at a time.
func benchFill(b *testing.B, corpus *benchCorpus, buffer *spool.Buffer, store *articles.Store) {
	b.Helper()
	const atOnce = 64
	for first := 0; first < len(corpus.roots); first += atOnce {
		var wait sync.WaitGroup
		for i := first; i < min(first+atOnce, len(corpus.roots)); i++ {
			row := corpus.row(i)
			token, err := buffer.Store([]byte(corpus.text(i)))
			if err != nil {
				b.Fatal(err)
			}
			var groups []string
			for _, group := range row.Groups {
				groups = append(groups, group.Name)
			}
			wait.Go(func() {
				if err := store.Record(b.Context(), articles.Article{
					History: articles.History{MessageID: row.MessageID, PostedAt: row.Posted, ArrivedAt: row.Arrived},
					Body:    &articles.BodyMetadata{Token: token, Newsgroups: groups, FiledGroups: groups},
				}, nil); err != nil {
					b.Error(err)
				}
			})
		}
		wait.Wait()
	}
	if err := buffer.Sync(); err != nil {
		b.Fatal(err)
	}
	if err := store.Sync(b.Context()); err != nil {
		b.Fatal(err)
	}
}

// benchArrivals returns the articles of the store in the order of their
// filing, as far as the store knows them. ArrivalsSince gives neither a
// history ID nor numbers, so the ID is made up and each article is looked up a
// second time.
func benchArrivals(b *testing.B, store *articles.Store, count int) ([]Row, []spool.Token) {
	b.Helper()
	rows, tokens := make([]Row, count), make([]spool.Token, count)
	left := count
	for before := int64(0); ; {
		arrivals, next, err := store.ArrivalsSince(b.Context(), time.Unix(0, 0), before, 1000)
		if err != nil {
			b.Fatal(err)
		}
		for _, arrival := range arrivals {
			found, err := store.IndexedArticle(b.Context(), arrival.MessageID)
			if err != nil {
				b.Fatal(err)
			}
			left--
			row := Row{ID: int64(left) + 1, Arrived: time.Unix(1_790_000_000, 0), MessageID: arrival.MessageID}
			for _, group := range found.Memberships {
				row.Groups = append(row.Groups, Group{group.Group, group.Number})
			}
			rows[left], tokens[left] = row, arrival.Token
		}
		if before = next; next == 0 {
			break
		}
	}
	if left != 0 {
		b.Fatalf("%d of %d articles are missing", left, count)
	}
	return rows, tokens
}

// readHeader fills in what the header of an article says. It only does for the
// articles of the benchmark: readerapi parses From and dates with more care.
func readHeader(raw []byte, row *Row) {
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	var wanted []byte
	keep := false
	for line := range bytes.SplitAfterSeq(header, []byte("\n")) {
		if line[0] != ' ' && line[0] != '\t' {
			name, _, _ := bytes.Cut(line, []byte(":"))
			switch strings.ToLower(string(name)) {
			case "subject", "from", "date", "references":
				keep = true
			default:
				keep = false
			}
		}
		if keep {
			wanted = append(wanted, line...)
		}
	}
	for _, field := range articletext.Decode(wanted, "").Headers {
		switch strings.ToLower(field.Name) {
		case "subject":
			row.Subject = field.Value
		case "from":
			row.Name, row.Address, _ = strings.Cut(strings.TrimSuffix(field.Value, ">"), " <")
		case "date":
			row.Posted, _ = mail.ParseDate(field.Value)
		case "references":
			if ids := threads.References(field.Value, ""); len(ids) > 0 {
				row.Parent = ids[len(ids)-1]
			}
		}
	}
}

// The headers of the benchmark's articles give the same rows as the corpus
// itself, so both benchmarks measure the same.
func TestBenchmarksHaveTheSameRows(t *testing.T) {
	t.Parallel()
	corpus := newBenchCorpus(500)
	for i := range corpus.roots {
		want := corpus.row(i)
		got := Row{ID: want.ID, Arrived: want.Arrived, Groups: want.Groups, MessageID: want.MessageID}
		readHeader([]byte(corpus.text(i)), &got)
		if !got.Posted.Equal(want.Posted) {
			t.Fatalf("article %d is from %v; want %v", i, got.Posted, want.Posted)
		}
		got.Posted = want.Posted
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("article %d is %+v; want %+v", i, got, want)
		}
	}
}
