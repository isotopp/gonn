package tests

import (
	"strings"
	"testing"
	"time"
)

// expectReferenced checks that the fixture articles still have a token.
func (f *ringFixture) expectReferenced(first, last int) {
	f.t.Helper()
	db := f.openArticles()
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
	db := f.openArticles()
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

// A metabuf whose rules were redirected and whose members are all retired
// has no ring that moves any more, and its horizon is zero: its articles
// expire at the posting cutoff, and each member is ready for removal once
// they are gone.
func TestRetiredLastMemberExpiresAtThePostingCutoff(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	control := func(args ...string) string { return controlTestCommand(t, f.binary, f.site, true, args...) }
	control("config", "set", "articles.history-window", "2400h")
	f.date = time.Now().UTC().Add(-91 * 24 * time.Hour).Truncate(time.Second)
	f.file(0, 5) // small holds 0 to 3, large 4 and 5.

	control("storage", "rule", "set", "default", "--groups", "*", "--to", "default")
	control("storage", "sync")
	for _, member := range []string{"small", "large", "medium"} {
		control("storage", "buffer", "retire", member)
	}
	control("storage", "expire")
	f.expectHorizon(0)
	f.expectReferenced(0, 5)
	f.expectListed("small", "retired\t4")
	f.expectListed("large", "retired\t2")
	f.expectListed("medium", "retired, ready for removal\t0")

	control("config", "set", "articles.history-window", "2160h")
	control("storage", "expire")
	f.expectGone(0, 5)
	for _, member := range []string{"small", "large", "medium"} {
		f.expectListed(member, "retired, ready for removal\t0")
	}
}
