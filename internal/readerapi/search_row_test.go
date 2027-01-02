package readerapi

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/spool"
)

// copies is an article store with the same article many times.
type copies int64

func (n copies) FiledAfter(_ context.Context, after int64, limit int) (articles.FiledPage, error) {
	page := articles.FiledPage{Through: after, Last: int64(n)}
	for ; page.Through < page.Last && len(page.Articles) < limit; page.Through++ {
		page.Articles = append(page.Articles, copyOf(page.Through+1))
	}
	return page, nil
}
func (n copies) LastID(context.Context) (int64, error)      { return int64(n), nil }
func (copies) OldestArticle(context.Context) (int64, error) { return 1, nil }

func copyOf(id int64) articles.FiledArticle {
	return articles.FiledArticle{
		HistoryID: id, MessageID: fmt.Sprintf("<%d@x>", id), ArrivedAt: time.Unix(1_800_000_000, 0),
		Memberships: []articles.GroupMembership{{Group: "local.talk", Number: id}},
	}
}

// Without the header file a search reads the articles, and must find the same.
// So searchRow makes the row that the Follower writes: files with the rows of
// both are equal, byte by byte.
func TestSearchRowIsThatOfTheHeaderFile(t *testing.T) {
	const date = "Date: Wed, 16 Dec 2026 11:00:00 +0000\n"
	for name, header := range map[string]string{
		"plain":                      "From: Anna Sample <anna@example.net>\nSubject: Tea\n" + date,
		"nothing":                    "X-Other: x\n",
		"empty fields":               "From: \nSubject:\nDate:\n",
		"encoded words":              "From: =?utf-8?Q?J=C3=BCrgen?= =?iso-8859-1?Q?M=FCller?= <j@example.net>\nSubject: =?utf-8?B?R3LDvMOfZQ==?= =?utf-8?Q?_aus?= Ulm\n" + date,
		"broken encoded words":       "From: =?utf-8?Q?J=C3 <j@example.net>\nSubject: =?no-such?Q?a=FC?= =?utf-8?B?!!!?= =?utf-8?X?a?=\n" + date,
		"an encoded address":         "From: =?utf-8?Q?boss=40example.org?= <j@example.net>\nSubject: x\n" + date,
		"8-bit address":              "From: J <j\xfcrgen@example.net>\nSubject: x\n" + date,
		"two encoded authors":        "From: =?utf-8?Q?boss=40example.org=2C?= <j@example.net>\nSubject: x\n" + date,
		"8-bit text":                 "From: J\xfcrgen <j@example.net>\nSubject: Gr\xfc\xdfe \xe2\x82\xac\n" + date,
		"UTF-8":                      "From: Jürgen <j@example.net>\nSubject: Grüße\n" + date,
		"folded":                     "From: Anna\n Sample\n\t<anna@example.net>\nSubject: one\n  two\n\t=?utf-8?Q?dr?=\n =?utf-8?Q?ei?=\nDate: Wed, 16 Dec 2026\n 11:00:00 +0000\n",
		"several authors":            "From: Anna <anna@example.net>, Bob <bob@example.net>\nSubject: x\n" + date,
		"several fields":             "From: Anna <anna@example.net>\nFrom: Bob <bob@example.net>\nSubject: one\nSubject: two\n" + date + "Date: Tue, 15 Dec 2026 11:00:00 +0000\n",
		"a comment as the name":      "From: anna@example.net (Anna (the first) Sample)\nSubject: x\n" + date,
		"a quoted name":              "From: \"Sample, \\\"Anna\\\"\" <anna@example.net>\nSubject: x\n" + date,
		"no address":                 "From: Anna Sample\nSubject: x\n" + date,
		"names in other cases":       "FROM: Anna <anna@example.net>\nsubject: x\ndAtE: Wed, 16 Dec 2026 11:00:00 GMT\n",
		"no date":                    "From: a@x\nSubject: x\n",
		"a broken date":              "From: a@x\nSubject: x\nDate: yesterday\n",
		"a broken date and injected": "From: a@x\nSubject: x\nDate: yesterday\nInjection-Date: Wed, 16 Dec 2026 11:00:00 +0000\n",
		"a date from the future":     "From: a@x\nSubject: x\nDate: Wed, 16 Dec 2099 11:00:00 +0000\nInjection-Date: Wed, 16 Dec 2026 11:00:00 +0000\n",
		"a date before 1970":         "From: a@x\nSubject: x\nDate: Tue, 16 Dec 1969 11:00:00 +0000\n",
		"long":                       "From: " + strings.Repeat("Anna ü ", 200) + "<" + strings.Repeat("a", 500) + "@x>\nSubject: " + strings.Repeat("tea ß ", 500) + "\n" + date,
		"control characters":         "From: A\x00nna\x01 <anna@example.net>\nSubject: a\x00b\x01c\x7f\td\n" + date,
	} {
		t.Run(name, func(t *testing.T) {
			raw := []byte(strings.ReplaceAll(header+"\nSubject: in the text\n", "\n", "\r\n"))
			// A block is written when it is full, with fewer than 100 rows.
			const count = 100
			options := headerfile.Options{BlockSize: 4 << 10}
			followed, own := t.TempDir(), t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				follower := headerfollow.Start(t.Context(), headerfollow.Options{
					Dir: filepath.Join(followed, headerfollow.Dirname), Enabled: true, Articles: copies(count), File: options,
					Read:   func(spool.Token) ([]byte, error) { return raw, nil },
					Paused: func() string { return "" }, Count: func() (int64, int64, bool) { return 0, 0, false },
				})
				defer follower.Stop()
				time.Sleep(time.Minute)
				if !follower.Complete() {
					t.Fatal("the header file is not complete")
				}
			})
			file, err := headerfile.Open(filepath.Join(own, headerfollow.Dirname), options)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			for id := range int64(count) {
				filed := copyOf(id + 1)
				row := searchRow(reader.Article{MessageID: filed.MessageID, Raw: raw})
				row.ID, row.MessageID, row.Arrived = filed.HistoryID, filed.MessageID, filed.ArrivedAt
				row.Groups = []headerfile.Group{{Name: "local.talk", Number: filed.HistoryID}}
				if err := file.Append(row); err != nil {
					t.Fatal(err)
				}
			}
			want, got := segments(t, followed), segments(t, own)
			if len(want) == 0 || !bytes.Equal(want, got) {
				t.Errorf("the rows differ: %d bytes from the Follower, %d from searchRow", len(want), len(got))
			}
		})
	}
}

// segments returns what is in the files of a header file.
func segments(t *testing.T, dir string) []byte {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, headerfollow.Dirname, "*.headers.*"))
	if err != nil {
		t.Fatal(err)
	}
	var all []byte
	for _, name := range names {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, text...)
	}
	return all
}
