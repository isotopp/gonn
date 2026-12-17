package articlestest

import (
	"fmt"
	"testing"
)

// TestTwoModelsGiveTheSameAnswers checks that the comparison finds no
// difference where there is none, also when it allows none. The store itself
// is compared in package articles.
func TestTwoModelsGiveTheSameAnswers(t *testing.T) {
	for seed := range uint64(3) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			if err := Compare(t.Context(), seed, Model(), Model(), Options{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
