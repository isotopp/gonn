package nntp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// One account has one search at a time, and all accounts together have
// maxSearches. A further one waits, and gives up after the wait or when its
// context ends.
func TestSearchLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := newSearchLimit()
		begin := func(account string) func() {
			t.Helper()
			end, err := limit.begin(t.Context(), account)
			if err != nil {
				t.Fatalf("%s: %v", account, err)
			}
			return end
		}
		refused := func(account string) {
			t.Helper()
			asked := time.Now()
			if _, err := limit.begin(t.Context(), account); !errors.Is(err, errTooManySearches) || time.Since(asked) != searchWait {
				t.Fatalf("%s: %v after %v", account, err, time.Since(asked))
			}
		}
		ends := []func(){begin("a")}
		refused("a")
		for _, account := range []string{"b", "c", "d"} {
			ends = append(ends, begin(account))
		}
		if len(ends) != maxSearches {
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
		if _, err := limit.begin(ctx, "f"); !errors.Is(err, context.Canceled) {
			t.Fatalf("a search without a client: %v", err)
		}
		for _, end := range ends {
			end()
		}
		if len(limit.accounts) != 0 {
			t.Fatalf("%d accounts are left", len(limit.accounts))
		}
	})
}
