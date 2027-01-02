package groups_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

func TestMatching(t *testing.T) {
	t.Parallel()
	catalogue := carry(t, "comp.b", "comp.a", "comp.lang.go", "sci.math")
	for _, test := range []struct {
		expression string
		limit      int
		names      []string
		count      int
	}{
		{"", 9, []string{}, 0},
		{"alt.*", 9, []string{}, 0},
		{"*", 2, []string{"comp.a", "comp.b"}, 4},
		{"comp.*, !comp.lang.*", 2, []string{"comp.a", "comp.b"}, 2},
		{"!comp.b,*", 9, []string{"comp.a", "comp.lang.go", "sci.math"}, 3},
	} {
		names, count := catalogue.Matching(compile(t, test.expression).Match, test.limit)
		if !reflect.DeepEqual(names, test.names) || count != test.count {
			t.Errorf("%q: %v and %d; want %v and %d", test.expression, names, count, test.names, test.count)
		}
	}
}

func carry(tb testing.TB, names ...string) groups.Catalogue {
	tb.Helper()
	entries := make([]groups.Group, len(names))
	for i, name := range names {
		entries[i].Name = name
	}
	catalogue, err := groups.NewCatalogue(entries)
	if err != nil {
		tb.Fatal(err)
	}
	return catalogue
}

// The web admin interface asks this while somebody types.
func BenchmarkMatching(b *testing.B) {
	names, exclusions := make([]string, 50_000), make([]string, 10_000)
	for i := range names {
		names[i] = fmt.Sprintf("h%d.part%d.group%d", i%200, i%1000, i)
	}
	for i := range exclusions {
		exclusions[i] = fmt.Sprintf("!h%d.other%d", i%200, i)
	}
	catalogue := carry(b, names...)
	for _, test := range []struct{ name, expression string }{
		{"all", "*"},
		{"few", "h1.*,h2.*,!h1.part1.*"},
		{"1000 exclusions", "*," + strings.Join(exclusions[:1000], ",")},
		{"10000 exclusions", "*," + strings.Join(exclusions, ",")},
	} {
		b.Run(test.name, func(b *testing.B) {
			for b.Loop() {
				policy, err := groups.Compile(test.expression)
				if err != nil {
					b.Fatal(err)
				}
				catalogue.Matching(policy.Match, 50)
			}
		})
	}
}
