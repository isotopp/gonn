package articlestest

import (
	"fmt"
	"path/filepath"
	"testing"
)

// TestTwoSQLiteStoresGiveTheSameAnswers checks that the comparison finds no
// difference where there is none, also when it allows none. The other seeds
// run in package articles, against the new store. To repeat one seed, name
// it: -run 'TestTwoSQLiteStoresGiveTheSameAnswers/^2$'.
//
// The tests of this package run one after another, because the SQLite driver
// has one lock for the memory of the whole process: in parallel they take
// longer.
func TestTwoSQLiteStoresGiveTheSameAnswers(t *testing.T) {
	for seed := range uint64(3) {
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
