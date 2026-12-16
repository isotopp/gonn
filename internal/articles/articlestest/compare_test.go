package articlestest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestTwoSQLiteStoresGiveTheSameAnswers checks the comparison itself until
// there is a second kind of store. To repeat one seed, name it:
// -run 'TestTwoSQLiteStoresGiveTheSameAnswers/^17$'.
//
// The tests of this package run one after another, because the SQLite driver
// has one lock for the memory of the whole process: in parallel they take
// longer.
func TestTwoSQLiteStoresGiveTheSameAnswers(t *testing.T) {
	seeds := uint64(40)
	if os.Getenv("GONN_TEST_DAEMON_RACE") == "1" {
		// make test-race: each seed takes thirty times as long, and the
		// comparison uses the stores from one goroutine only.
		seeds = 3
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			dir := t.TempDir()
			want := SQLite("first", filepath.Join(dir, "first.sqlite"))
			got := SQLite("second", filepath.Join(dir, "second.sqlite"))
			if err := Compare(t.Context(), seed, want, got, Options{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
