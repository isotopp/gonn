package articles

import (
	"slices"
	"testing"
)

// The first empty or repeated name is the one that is found when each is compared with
// all before it.
func TestEmptyOrRepeated(t *testing.T) {
	t.Parallel()
	for _, names := range [][]string{
		nil, {""}, {"a"}, {"a", "b", "c"}, {"a", "a"}, {"a", "b", "a", "b"}, {"a", "b", "b", "a"}, {"a", "", "a"}, {"a", "a", ""}, {"a", "A"},
		{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "3", "12"},
	} {
		want, bad := "", false
		for i, name := range names {
			if name == "" || slices.Contains(names[:i], name) {
				want, bad = name, true
				break
			}
		}
		if got, gotBad := emptyOrRepeated(names); got != want || gotBad != bad {
			t.Errorf("%q: %q, %v; want %q, %v", names, got, gotBad, want, bad)
		}
	}
}
