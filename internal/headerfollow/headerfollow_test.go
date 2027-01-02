package headerfollow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/spool"
)

// site stands in for the article store and the buffers. The position of a token is
// the history ID of its article.
type site struct {
	mu     sync.Mutex
	last   int64
	oldest int64
	texts  map[int64]string // without those that are withdrawn
	filed  map[int64]time.Time
	fails  error // of each call
	// counted is what the last count of the articles found, at the history ID
	// countedAt. Without counts there was none yet.
	counted, countedAt int64
	counts             bool
	low                string
	slow               time.Duration // of each read
	room               func() (int64, error)
	moved              func()
	removeAll          func(string) error
	syncDirectory      func(string) error

	dir  string
	log  logText
	file headerfile.Options
}

// logText is a log that a test reads while the Follower may write.
type logText struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *logText) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

func (l *logText) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func newSite(t *testing.T) *site {
	return &site{
		texts: map[int64]string{}, filed: map[int64]time.Time{}, oldest: 1, dir: filepath.Join(t.TempDir(), Dirname),
		// About ten rows in a block.
		file: headerfile.Options{BlockSize: 1 << 10, SegmentBlocks: 4},
	}
}

// add files articles with the subjects "article <ID>".
func (s *site) add(count int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for range count {
		s.last++
		s.filed[s.last] = time.Now()
		s.texts[s.last] = fmt.Sprintf("Subject: article %d\r\nFrom: Anna <anna@example.net>\r\nDate: Tue, 29 Dec 2026 12:00:00 +0000\r\n\r\nbody\r\n", s.last)
	}
}

// change changes the site as fn says, while the Follower runs.
func (s *site) change(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *site) FiledAfter(_ context.Context, after int64, limit int) (articles.FiledPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	page := articles.FiledPage{Through: after, Last: s.last}
	for page.Through < s.last && limit > 0 && s.fails == nil {
		page.Through++
		limit--
		if arrived, ok := s.filed[page.Through]; ok && page.Through >= s.oldest {
			page.Articles = append(page.Articles, articles.FiledArticle{
				HistoryID: page.Through, MessageID: fmt.Sprintf("<%d@example.net>", page.Through),
				Token: spool.Token{Position: page.Through}, ArrivedAt: arrived,
				Memberships: []articles.GroupMembership{{Group: "a.b", Number: page.Through}},
			})
		}
	}
	return page, s.fails
}

func (s *site) LastID(context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.fails
}

func (s *site) OldestArticle(context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oldest, s.fails
}

func (s *site) count() (int64, int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counted, s.countedAt, s.counts
}

func (s *site) read(token spool.Token) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slow := s.slow; slow > 0 {
		s.mu.Unlock()
		time.Sleep(slow)
		s.mu.Lock()
	}
	switch text := s.texts[token.Position]; text {
	case "":
		return nil, nil
	case "unreadable":
		return nil, syscall.EIO
	case "hostile":
		panic("hostile")
	default:
		return []byte(text), nil
	}
}

func (s *site) paused() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.low
}

func (s *site) start(t *testing.T) *Follower {
	t.Helper()
	f := Start(t.Context(), Options{
		Dir: s.dir, Enabled: true, Articles: s, Read: s.read, Paused: s.paused, File: s.file,
		Count: s.count, MinGone: 100, Room: s.room, moved: s.moved,
		removeAll: s.removeAll, syncDirectory: s.syncDirectory,
		Logger: slog.New(slog.NewTextHandler(&s.log, nil)),
	})
	t.Cleanup(f.Stop)
	synctest.Wait()
	return f
}

// pass lets the time pass, and the Follower finish what it does then.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (s *site) logged(t *testing.T, text string, want int) {
	t.Helper()
	if got := strings.Count(s.log.String(), text); got != want {
		t.Errorf("%q is in the log %d times; want %d:\n%s", text, got, want, s.log.String())
	}
}

// has checks that a search finds the articles with these IDs and no others.
func has(t *testing.T, f *Follower, want ...int64) {
	t.Helper()
	hits, err := f.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, hit := range hits {
		ids = append(ids, hit.ID)
	}
	slices.Reverse(ids)
	if !slices.Equal(ids, want) {
		t.Fatalf("the file has %d articles, %v; want %d, %v", len(ids), ids, len(want), want)
	}
}

// from returns the numbers first to last.
func from(first, last int64) (ids []int64) {
	for ; first <= last; first++ {
		ids = append(ids, first)
	}
	return ids
}

func expectState(t *testing.T, f *Follower, want State, reason string) Stats {
	t.Helper()
	stats, err := f.Stats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stats.State != want || !strings.Contains(stats.Reason, reason) || reason == "" && stats.Reason != "" {
		t.Fatalf("the state is %v (%s); want %v (%s)", stats.State, stats.Reason, want, reason)
	}
	return stats
}

func TestItFollowsAndGoesOnAfterAStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(1200) // More than two pages.
		f := s.start(t)
		has(t, f, from(1, 1200)...)
		if stats := expectState(t, f, Following, ""); stats.File.Rows != 1200 || stats.Behind != 0 || stats.Lag != 0 || !f.Complete() || !stats.Complete {
			t.Fatalf("the numbers are %+v", stats)
		}
		s.add(5)
		time.Sleep(lookEvery / 2)
		if stats := expectState(t, f, Following, ""); stats.Behind != 5 || stats.Lag != lookEvery/2 {
			t.Fatalf("before the next look it is %d articles and %v behind", stats.Behind, stats.Lag)
		}
		pass(lookEvery)
		has(t, f, from(1, 1205)...)

		f.Stop()
		if _, err := f.Search(t.Context(), headerfile.Query{Limit: 1}); !errors.Is(err, ErrOff) {
			t.Fatalf("a search after the end: %v", err)
		}
		s.add(5)
		f = s.start(t)
		has(t, f, from(1, 1210)...)
		s.logged(t, "added=1200", 1)
		s.logged(t, "added=1210", 0) // It went on, and did not begin again.
		s.logged(t, "level=WARN", 0)
	})
}

func TestARowSaysWhatTheMenuShows(t *testing.T) {
	arrived := time.Unix(1_790_000_000, 0)
	row := newRow(articles.FiledArticle{
		HistoryID: 7, MessageID: "<7@example.net>", ArrivedAt: arrived,
		Memberships: []articles.GroupMembership{{Group: "a.b", Number: 3}, {Group: "c", Number: 4}},
	}, []byte("From: =?utf-8?q?M=C3=BCller=2C_Hans?=\r\n <hans@example.net>\r\nSubject: =?utf-8?q?Gr=C3=BC=C3=9Fe?=\r\n"+
		"Date: Tue, 29 Dec 2026 12:00:00 +0100\r\nReferences: <1@example.net>\r\n <2@example.net>\r\nIn-Reply-To: <3@example.net>\r\n\r\nSubject: no\r\n"))
	want := headerfile.Row{
		ID: 7, Arrived: arrived, Posted: time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC),
		Groups: []headerfile.Group{{Name: "a.b", Number: 3}, {Name: "c", Number: 4}}, MessageID: "<7@example.net>", Parent: "<2@example.net>",
		Subject: "Grüße", Name: "Müller, Hans", Address: "hans@example.net",
	}
	if fmt.Sprint(row) != fmt.Sprint(want) {
		t.Errorf("the row is\n%+v; want\n%+v", row, want)
	}
	row = newRow(articles.FiledArticle{}, []byte("In-Reply-To: <3@example.net>\r\n\r\n"))
	if row.Parent != "<3@example.net>" {
		t.Errorf("without References the parent is %q", row.Parent)
	}
}

// One that is withdrawn, gone, unreadable or makes gonn stumble has no row, and
// holds up no other.
func TestItLeavesOutWhatItCannotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(8)
		delete(s.filed, 2)
		delete(s.texts, 3)
		s.texts[4], s.texts[5], s.texts[6] = "unreadable", "unreadable", "hostile"
		f := s.start(t)
		pass(patience + unreadEvery)
		has(t, f, 1, 7, 8)
		if stats := expectState(t, f, Following, ""); stats.Unreadable != 2 {
			t.Errorf("%d articles count as unreadable; want 2", stats.Unreadable)
		}
		s.logged(t, "leaves out articles that cannot be read", 1)
		s.logged(t, "<6@example.net>", 1)
	})
}

// Searches and thread lookups are counted apart, by how they end. One that asks
// nothing of the file does not count.
func TestItCountsAndTimesSearches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		query := headerfile.Query{Subject: []string{"article"}, Limit: 5}
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		for _, ctx := range []context.Context{t.Context(), t.Context(), gone} {
			_, _ = f.Search(ctx, query)
		}
		if _, err := f.Search(t.Context(), headerfile.Query{Subject: []string{""}, Limit: 5}); !errors.Is(err, headerfile.ErrEmptyWord) {
			t.Fatalf("a search for an empty word: %v", err)
		}
		if _, err := f.Thread(t.Context(), []string{"<1@example.net>"}, 5); err != nil {
			t.Fatal(err)
		}
		slow := errors.New("broken")
		if _, err := f.ask(t.Context(), &f.threads, func(*headerfile.File) ([]headerfile.Hit, error) {
			time.Sleep(time.Second)
			return nil, slow
		}); !errors.Is(err, slow) {
			t.Fatal(err)
		}
		if _, err := f.ask(t.Context(), &f.threads, func(*headerfile.File) ([]headerfile.Hit, error) {
			time.Sleep(time.Second)
			return nil, nil
		}); err != nil {
			t.Fatal(err)
		}
		f.SetEnabled(false)
		synctest.Wait()
		_, _ = f.Search(t.Context(), query) // ErrOff

		stats := expectState(t, f, Off, "")
		if q := stats.Searches; q.Answered.Count != 2 || q.Aborted != 1 || q.Failed != 0 {
			t.Errorf("the searches are %+v", q)
		}
		if q := stats.Threads; q.Answered.Count != 2 || q.Answered.Sum != time.Second || q.Aborted != 0 || q.Failed != 1 {
			t.Errorf("the thread lookups are %+v", q)
		}
	})
}

func TestItSwitchesOffAndOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		f.SetEnabled(false)
		synctest.Wait()
		stats := expectState(t, f, Off, "")
		if stats.Enabled || stats.File != (headerfile.Stats{}) || stats.Behind != 0 || f.Complete() || stats.Complete {
			t.Fatalf("switched off, the numbers are %+v", stats)
		}
		if files, err := os.ReadDir(filepath.Dir(s.dir)); err != nil || len(files) != 0 {
			t.Fatalf("switched off, there are still %v, %v", files, err)
		}
		if _, err := f.Search(t.Context(), headerfile.Query{Limit: 1}); !errors.Is(err, ErrOff) {
			t.Fatalf("a search without a file: %v", err)
		}
		if err := f.Rebuild(); !errors.Is(err, ErrOff) {
			t.Fatalf("a rebuild without a file: %v", err)
		}
		s.add(1)
		f.SetEnabled(true)
		synctest.Wait()
		has(t, f, from(1, 101)...)

		// Switched off while gonn was stopped.
		f.Stop()
		f = Start(t.Context(), Options{Dir: s.dir, Articles: s, Read: s.read, Paused: s.paused})
		defer f.Stop()
		synctest.Wait()
		if _, err := os.Stat(s.dir); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("the file of a site that switched it off: %v", err)
		}
	})
}

func TestItWaitsForSpace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		var full error
		s.file.WriteAt = func(file *os.File, data []byte, at int64) (int, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if full != nil {
				return 0, full
			}
			return file.WriteAt(data, at)
		}
		s.low = "low free space"
		s.add(100)
		f := s.start(t)
		expectState(t, f, Paused, "low free space")
		pass(time.Hour)
		s.change(func() { s.low = "" })
		pass(lookEvery)
		has(t, f, from(1, 100)...)
		s.logged(t, "waits for space", 1)
		s.logged(t, "goes on", 1)

		// Without a check of the free space, the disk itself says it.
		s.change(func() { full = &fs.PathError{Op: "write", Err: syscall.ENOSPC} })
		s.add(100)
		pass(time.Hour)
		if stats := expectState(t, f, Paused, "no space left"); stats.Behind == 0 || stats.Lag < time.Hour {
			t.Fatalf("on a full disk it is only %d articles and %v behind", stats.Behind, stats.Lag)
		}
		s.change(func() { full = syscall.EIO })
		pass(time.Hour)
		expectState(t, f, Failed, "input/output error")
		s.change(func() { full = nil })
		pass(failureRetry)
		has(t, f, from(1, 200)...)
		expectState(t, f, Following, "")
		s.logged(t, "waits for space", 2)
		s.logged(t, "tries again", 1)
	})
}

// A failure of the article store says nothing of the file, whatever error it is.
func TestItKeepsTheFileWhenTheArticleStoreFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		s.change(func() { s.fails = fs.ErrNotExist })
		pass(time.Hour)
		if state, reason := f.State(); state != Failed || !strings.Contains(reason, "article store") {
			t.Fatalf("the state is %v (%s)", state, reason)
		}
		if !f.Complete() {
			t.Fatal("the file does not count as complete, though nothing is filed")
		}
		has(t, f, from(1, 100)...)
		s.change(func() { s.fails = nil })
		pass(failureRetry)
		expectState(t, f, Following, "")
		s.logged(t, "made again", 0)
	})
}

func TestItDeletesWhatIsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(400)
		f := s.start(t)
		segments := expectState(t, f, Following, "").File.Segments
		s.change(func() { s.oldest = 300 })
		pass(tendEvery + lookEvery)
		stats := expectState(t, f, Following, "")
		if stats.File.Segments >= segments/2 || stats.File.Rows < 101 {
			t.Fatalf("of %d segments %d are left, with %d rows", segments, stats.File.Segments, stats.File.Rows)
		}
	})
}

// overwrite removes the articles from first to last, as a buffer that wraps does,
// and counts the rest.
func (s *site) overwrite(first, last int64) {
	s.change(func() {
		for id := first; id <= last; id++ {
			delete(s.filed, id)
			delete(s.texts, id)
		}
		s.counted, s.countedAt, s.counts = int64(len(s.filed)), s.last, true
	})
}

const madeSmaller = "most of the header file is about articles that are gone"

// The first article is in a buffer that never wraps, and keeps all segments.
func TestItGivesBackTheSpaceThatASlowBufferHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(400)
		f := s.start(t)
		before := expectState(t, f, Following, "").File

		// Half of the rows, and less, may be for articles that are gone.
		s.overwrite(2, 201)
		pass(tendEvery + lookEvery)
		if rows := expectState(t, f, Following, "").File.Rows; rows != 400 {
			t.Fatalf("with half of the articles there are %d rows", rows)
		}
		s.logged(t, madeSmaller, 0)

		s.overwrite(202, 301)
		pass(tendEvery + lookEvery)
		has(t, f, append([]int64{1}, from(302, 400)...)...)
		after := expectState(t, f, Following, "").File
		if after.Rows != 100 || after.Bytes > before.Bytes/2 || !f.Complete() {
			t.Fatalf("the file had %+v and has %+v", before, after)
		}
		s.logged(t, "level=INFO msg=\""+madeSmaller, 1)
		s.logged(t, "rows=400 articles=100", 1)

		// Not again on this day, also after a start.
		s.add(400)
		pass(lookEvery)
		s.overwrite(302, 800)
		pass(time.Hour)
		s.logged(t, madeSmaller, 1)
		f.Stop()
		f = s.start(t)
		pass(time.Hour)
		if rows := expectState(t, f, Following, "").File.Rows; rows < 400 { // The last block was only in memory.
			t.Fatalf("on the same day %d of 500 rows are left", rows)
		}
		s.logged(t, madeSmaller, 1)
		pass(renewEvery)
		has(t, f, 1)
		s.logged(t, madeSmaller, 2)
		s.logged(t, "level=WARN", 0)
	})
}

func TestItKeepsAFileThatNeedNotBeSmaller(t *testing.T) {
	for name, test := range map[string]struct {
		articles int
		change   func(s *site)
	}{
		// 99 of 100 rows are for articles that are gone, but that is little.
		"a small site": {100, func(s *site) { s.overwrite(2, 100) }},
		"not counted":  {400, func(s *site) { s.overwrite(2, 400); s.change(func() { s.counts = false }) }},
		// The count is from before the articles were filed.
		"an old count": {400, func(s *site) { s.change(func() { s.counted, s.countedAt, s.counts = 10, 10, true }) }},
		"low space":    {400, func(s *site) { s.overwrite(2, 400); s.change(func() { s.low = "low free space" }) }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSite(t)
				s.add(test.articles)
				f := s.start(t)
				test.change(s)
				pass(time.Hour)
				if stats, err := f.Stats(t.Context()); err != nil || stats.File.Rows < test.articles/2 {
					t.Errorf("the file has %d rows, %v", stats.File.Rows, err)
				}
				s.logged(t, madeSmaller, 0)
			})
		})
	}
}

// Until the file is complete, its rows cannot be compared with the articles.
func TestItIsCompleteBeforeItIsMadeSmaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(400)
		s.start(t).Stop()
		s.add(2 * pageSize)
		s.overwrite(2, s.last)
		f := s.start(t)
		pass(tendEvery + lookEvery)
		has(t, f, 1)
		before, _, found := strings.Cut(s.log.String(), madeSmaller)
		if complete := strings.Count(before, "the header file is complete"); !found || complete != 2 {
			t.Errorf("it was complete %d times before; want 2, one for each start:\n%s", complete, s.log.String())
		}
	})
}

// Each has its own day, and making the file smaller does not forget a repair.
func TestARepairAndASmallerFileDoNotBlockEachOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(1000)
		f := s.start(t)
		spoil := func() {
			t.Helper()
			damage(t, s)
			if _, err := f.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 2000}); err != nil {
				t.Fatal(err)
			}
			pass(lookEvery)
		}
		spoil()
		s.logged(t, "is damaged and is made again", 1)
		s.overwrite(2, 700)
		pass(tendEvery + lookEvery)
		s.logged(t, madeSmaller, 1)

		// The repair is still known, also after a start.
		f.Stop()
		f = s.start(t)
		spoil()
		s.logged(t, "is damaged and is made again", 1)
		s.logged(t, "damaged again", 1)

		// A rebuild begins both anew.
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		s.add(400)
		pass(lookEvery)
		s.overwrite(701, 1400)
		pass(tendEvery + lookEvery)
		has(t, f, 1)
		s.logged(t, madeSmaller, 2)
	})
}

// damage writes over the middle of a segment that is not the newest.
func damage(t *testing.T, s *site) {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(s.dir, "*.headers.*"))
	if err != nil || len(names) < 3 {
		t.Fatalf("the segments are %v, %v", names, err)
	}
	file, err := os.OpenFile(names[len(names)-2], os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteAt([]byte("damage"), 1<<10+100); err != nil {
		t.Fatal(err)
	}
}

func TestItRepairsDamageOnceADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(200)
		f := s.start(t)
		find := func() (found int) {
			hits, err := f.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 1000})
			if err != nil {
				t.Fatal(err)
			}
			return len(hits)
		}
		damage(t, s)
		if find() == 200 { // This search finds the damage.
			t.Fatal("the damage has no effect")
		}
		pass(lookEvery)
		has(t, f, from(1, 200)...)
		s.logged(t, "is damaged and is made again", 1)

		// Again on the same day: gonn goes on with what there is, also after a
		// start.
		damage(t, s)
		find()
		pass(time.Hour)
		expectState(t, f, Following, "")
		s.logged(t, "damaged again", 1)
		f.Stop()
		f = s.start(t)
		find()
		pass(time.Hour)
		if found := find(); found == 0 || found == 200 {
			t.Fatalf("%d articles are found in a damaged file", found)
		}
		s.logged(t, "is damaged and is made again", 1)
		s.logged(t, "damaged again", 2)

		// The operator need not wait.
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		has(t, f, from(1, 200)...)

		damage(t, s)
		find()
		pass(lookEvery)
		has(t, f, from(1, 200)...)
		damage(t, s)
		find()
		pass(repairEvery)
		has(t, f, from(1, 200)...)
		s.logged(t, "is damaged and is made again", 3)
	})
}

func TestItRepairsAFileThatCannotBeOpened(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, s *site, segments []string){
		"another format": func(t *testing.T, s *site, segments []string) {
			if err := os.Rename(segments[0], strings.TrimSuffix(segments[0], "v1")+"v9"); err != nil {
				t.Fatal(err)
			}
		},
		"a missing segment": func(t *testing.T, s *site, segments []string) {
			if err := os.Remove(segments[1]); err != nil {
				t.Fatal(err)
			}
		},
		"no directory": func(t *testing.T, s *site, segments []string) {
			if err := os.RemoveAll(s.dir); err != nil {
				t.Fatal(err)
			}
		},
		"a deletion that was cut off": func(t *testing.T, s *site, segments []string) {
			if err := os.Rename(s.dir, s.dir+removing); err != nil {
				t.Fatal(err)
			}
		},
		// After a power loss, the store gives the last IDs out again.
		"rows from the future": func(t *testing.T, s *site, segments []string) {
			for ; s.last > 100; s.last-- {
				delete(s.filed, s.last)
				delete(s.texts, s.last)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSite(t)
				s.add(200)
				s.start(t).Stop()
				segments, err := filepath.Glob(filepath.Join(s.dir, "*.headers.*"))
				if err != nil || len(segments) < 3 {
					t.Fatalf("the segments are %v, %v", segments, err)
				}
				spoil(t, s, segments)
				f := s.start(t)
				s.add(10)
				pass(lookEvery)
				has(t, f, from(1, s.last)...)
				expectState(t, f, Following, "")
				if _, err := os.Stat(s.dir + removing); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("the old file is still there: %v", err)
				}
			})
		})
	}
}

// If the directory goes while gonn runs, only its name is missing at first.
func TestItNoticesThatTheDirectoryIsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		pass(lookEvery)
		if err := os.RemoveAll(s.dir); err != nil {
			t.Fatal(err)
		}
		pass(tendEvery + lookEvery)
		has(t, f, from(1, 100)...)
		if _, err := os.Stat(s.dir); err != nil {
			t.Fatal(err)
		}
		s.logged(t, "is damaged and is made again", 1)
	})
}

func TestItRestsWhileArticlesAreFiled(t *testing.T) {
	t.Parallel()
	const took = 5 * time.Millisecond
	for _, test := range []struct {
		took  time.Duration
		filed int64
		since time.Duration
		want  time.Duration
	}{
		{took, 0, took, 0},
		{took, 5, 0, 0}, // Only a test has two pages at the same moment.
		{took, 100, time.Second, took / 10},
		{took, 1000, time.Second, took},
		{took, 5000, time.Second, 5 * took},
		{took, 70000, time.Second, mostRest * took},
		{time.Minute, 5000, time.Second, longestRest},
	} {
		if got := Rest(test.took, test.filed, test.since, mostRest); got != test.want {
			t.Errorf("after %v with %d articles in %v it rests %v; want %v", test.took, test.filed, test.since, got, test.want)
		}
	}
}
