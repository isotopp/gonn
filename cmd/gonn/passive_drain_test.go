package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// drainMembers is a ring of four members. Its first round files articles
// 0 to 3 in one, 4 to 9 in two, 10 to 12 in three, and 13 to 16 in four.
var drainMembers = []ringMember{{"one", 4, 2}, {"two", 6, 3}, {"three", 3, 0}, {"four", 4, 2}}

// sweep stops the daemon, runs one wrap-sweep pass in process, and starts
// the daemon again.
func (f *ringFixture) sweep() {
	f.t.Helper()
	f.stop()
	server := retryTestServer(f.t, f.site, nil)
	sweeper := &wrapSweeper{server: server, cursors: make(map[[16]byte]wrapCursor)}
	if _, err := sweeper.pass(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	_ = server.queues.close()
	_ = server.admission.history.Close()
	_ = server.storage.close()
	f.start()
}

// historyIDs records the history IDs of fixture articles first to last.
func (f *ringFixture) historyIDs(ids map[int]int64, first, last int) {
	f.t.Helper()
	for i := first; i <= last; i++ {
		ids[i] = f.historyID(i)
	}
}

// expectReferenced checks that the fixture articles still have a token.
func (f *ringFixture) expectReferenced(first, last int) {
	f.t.Helper()
	db := f.openMetadata()
	defer db.Close()
	for i := first; i <= last; i++ {
		if _, err := db.Token(f.t.Context(), ringID(i)); err != nil {
			f.t.Errorf("%s token lookup = %v; want a token", ringID(i), err)
		}
	}
}

// expectGone checks that the fixture articles can no longer be retrieved:
// their reference is cleared, and expiry may have pruned their history.
func (f *ringFixture) expectGone(first, last int) {
	f.t.Helper()
	db := f.openMetadata()
	defer db.Close()
	for i := first; i <= last; i++ {
		if token, err := db.Token(f.t.Context(), ringID(i)); err == nil {
			f.t.Errorf("%s is still retrievable at %+v", ringID(i), token)
		}
	}
}

func span(first, last int) []int {
	var list []int
	for i := first; i <= last; i++ {
		list = append(list, i)
	}
	return list
}

// listStates returns each member's write state and retained article count
// from buffer list, as "state\tcount".
func (f *ringFixture) listStates() map[string]string {
	f.t.Helper()
	out := controlTestCommand(f.t, f.binary, f.site, true, "storage", "buffer", "list")
	states := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(out), "\n")[1:] {
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			f.t.Fatalf("buffer list line %q", line)
		}
		states[fields[1]] = fields[3] + "\t" + fields[4]
	}
	return states
}

func (f *ringFixture) expectListed(member, want string) {
	f.t.Helper()
	if got := f.listStates()[member]; got != want {
		f.t.Errorf("buffer list shows %s as %q; want %q", member, got, want)
	}
}

// Retired members drain in filing order as the active members overwrite
// newer articles. After every sweep pass, no retired article filed before
// the ring horizon is left, and the drain does not move the horizon. A
// member marked for automatic removal goes once the drain empties it.
func TestWrapSweepDrainsRetiredMembersAtTheRingHorizon(t *testing.T) {
	f := newRingFixtureOf(t, drainMembers, "ring fixture\r\n")
	control := func(args ...string) string { return controlTestCommand(t, f.binary, f.site, true, args...) }
	ids := make(map[int]int64)
	f.file(0, 16)
	f.historyIDs(ids, 0, 16)
	control("storage", "buffer", "retire", "two")
	control("storage", "buffer", "retire", "four")
	control("storage", "buffer", "remove", "--automatic", "four")

	// one overwrites 0 to 3, older than anything in two or four.
	f.file(17, 20)
	f.historyIDs(ids, 17, 20)
	f.sweep()
	f.expectHorizon(ids[3])
	f.expectCleared(span(0, 3)...)
	f.expectReferenced(4, 20)

	// three overwrites 10 to 12: two's articles are older and go, four's
	// are newer and stay.
	f.file(21, 23)
	f.sweep()
	f.expectHorizon(ids[12])
	f.expectCleared(span(4, 12)...)
	f.expectReferenced(13, 23)
	f.expectListed("one", "active\t4")
	f.expectListed("two", "retired, ready for removal\t0")
	f.expectListed("four", "retired, auto-remove\t4")

	// one overwrites 17 to 20, newer than four's articles: four drains and
	// is removed.
	f.file(24, 27)
	f.sweep()
	f.expectHorizon(ids[20])
	f.expectCleared(span(13, 20)...)
	f.expectReferenced(21, 27)
	if _, err := os.Stat(filepath.Join(f.site, "storage", "four.cycbuff")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("drained cycbuff marked for automatic removal still exists: %v", err)
	}
	if _, listed := f.listStates()["four"]; listed {
		t.Fatal("removed cycbuff four is still listed")
	}
}

// Expiry drains a retired member at the ring horizon the active members
// reach in the same run, although the retired member comes first in the
// configuration. The drain does not move the horizon.
func TestExpiryDrainsRetiredMembersAtTheRingHorizon(t *testing.T) {
	f := newRingFixtureOf(t, drainMembers, "ring fixture\r\n")
	ids := make(map[int]int64)
	f.file(0, 16)
	f.historyIDs(ids, 0, 16)
	controlTestCommand(t, f.binary, f.site, true, "storage", "buffer", "retire", "two")
	f.file(17, 20)
	// The daemon sweeps every ten seconds. A restart puts the next pass far
	// enough away for expiry to do the work.
	f.stop()
	f.start()
	f.file(21, 23) // three overwrites 10 to 12.
	controlTestCommand(t, f.binary, f.site, true, "operator", "expire")
	f.expectHorizon(ids[12])
	f.expectCleared(span(0, 12)...)
	f.expectReferenced(13, 23)
	f.expectListed("two", "retired, ready for removal\t0")
}

// A metabuf whose rules were redirected and whose members are all retired
// has no ring that moves any more, and its horizon is zero: its articles
// expire at the posting cutoff, and each member is ready for removal once
// they are gone.
func TestRetiredLastMemberExpiresAtThePostingCutoff(t *testing.T) {
	f := newRingFixture(t)
	control := func(args ...string) string { return controlTestCommand(t, f.binary, f.site, true, args...) }
	control("operator", "config", "set", "articles.history-window", "2400h")
	f.date = time.Now().UTC().Add(-91 * 24 * time.Hour).Truncate(time.Second)
	f.file(0, 5) // small holds 0 to 3, large 4 and 5.

	control("storage", "rule", "set", "default", "--groups", "*", "--to", "default")
	control("storage", "sync")
	for _, member := range []string{"small", "large", "medium"} {
		control("storage", "buffer", "retire", member)
	}
	control("operator", "expire")
	f.expectHorizon(0)
	f.expectReferenced(0, 5)
	f.expectListed("small", "retired\t4")
	f.expectListed("large", "retired\t2")
	f.expectListed("medium", "retired, ready for removal\t0")

	control("operator", "config", "set", "articles.history-window", "2160h")
	control("operator", "expire")
	f.expectGone(0, 5)
	for _, member := range []string{"small", "large", "medium"} {
		f.expectListed(member, "retired, ready for removal\t0")
	}
}
