// Package formats checks that gonn can read the stores that a release has
// written. Other tests write a store and read it again with the same code, so
// they do not notice when both change.
package formats

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
)

// The stores are in testdata, and README.md there says how they were made. All
// that is expected of them is written here by hand. Do not take it from the
// packages: it would change with them.

const changed = "the format has changed; stores in use need a version number and a way to update"

// The identities of the two buffers.
var (
	first  = [16]byte{0xd0, 0x66, 0xa5, 0x27, 0x9d, 0x43, 0x9e, 0x1f, 0x52, 0x7b, 0xc6, 0xaf, 0x7d, 0x72, 0x60, 0x47}
	second = [16]byte{0x3c, 0xd4, 0xdb, 0x61, 0x50, 0xcf, 0x12, 0xc4, 0xde, 0xef, 0x8d, 0x3d, 0x19, 0x3c, 0xb7, 0x91}
)

// copyOf returns the path of a copy of a store.
func copyOf(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/v0.10.0")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name)
}

// compare reports each line that differs.
func compare(t *testing.T, store string, got []string, want string) {
	t.Helper()
	wanted := strings.Split(strings.TrimSpace(want), "\n")
	for i := range max(len(got), len(wanted)) {
		g, w := "nothing", "nothing"
		if i < len(got) {
			g = got[i]
		}
		if i < len(wanted) {
			w = strings.TrimSpace(wanted[i])
		}
		if g != w {
			t.Errorf("%s of v0.10.0: %s\n got %s\nwant %s", store, changed, g, w)
		}
	}
}

// at writes a token as the name of its buffer, its position and its length.
func at(token spool.Token) string {
	name := map[[16]byte]string{first: "first", second: "second"}[token.BufferID]
	if name == "" {
		name = fmt.Sprintf("%x", token.BufferID)
	}
	return fmt.Sprintf("%s:%d+%d", name, token.Position, token.Length)
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func TestBuffers(t *testing.T) {
	t.Parallel()
	article := func(name string, lines int) string {
		return "Path: news.example.com!not-for-mail\r\n" +
			"From: Alice Example <alice@example.com>\r\n" +
			"Newsgroups: example.test\r\n" +
			"Subject: The " + name + " article\r\n" +
			"Date: Mon, 02 Nov 2026 08:30:15 +0000\r\n" +
			"Message-ID: <" + name + "@news.example.com>\r\n\r\n" +
			strings.Repeat("A line of the "+name+" article.\r\n", lines)
	}
	type record struct {
		position, length int64
		article          string // empty if it is overwritten
	}
	for _, test := range []struct {
		file    string
		id      [16]byte
		end     int64
		records []record
	}{
		{"first.cycbuff", first, 53443, []record{
			{0, 259, ""},
			{287, 52757, article("long", 1812)},
			{53072, 343, article("wrapped", 4)},
		}},
		{"second.cycbuff", second, 3967, []record{
			{0, 287, article("withdrawn", 2)},
			{3643, 296, article("last", 3)},
		}},
	} {
		t.Run(test.file, func(t *testing.T) {
			t.Parallel()
			buffer, err := spool.Open(copyOf(t, test.file))
			if err != nil {
				t.Fatalf("%s of v0.10.0: %s: %v", test.file, changed, err)
			}
			defer buffer.Close()
			if buffer.ID() != test.id || buffer.End() != test.end {
				t.Errorf("%s of v0.10.0: %s\n got identity %x, end %d\nwant identity %x, end %d",
					test.file, changed, buffer.ID(), buffer.End(), test.id, test.end)
			}
			for _, r := range test.records {
				got, err := buffer.Read(spool.Token{BufferID: test.id, Position: r.position, Length: r.length})
				if r.article == "" && errors.Is(err, spool.ErrUnavailable) {
					continue
				}
				if err != nil || string(got) != r.article {
					t.Errorf("%s of v0.10.0: %s\nthe article at %d is %.300q, %v\nwant %.300q",
						test.file, changed, r.position, got, err, r.article)
				}
			}
		})
	}
}

func TestArticleStore(t *testing.T) {
	t.Parallel()
	const name = "articles.pebble"
	ctx := t.Context()
	store, err := articles.Open(ctx, copyOf(t, name), articles.Options{CacheSize: 1 << 20, MemTableSize: 1 << 20})
	if err != nil {
		t.Fatalf("%s of v0.10.0: %s: %v", name, changed, err)
	}
	defer store.Close(context.Background())

	var got []string
	add := func(format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) }
	read := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s of v0.10.0: %s: %v", name, changed, err)
		}
	}
	known := func() {
		t.Helper()
		var names []string
		for _, name := range []string{"overwritten", "expired", "long", "wrapped", "withdrawn", "rejected", "last"} {
			found, err := store.Known(ctx, "<"+name+"@news.example.com>")
			read(err)
			if found {
				names = append(names, name)
			}
		}
		add("known: %s", strings.Join(names, " "))
	}

	page, err := store.FiledAfter(ctx, 0, 100)
	read(err)
	for _, a := range page.Articles {
		add("article %d %s %s arrived %s in %v", a.HistoryID, a.MessageID, at(a.Token), stamp(a.ArrivedAt), a.Memberships)
	}
	last, err := store.LastID(ctx)
	read(err)
	add("last article %d", last)
	for _, buffer := range [][16]byte{first, second} {
		references, err := store.BufferReferencesAfter(ctx, buffer, 0, math.MaxInt64, 100)
		read(err)
		for _, r := range references {
			add("reference %d %s %s posted %s withdrawn %t", r.HistoryID, r.MessageID, at(r.Token), stamp(r.PostedAt), r.Unavailable)
		}
	}
	for _, group := range []string{"example.empty", "example.talk", "example.test"} {
		summary, err := store.GroupSummary(ctx, group)
		read(err)
		numbers, err := store.GroupArticles(ctx, group, 1, math.MaxInt64, 100)
		read(err)
		add("group %s: %d articles up to %d: %v", group, summary.Count, summary.High, numbers)
	}
	for _, now := range []int{29, 30} {
		key, owned, err := store.OwnedPostKey(ctx, "<wrapped@news.example.com>", "account-of-alice", time.Date(2026, 11, now, 12, 0, 0, 0, time.UTC))
		read(err)
		add("owned on day %d: %t %q", now, owned, strings.TrimRight(string(key[:]), "\x00"))
	}
	turn, _, err := store.MetabufTurn(ctx, "main")
	read(err)
	horizon, err := store.MetabufHorizon(ctx, "main")
	read(err)
	arrived, _, err := store.HistoryArrival(ctx, 1)
	read(err)
	add("metabuf main: %s until %d, horizon %d of %s", turn.Member, turn.End, horizon, stamp(arrived))
	known()

	// Expiry goes on where v0.10.0 was. The first week has expired, so the
	// article that is left of it is forgotten with its body. The second week
	// expires here, and the articles with a body stay known.
	references, err := store.BufferReferencesAfter(ctx, first, 0, 3, 100)
	read(err)
	cleared, err := store.ClearBodyReferences(ctx, references)
	read(err)
	weeks, err := store.PruneHistory(ctx, time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC))
	read(err)
	add("cleared %d, expired %d weeks", cleared, weeks)
	known()

	compare(t, name, got, `
		article 3 <long@news.example.com> first:287+52757 arrived 2026-11-03T09:30:15.123456789Z in [{example.test 2}]
		article 4 <wrapped@news.example.com> first:53072+343 arrived 2026-11-16T09:30:15.123456789Z in [{example.talk 1} {example.test 3}]
		article 7 <last@news.example.com> second:3643+296 arrived 2026-11-17T09:30:15.123456789Z in [{example.test 5}]
		last article 7
		reference 3 <long@news.example.com> first:287+52757 posted 2026-11-03T08:30:15.123456789Z withdrawn false
		reference 4 <wrapped@news.example.com> first:53072+343 posted 2026-11-16T08:30:15.123456789Z withdrawn false
		reference 5 <withdrawn@news.example.com> second:0+287 posted 2026-11-16T09:30:15.123456789Z withdrawn true
		reference 7 <last@news.example.com> second:3643+296 posted 2026-11-17T08:30:15.123456789Z withdrawn false
		group example.empty: 0 articles up to 1: []
		group example.talk: 1 articles up to 1: [{1 <wrapped@news.example.com>}]
		group example.test: 3 articles up to 5: [{2 <long@news.example.com>} {3 <wrapped@news.example.com>} {5 <last@news.example.com>}]
		owned on day 29: true "not a key, but as long as one is"
		owned on day 30: false ""
		metabuf main: second until 53248, horizon 1 of 2026-11-02T09:30:15.123456789Z
		known: long wrapped withdrawn rejected last
		cleared 1, expired 2 weeks
		known: wrapped withdrawn last`)
}

func TestQueue(t *testing.T) {
	t.Parallel()
	entries, err := peerqueue.Read(copyOf(t, "queue"))
	if err != nil {
		t.Fatalf("queue of v0.10.0: %s: %v", changed, err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, fmt.Sprintf("%d %s %s %s", e.Sequence, stamp(e.QueuedAt), at(e.Token), e.MessageID))
	}
	// The peer has answered the first of four.
	compare(t, "queue", got, `
		1794911415123456887 2026-11-17T10:31:15.123456789Z first:53072+343 <wrapped@news.example.com>
		1794911415123456988 2026-11-17T10:32:15.123456789Z second:0+287 <withdrawn@news.example.com>
		1794911415123457087 2026-11-17T10:33:15.123456789Z second:3643+296 <last@news.example.com>`)
}

// The first number in the progress is where all that comes before is settled, and those
// after it are the exceptions. In the file of the release, either way round would do.
func TestQueueWithASettledEntryAfterOneThatIsNot(t *testing.T) {
	t.Parallel()
	dir := copyOf(t, "queue")
	const progress = "7f157e78 298 98\n" // The entries are at 0, 98, 199 and 298.
	if err := os.WriteFile(filepath.Join(dir, "1794911415123456789.progress"), []byte(progress), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := peerqueue.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.MessageID)
	}
	compare(t, "queue", got, `
		<wrapped@news.example.com>
		<last@news.example.com>`)
}
