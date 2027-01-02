// Command make makes the stores of ../v0.10.0 in the directory given to it.
// It is built from the sources of a release, not from those around it:
// ../README.md has the commands.
package main

import (
	"context"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
)

const bufferSize = 64 << 10

var ctx = context.Background()

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: make <new directory>")
	}
	dir := os.Args[1]
	check(os.Mkdir(dir, 0o700))
	tokens := makeBuffers(dir)
	makeArticles(filepath.Join(dir, "articles.pebble"), tokens)
	makeQueue(filepath.Join(dir, "queue"), tokens)
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func must[T any](value T, err error) T {
	check(err)
	return value
}

func id(name string) string { return "<" + name + "@news.example.com>" }

// day is a time in November 2026.
func day(day, hour int) time.Time {
	return time.Date(2026, 11, day, hour, 30, 15, 123456789, time.UTC)
}

// article is a small one, or one with many lines.
func article(name string, lines int) []byte {
	return []byte("Path: news.example.com!not-for-mail\r\n" +
		"From: Alice Example <alice@example.com>\r\n" +
		"Newsgroups: example.test\r\n" +
		"Subject: The " + name + " article\r\n" +
		"Date: Mon, 02 Nov 2026 08:30:15 +0000\r\n" +
		"Message-ID: " + id(name) + "\r\n\r\n" +
		strings.Repeat("A line of the "+name+" article.\r\n", lines))
}

// makeBuffers makes two buffers. The third article of the first one runs over
// its end, and overwrites the first article. The second one was in use when
// gonn was killed, and was then used again: such a buffer has another kind of
// cursor.
func makeBuffers(dir string) map[string]spool.Token {
	tokens := map[string]spool.Token{}
	store := func(b *spool.Buffer, name string, lines int) {
		tokens[name] = must(b.Store(article(name, lines)))
	}

	path := filepath.Join(dir, "first.cycbuff")
	check(spool.Create(path, bufferSize))
	first := must(spool.Open(path))
	store(first, "overwritten", 1)
	store(first, "long", 1812)
	store(first, "wrapped", 4)
	check(first.Close())

	running := filepath.Join(dir, "running")
	path = filepath.Join(dir, "second.cycbuff")
	check(spool.Create(running, bufferSize))
	killed := must(spool.Open(running))
	store(killed, "withdrawn", 2)
	check(killed.Sync())
	check(os.WriteFile(path, must(os.ReadFile(running)), 0o600))
	check(killed.Close())
	check(os.Remove(running))
	second := must(spool.Open(path))
	store(second, "last", 3)
	check(second.Close())
	return tokens
}

// makeArticles files into two weeks, and lets the first one expire. The store
// is closed and opened in between, so the first rows are in a table and the
// others in the log.
func makeArticles(path string, tokens map[string]spool.Token) {
	options := articles.Options{CacheSize: 1 << 20, MemTableSize: 1 << 20}
	history := func(name string, arrived time.Time) articles.History {
		return articles.History{MessageID: id(name), PostedAt: arrived.Add(-time.Hour), ArrivedAt: arrived}
	}
	file := func(s *articles.Store, name string, arrived time.Time, groups []string, apply func(articles.Filing) error) {
		check(s.Record(ctx, articles.Article{
			History: history(name, arrived),
			Body:    &articles.BodyMetadata{Token: tokens[name], Newsgroups: groups, FiledGroups: groups},
		}, apply))
	}

	store := must(articles.Open(ctx, path, options))
	file(store, "overwritten", day(2, 9), []string{"example.test", "example.empty"}, nil)
	check(store.Remember(ctx, history("expired", day(2, 10))))
	file(store, "long", day(3, 9), []string{"example.test"}, nil)
	check(store.Close(ctx))

	store = must(articles.Open(ctx, path, options))
	file(store, "wrapped", day(16, 9), []string{"example.talk", "example.test"}, func(f articles.Filing) error {
		owner := articles.PostOwnership{
			AccountID: "account-of-alice",
			Key:       [32]byte([]byte("not a key, but as long as one is")),
			ExpiresAt: day(30, 9),
		}
		return f.RecordOwner(history("wrapped", day(16, 9)), owner)
	})
	file(store, "withdrawn", day(16, 10), []string{"example.test"}, nil)
	check(store.Remember(ctx, history("rejected", day(16, 11))))
	file(store, "last", day(17, 9), []string{"example.test"}, func(f articles.Filing) error {
		return f.Withdraw(id("withdrawn"))
	})

	check(store.SetMetabufTurn(ctx, "main", articles.MetabufTurn{Member: "second", End: 53248}))
	overwritten := must(store.BufferReferencesAfter(ctx, tokens["overwritten"].BufferID, 0, math.MaxInt64, 1))
	must(store.ClearOverwrittenReferences(ctx, "main", overwritten))
	if weeks := must(store.PruneHistory(ctx, day(12, 0))); weeks != 1 {
		log.Fatalf("%d weeks have expired, not 1", weeks)
	}
	check(store.Close(ctx))
}

// makeQueue queues four articles. The peer has answered the first, had no
// answer for the second, and was not offered the others.
func makeQueue(dir string, tokens map[string]spool.Token) {
	queue := must(peerqueue.Open(dir, peerqueue.Options{}))
	for i, name := range []string{"long", "wrapped", "withdrawn", "last"} {
		check(queue.Append(peerqueue.Entry{
			QueuedAt: day(17, 10).Add(time.Duration(i) * time.Minute), Token: tokens[name], MessageID: id(name),
		}))
	}
	taken := must(queue.Take(day(17, 11), time.Time{}, 2))
	queue.Settle(taken[:1])
	check(queue.Sync())
	check(queue.Close())
}
