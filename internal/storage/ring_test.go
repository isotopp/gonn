package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spool"
)

// ringMember is a member of the metabuf ring. Its data capacity holds
// records fixture articles plus spare bytes, a fraction of one article given
// by spare. A turn holds as many whole articles as fit in one capacity.
type ringMember struct {
	name    string
	records int64
	spare   int64
}

// ringMembers is a ring of three members. Its first round files articles 0 to 3
// in small, 4 to 9 in large and 10 to 12 in medium. The second files 13 to 16,
// 17 to 22 and 23 to 25, and the third begins with 26 to 29 in small.
var ringMembers = []ringMember{{"small", 4, 2}, {"large", 6, 3}, {"medium", 3, 0}}

// drainMembers is a ring of four members. Its first round files articles
// 0 to 3 in one, 4 to 9 in two, 10 to 12 in three, and 13 to 16 in four.
var drainMembers = []ringMember{{"one", 4, 2}, {"two", 6, 3}, {"three", 3, 0}, {"four", 4, 2}}

const (
	ringArticleSize = 100
	ringDataStart   = 3 * 4096 // spool header and cursor pages
)

// testRing is a site with the metabuf ring. All its articles have the same length.
// Nothing sweeps or expires but the test.
type testRing struct {
	*testSite
	manager *Manager
	date    time.Time
	members map[[16]byte]string
}

func newTestRing(t *testing.T, list []ringMember) *testRing {
	t.Helper()
	r := &testRing{testSite: newTestSite(t), date: time.Now().Truncate(time.Second), members: make(map[[16]byte]string)}
	config := "buffers:\n  - {name: default, size: 64KiB}\n"
	var names []string
	for _, member := range list {
		record := spool.RecordSize(ringArticleSize)
		size := ringDataStart + member.records*record
		if member.spare != 0 {
			size += record / member.spare
		}
		must(t, spool.Create(filepath.Join(r.storage, member.name+".cycbuff"), size))
		config += "  - {name: " + member.name + ", size: " + sitefile.FormatCapacity(size) + "}\n"
		names = append(names, member.name)
	}
	r.write(rulesFilename, config+"metabufs:\n  - {name: default, members: [default]}\n  - {name: ring, members: ["+
		strings.Join(names, ", ")+"]}\nrules:\n  - {name: default, groups: '*', to: ring}\n")
	r.manager = r.open()
	for _, name := range names {
		r.members[r.manager.Active().Buffers[name].ID()] = name
	}
	return r
}

func ringID(i int) string { return fmt.Sprintf("<ring-%04d@example.net>", i) }

// store appends article i with the configuration in snapshot, or the published
// one if a member was retired meanwhile. The article is in the gate of its
// buffer until release is called.
func (r *testRing) store(ctx context.Context, snapshot Snapshot, i int) (token spool.Token, release func(), err error) {
	raw := fmt.Appendf(nil, "%-*s", ringArticleSize, ringID(i))
	token, release, err = r.manager.Store(ctx, snapshot, "ring", raw, spool.Token{})
	for errors.Is(err, ErrMemberRetired) {
		token, release, err = r.manager.Store(ctx, r.manager.Active(), "ring", raw, spool.Token{})
	}
	return token, release, err
}

// record files the metadata of article i.
func (r *testRing) record(i int, token spool.Token) error {
	return r.history.Record(r.t.Context(), articles.Article{
		History: articles.History{MessageID: ringID(i), PostedAt: r.date, ArrivedAt: r.date},
		Body:    &articles.BodyMetadata{Token: token, Newsgroups: []string{"a"}, FiledGroups: []string{"a"}},
	}, nil)
}

// file files the articles numbered from first to last.
func (r *testRing) file(first, last int) {
	r.t.Helper()
	for i := first; i <= last; i++ {
		token, release, err := r.store(r.t.Context(), r.manager.Active(), i)
		must(r.t, err)
		err = r.record(i, token)
		release()
		must(r.t, err)
	}
}

func (r *testRing) retire(member string) {
	r.t.Helper()
	_, err := r.manager.RetireBuffer(r.t.Context(), []string{member})
	must(r.t, err)
}

// expire does what daily expiry does with the buffers. No article of the ring
// is as old as the cutoff.
func (r *testRing) expire() {
	r.t.Helper()
	defer r.manager.BeginExpiry()()
	_, err := r.manager.ExpireMembers(r.t.Context(), r.date.Add(-24*time.Hour))
	must(r.t, err)
}

// sweep runs the first pass of a new sweeper, as gonn makes one when it starts.
func (r *testRing) sweep() {
	r.t.Helper()
	_, err := r.manager.NewWrapSweeper().Run(r.t.Context())
	must(r.t, err)
}

// references returns the history IDs of the articles that a member of the ring
// has a reference to, by Message-ID.
func (r *testRing) references() map[string]int64 {
	r.t.Helper()
	ids := make(map[string]int64)
	for buffer := range r.members {
		refs, err := r.history.BufferReferencesAfter(r.t.Context(), buffer, 0, math.MaxInt64, 1000)
		must(r.t, err)
		for _, ref := range refs {
			ids[ref.MessageID] = ref.HistoryID
		}
	}
	return ids
}

// historyID returns the history ID of article i, which must still be
// referenced in the ring.
func (r *testRing) historyID(i int) int64 {
	r.t.Helper()
	id, found := r.references()[ringID(i)]
	if !found {
		r.t.Fatalf("%s is no longer referenced", ringID(i))
	}
	return id
}

func (r *testRing) expectHorizon(want int64) {
	r.t.Helper()
	if got, err := r.history.MetabufHorizon(r.t.Context(), "ring"); err != nil || got != want {
		r.t.Fatalf("ring horizon = %d, %v; want %d", got, err, want)
	}
}

// expectCleared checks that the articles from first to last are in history and
// no longer have a body reference.
func (r *testRing) expectCleared(first, last int) {
	r.t.Helper()
	references := r.references()
	for i := first; i <= last; i++ {
		if known, article := articlestest.Lookup(r.t, r.history, ringID(i)); !known || article != nil {
			r.t.Errorf("%s: known %v, article %+v; want history without a body", ringID(i), known, article)
		}
		if _, found := references[ringID(i)]; found {
			r.t.Errorf("%s reference was not cleared", ringID(i))
		}
		if _, err := r.history.Token(r.t.Context(), ringID(i)); !errors.Is(err, spool.ErrUnavailable) {
			r.t.Errorf("%s token lookup = %v; want unavailable", ringID(i), err)
		}
	}
}

// expectReferenced checks that the articles from first to last still have a
// token.
func (r *testRing) expectReferenced(first, last int) {
	r.t.Helper()
	for i := first; i <= last; i++ {
		if _, err := r.history.Token(r.t.Context(), ringID(i)); err != nil {
			r.t.Errorf("%s token lookup = %v; want a token", ringID(i), err)
		}
	}
}

// expectListed checks the write state and the retained articles of a member in
// the buffer list. The empty state means that the list does not have it.
func (r *testRing) expectListed(member, state string, retained int64) {
	r.t.Helper()
	list, err := r.manager.ListBuffers(r.t.Context())
	must(r.t, err)
	var gotState string
	var gotRetained int64
	for _, buffer := range list.Buffers {
		if buffer.Name == member {
			gotState, gotRetained = buffer.WriteState(), int64(buffer.RetainedArticles)
		}
	}
	if gotState != state || gotRetained != retained {
		r.t.Errorf("buffer list shows %s as %q with %d articles; want %q with %d", member, gotState, gotRetained, state, retained)
	}
}

// A wrap-sweep pass raises the ring horizon to the newest article that the ring
// has overwritten, as expiry does. Article 30 overwrites article 17.
func TestWrapSweepRaisesRingHorizon(t *testing.T) {
	r := newTestRing(t, ringMembers)
	r.file(0, 29)
	newest := r.historyID(17)
	r.file(30, 30)
	r.sweep()
	r.expectHorizon(newest)
}

// A retired member receives no writes, so whatever it has overwritten it
// overwrote while it was active, and that raises the ring horizon like an
// overwrite in an active member. Article 17 in large is the newest the
// ring overwrites; the newest overwritten article in a member still active
// is 16, in small. A member retired right after overwriting 17 raises the
// horizon to 17 at the next expiry or wrap-sweep pass.
func TestOverwritesInARetiredMemberRaiseRingHorizon(t *testing.T) {
	for name, clear := range map[string]func(*testRing){"expiry": (*testRing).expire, "wrap sweep": (*testRing).sweep} {
		t.Run(name, func(t *testing.T) {
			r := newTestRing(t, ringMembers)
			r.file(0, 30)
			newest := r.historyID(17)
			r.retire("large")
			r.expectHorizon(0)
			clear(r)
			r.expectCleared(17, 17)
			r.expectHorizon(newest)
		})
	}
}

// Retired members drain in filing order as the active members overwrite
// newer articles. After every sweep pass, no retired article filed before
// the ring horizon is left, and the drain does not move the horizon. A
// member marked for automatic removal goes once the drain empties it. This
// holds for one sweeper, and for a new one for each pass, which begins without the cursors of the last.
func TestWrapSweepDrainsRetiredMembersAtTheRingHorizon(t *testing.T) {
	for name, sweeps := range map[string]func(*testRing) func(){
		"one sweeper": func(r *testRing) func() {
			sweeper := r.manager.NewWrapSweeper()
			return func() {
				_, err := sweeper.Run(r.t.Context())
				must(r.t, err)
			}
		},
		"a new sweeper for each pass": func(r *testRing) func() { return r.sweep },
	} {
		t.Run(name, func(t *testing.T) {
			r := newTestRing(t, drainMembers)
			sweep := sweeps(r)
			r.file(0, 16)
			newest := []int64{r.historyID(3), r.historyID(12)}
			r.retire("two")
			r.retire("four")
			_, err := r.manager.AutoRemoveBuffer(t.Context(), []string{"four"})
			must(t, err)

			// one overwrites 0 to 3, older than anything in two or four.
			r.file(17, 20)
			newest = append(newest, r.historyID(20))
			sweep()
			r.expectHorizon(newest[0])
			r.expectCleared(0, 3)
			r.expectReferenced(4, 20)

			// three overwrites 10 to 12: two's articles are older and go,
			// four's are newer and stay.
			r.file(21, 23)
			sweep()
			r.expectHorizon(newest[1])
			r.expectCleared(4, 12)
			r.expectReferenced(13, 23)
			r.expectListed("one", "active", 4)
			r.expectListed("two", "retired, ready for removal", 0)
			r.expectListed("four", "retired, auto-remove", 4)

			// one overwrites 17 to 20, newer than four's articles: four drains
			// and is removed.
			r.file(24, 27)
			sweep()
			r.expectHorizon(newest[2])
			r.expectCleared(13, 20)
			r.expectReferenced(21, 27)
			if _, err := os.Stat(r.manager.bufferPath("four")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("drained cycbuff marked for automatic removal still exists: %v", err)
			}
			r.expectListed("four", "", 0)
		})
	}
}

// Expiry drains a retired member at the ring horizon the active members
// reach in the same run, although the retired member comes first in the
// configuration. The drain does not move the horizon.
func TestExpiryDrainsRetiredMembersAtTheRingHorizon(t *testing.T) {
	r := newTestRing(t, drainMembers)
	r.file(0, 16)
	newest := r.historyID(12)
	r.retire("two")
	r.file(17, 23) // one overwrites 0 to 3, and three 10 to 12.
	r.expire()
	r.expectHorizon(newest)
	r.expectCleared(0, 12)
	r.expectReferenced(13, 23)
	r.expectListed("two", "retired, ready for removal", 0)
}

// waitingContext calls waits when somebody begins to wait for its end.
type waitingContext struct {
	context.Context
	waits func()
}

func (c waitingContext) Done() <-chan struct{} {
	c.waits()
	return c.Context.Done()
}

// A filing that chose a member just before it was retired, and could not
// append before the retirement, gets ErrMemberRetired and leaves nothing there.
// A second try goes to the metabuf's new current member. An earlier filing holds the member's gate here,
// so the retirement waits for it, and the later one waits for the retirement.
func TestFilingThatLostTheRaceWithRetirementGoesToTheNextMember(t *testing.T) {
	r := newTestRing(t, []ringMember{{"first", 2, 0}, {"second", 4, 0}, {"third", 4, 0}})
	r.file(0, 2) // first has 0 and 1. second has 2 and is current.
	earlier, release, err := r.store(t.Context(), r.manager.Active(), 3)
	must(t, err)
	defer release()

	// The later filing reads its snapshot before the retirement.
	snapshot := r.manager.Active()
	retired := make(chan error, 1)
	go func() {
		_, err := r.manager.RetireBuffer(t.Context(), []string{"second"})
		retired <- err
	}()
	waitUntilShut(t, snapshot.Buffers["second"])

	waits := make(chan struct{})
	ctx := waitingContext{t.Context(), sync.OnceFunc(func() { close(waits) })}
	later := make(chan error, 1)
	go func() {
		token, release, err := r.store(ctx, snapshot, 4)
		if err == nil {
			err = r.record(4, token)
			release()
		}
		later <- err
	}()
	select {
	case <-waits:
	case err := <-later:
		t.Fatalf("the later filing did not wait at the shut gate: %v", err)
	}
	select {
	case err := <-retired:
		t.Fatalf("the retirement did not wait for the earlier filing: %v", err)
	default:
	}

	must(t, r.record(3, earlier))
	release()
	must(t, <-retired, <-later)
	for i, want := range map[int]string{3: "second", 4: "third"} {
		token, err := r.history.Token(t.Context(), ringID(i))
		must(t, err)
		if member := r.members[token.BufferID]; member != want {
			t.Errorf("%s filed in %q; want %s", ringID(i), member, want)
		}
	}
}

// The daemon starts this sweeper once, and it goes on until the end.
func TestWatchWrappedSweepsAgainAndAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTestRing(t, ringMembers)
		stop := r.manager.WatchWrapped(t.Context())
		defer stop()
		r.file(0, 12)
		for round, next := range [][2]int{{13, 16}, {17, 22}} {
			r.file(next[0], next[1]) // They overwrite as many of the oldest.
			time.Sleep(wrapSweepInterval)
			synctest.Wait()
			if got := len(r.references()); got != 13 {
				t.Errorf("after round %d, there are references to %d articles; want 13", round+1, got)
			}
		}
	})
}
