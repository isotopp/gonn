package searchlimit

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// One account has one search at a time, and all accounts together have
// MaxSearches on an interface. A further one waits, and gives up after the wait or when its
// context ends.
func TestSearchLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := New()
		begin := func(account string) func() {
			t.Helper()
			search, err := limit.Begin(t.Context(), XPAT, account)
			if err != nil {
				t.Fatalf("%s: %v", account, err)
			}
			return search.End
		}
		refused := func(account string) {
			t.Helper()
			asked := time.Now()
			if _, err := limit.Begin(t.Context(), XPAT, account); !errors.Is(err, ErrTooMany) || time.Since(asked) != Wait {
				t.Fatalf("%s: %v after %v", account, err, time.Since(asked))
			}
		}
		ends := []func(){begin("a")}
		refused("a")
		for _, account := range []string{"b", "c", "d"} {
			ends = append(ends, begin(account))
		}
		if len(ends) != MaxSearches {
			t.Fatalf("the test expects a limit of %d searches", len(ends))
		}
		refused("e")

		// The one that waits goes on when another ends.
		began := make(chan func())
		go func() { began <- begin("e") }()
		synctest.Wait()
		ends[1]()
		ends[1] = <-began

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := limit.Begin(ctx, XPAT, "f"); !errors.Is(err, context.Canceled) {
			t.Fatalf("a search without a client: %v", err)
		}
		for _, end := range ends {
			end()
		}
		if limit.Searches() != 0 || len(limit.accounts) != 0 {
			t.Fatalf("%d accounts are left", len(limit.accounts))
		}
	})
}

// XPAT and the web cannot take the places of each other, but an account has one
// search over both.
func TestInterfacesHaveTheirOwnPlaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := New()
		for from := range interfaces {
			for i := range cap(limit.running[from]) {
				if _, err := limit.Begin(t.Context(), from, fmt.Sprint(from, i)); err != nil {
					t.Fatalf("search %d of interface %d: %v", i, from, err)
				}
			}
		}
		limit = New()
		if _, err := limit.Begin(t.Context(), XPAT, "a"); err != nil {
			t.Fatal(err)
		}
		if _, err := limit.Begin(t.Context(), Web, "a"); !errors.Is(err, ErrTooMany) {
			t.Errorf("a second search of an account: %v", err)
		}
	})
}

// A search that yields lets others of its account run, and takes turns with them.
func TestSearchYields(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := New()
		first, err := limit.Begin(t.Context(), Ranges, "a")
		if err != nil {
			t.Fatal(err)
		}
		first.Yield()
		first.Yield()
		second, err := limit.Begin(t.Context(), XPAT, "a")
		if err != nil {
			t.Fatalf("another search of the account: %v", err)
		}
		resumed := make(chan error, 1)
		go func() { resumed <- first.Resume(t.Context()) }()
		synctest.Wait()
		if len(resumed) != 0 {
			t.Error("the first goes on beside the second")
		}
		second.End()
		if err := <-resumed; err != nil {
			t.Fatal(err)
		}
		if _, err := limit.Begin(t.Context(), Web, "a"); !errors.Is(err, ErrTooMany) {
			t.Errorf("another search beside the first: %v", err)
		}
		first.Yield() // It ends without a turn.
		first.End()
		if limit.Searches() != 0 || len(limit.running[Ranges]) != 0 {
			t.Error("something is left")
		}
	})
}

// Fewer long ranges than searches run at once.
func TestLongRangesHaveFewerPlaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := New()
		for i := range MaxRanges {
			if _, err := limit.Begin(t.Context(), Ranges, fmt.Sprint(i)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := limit.Begin(t.Context(), Ranges, "further"); !errors.Is(err, ErrTooMany) {
			t.Errorf("one more: %v", err)
		}
	})
}

// A search that waits for its client leaves its place to other accounts.
func TestSearchPauses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := New()
		begin := func(account string) *Search {
			t.Helper()
			search, err := limit.Begin(t.Context(), XPAT, account)
			if err != nil {
				t.Fatalf("%s: %v", account, err)
			}
			return search
		}
		var searches []*Search
		for i := range MaxSearches {
			searches = append(searches, begin(fmt.Sprint(i)))
		}
		slow := searches[0]
		slow.Pause()
		searches = append(searches, begin("another"))
		if _, err := limit.Begin(t.Context(), XPAT, "0"); !errors.Is(err, ErrTooMany) {
			t.Errorf("the account of a paused search: %v", err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if err := slow.Resume(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("without a place: %v", err)
		}
		searches[1].End()
		if err := slow.Resume(t.Context()); err != nil {
			t.Error(err)
		}
		searches[2].Pause() // It ends without a place.
		for i, search := range searches {
			if i != 1 {
				search.End()
			}
		}
		if left := len(limit.running[XPAT]); left != 0 || limit.Searches() != 0 {
			t.Errorf("%d places and %d searches are left", left, limit.Searches())
		}
	})
}
