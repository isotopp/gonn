package junklist_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/junklist"
)

func parse(t testing.TB, text string) junklist.List {
	t.Helper()
	list, err := junklist.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestMatch(t *testing.T) {
	list := parse(t, "# no binaries\r\nalt.binaries.*\n\n  alt.example \n!alt.binaries.good.*\nalt.binaries.good.bad\n")
	for name, want := range map[string]bool{
		"alt.binaries.x": true, "alt.binaries.x.y.z": true, "alt.binaries": false, "alt.binariesx.y": false,
		"alt.example": true, "alt.example.x": false, "alt.Example": false,
		"alt.binaries.good.x": false, "alt.binaries.good": true, "alt.binaries.good.bad": true, "alt": false,
	} {
		if got := list.Match(name); got != want {
			t.Errorf("%s: %v; want %v", name, got, want)
		}
	}
	if (junklist.List{}).Match("alt.x") {
		t.Error("an empty list matches")
	}
}

// random returns a list of patterns that all differ, and names that some match.
func random(r *rand.Rand) (patterns, names []string) {
	name := func() string {
		parts := make([]string, 1+r.IntN(4))
		for i := range parts {
			parts[i] = string(rune('a' + r.IntN(2)))
		}
		return strings.Join(parts, ".")
	}
	seen := map[string]bool{}
	for range r.IntN(8) {
		pattern := name()
		switch r.IntN(5) {
		case 0:
			pattern = "*"
		case 1, 2:
			pattern += ".*"
		}
		if seen[pattern] {
			continue
		}
		seen[pattern] = true
		if r.IntN(3) == 0 {
			pattern = "!" + pattern
		}
		patterns = append(patterns, pattern)
	}
	for range 30 {
		names = append(names, name())
	}
	return patterns, names
}

// The list means the same as any other list of group patterns.
func TestMatchIsThatOfAPolicy(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	for range 3000 {
		patterns, names := random(r)
		list := parse(t, strings.Join(patterns, "\n"))
		policy, err := groups.Compile(strings.Join(patterns, ","))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if got, want := list.Match(name), policy.Match(name); got != want {
				t.Fatalf("%q, %s: %v; a policy says %v", patterns, name, got, want)
			}
		}
	}
}

// inn matches as INN does in newsfeeds: the last pattern that matches counts.
func inn(subscription, group string) bool {
	selected := false
	for term := range strings.SplitSeq(subscription, ",") {
		name, excluded := strings.CutPrefix(term, "!")
		if prefix, ok := strings.CutSuffix(name, "*"); name == group || ok && strings.HasPrefix(group, prefix) {
			selected = !excluded
		}
	}
	return selected
}

// excludes reports whether an exclusion in the subscription matches the group.
func excludes(subscription, group string) bool {
	for term := range strings.SplitSeq(subscription, ",") {
		if name, excluded := strings.CutPrefix(term, "!"); excluded && inn(name, group) {
			return true
		}
	}
	return false
}

// At the end of a subscription to everything, the exclusions leave just what is
// carried or not on the list, for a gonn and for an INN.
func TestSubscription(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 2))
	for range 3000 {
		patterns, names := random(r)
		list := parse(t, strings.Join(patterns, "\n"))
		slices.Sort(names)
		names = slices.Compact(names)
		carried := names[:r.IntN(4)]
		// "*" in the list itself stands for the one of the peer.
		subscription := strings.TrimSuffix("*,"+list.Subscription(carried), ",")
		policy, err := groups.Compile(subscription)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			want := slices.Contains(carried, name) || !list.Match(name)
			if got := inn(subscription, name); got != want {
				t.Fatalf("%q, carried %q: INN sends %s: %v; want %v", subscription, carried, name, got, want)
			}
			if got := policy.Match(name); got != want {
				t.Fatalf("%q, carried %q: gonn sends %s: %v; want %v", subscription, carried, name, got, want)
			}
			// The line gives back what it excludes, and asks for nothing else.
			if line := list.Subscription(carried); inn(line, name) && !excludes(line, name) {
				t.Fatalf("%q, carried %q: the line asks for %s", line, carried, name)
			}
		}
	}
	list := parse(t, "alt.example\nalt.binaries.*\nsci.odd\n!alt.binaries.good\n!misc.fine\n")
	if got, want := list.Subscription([]string{"alt.binaries.test", "comp.misc", "sci.odd"}),
		"!alt.binaries.*,!alt.example,alt.binaries.good,alt.binaries.test"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := (junklist.List{}).Subscription([]string{"alt.a"}); got != "" {
		t.Errorf("an empty list gives %q", got)
	}
}

func TestDamagedLists(t *testing.T) {
	var many strings.Builder
	for i := range junklist.MaxPatterns + 1 {
		fmt.Fprintf(&many, "alt.g%d\n", i)
	}
	for text, want := range map[string]string{
		"alt.a\nalt..b\n":                   `line 2 of the junk list: invalid group pattern "alt..b"`,
		"alt.*.b":                           "line 1 of the junk list",
		"alt.a,alt.b":                       "want one pattern",
		"alt.a # why":                       "invalid group pattern",
		"alt.a\n!alt.a\n":                   "line 2 of the junk list: !alt.a contradicts alt.a",
		"alt.\x01":                          "control character",
		"alt." + strings.Repeat("x", 494):   "more than 497 bytes",
		many.String():                       "line 10001 of the junk list: the list has more than 10000 patterns",
		strings.Repeat("#", 1<<20) + "\n\n": "more than 1048576",
	} {
		if _, err := junklist.Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.30q: %v; want %q", text, err, want)
		}
	}
}

func TestAddAndRemoveKeepTheComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, junklist.File)
	if list, err := junklist.Load(dir); err != nil || len(list.Patterns()) != 0 {
		t.Fatalf("without a file: %v, %v", list, err)
	}
	if err := os.WriteFile(path, []byte("# spam\nalt.a\nalt.b"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := junklist.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	next, added, err := list.Add([]string{"alt.b", "alt.c.*", "alt.c.*"})
	if err != nil || !slices.Equal(added, []string{"alt.c.*"}) {
		t.Fatalf("added %q, %v", added, err)
	}
	if !next.Match("alt.c.x") || list.Match("alt.c.x") {
		t.Error("Add changed the old list, or not the new one")
	}
	if next, err = next.Remove([]string{"alt.a"}); err != nil {
		t.Fatal(err)
	}
	if err := next.Save(dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "# spam\nalt.b\nalt.c.*\n" {
		t.Errorf("file %q, %v", data, err)
	}
	// All or none.
	if _, _, err := next.Add([]string{"alt.d", "alt..e"}); err == nil {
		t.Error("an invalid pattern was added")
	}
	if _, _, err := next.Add([]string{"!alt.b"}); err == nil || !strings.Contains(err.Error(), "contradicts") {
		t.Errorf("a contradiction: %v", err)
	}
	for pattern, want := range map[string]string{
		"alt.x":   "alt.x is not on the junk list",
		"alt.c.d": "alt.c.* covers it, and !alt.c.d would be an exception",
	} {
		if same, err := next.Remove([]string{"alt.b", pattern}); err == nil || !strings.Contains(err.Error(), want) || !same.SameText(next) {
			t.Errorf("remove %s: %v; want %q", pattern, err, want)
		}
	}
	// A new file says what it is.
	fresh, _, err := junklist.List{}.Add([]string{"alt.a"})
	if err != nil || fresh.Save(dir) != nil {
		t.Fatal(err)
	}
	if again, err := junklist.Load(dir); err != nil || !again.SameText(fresh) || !slices.Equal(again.Patterns(), []string{"alt.a"}) {
		t.Errorf("a new file: %v, %v", again, err)
	}
}

// BenchmarkMatch asks a full list for a name that no pattern matches.
func BenchmarkMatch(b *testing.B) {
	for _, size := range []int{10, junklist.MaxPatterns} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			var text strings.Builder
			for i := range size {
				fmt.Fprintf(&text, "alt.h%d.x%d.*\n", i%100, i)
			}
			list := parse(b, text.String())
			b.ReportAllocs()
			for b.Loop() {
				list.Match("alt.h7.somewhere.else")
			}
		})
	}
}
