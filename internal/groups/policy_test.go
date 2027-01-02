package groups_test

import (
	"fmt"
	"math/rand/v2"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/groups"
)

func TestSubscriptionPolicy(t *testing.T) {
	tests := []struct {
		name, expression string
		crosspost        []string
		want             bool
	}{
		{"empty defaults to none", "", []string{"comp.test"}, false},
		{"crosspost matches another comp group", "comp.*,kiel.*,!comp.test", []string{"comp.test", "comp.lang.go"}, true},
		{"crosspost matches a kiel group", "comp.*,kiel.*,!comp.test", []string{"kiel.example", "comp.test"}, true},
		{"excluded group alone", "comp.*,kiel.*,!comp.test", []string{"comp.test"}, false},
		{"component prefix boundaries", "comp.*", []string{"comp", "compaq.test"}, false},
		{"specific inclusion restores Ruby", "comp.*,!comp.lang.*,comp.lang.ruby", []string{"comp.lang.ruby"}, true},
		{"other language groups remain excluded", "comp.*,!comp.lang.*,comp.lang.ruby", []string{"comp.lang.go"}, false},
		{"equal denial wins in forward order", "comp.*,!comp.*", []string{"comp.lang.go"}, false},
		{"equal denial wins in reverse order", "!comp.*,comp.*", []string{"comp.lang.go"}, false},
		{"local admin matches like other groups", "*,!local.*,local.admin", []string{"local.admin"}, true},
		{"other local groups remain excluded", "*,!local.*,local.admin", []string{"local.misc"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := compile(t, tt.expression)
			if got := policy.MatchAny(tt.crosspost); got != tt.want {
				t.Fatalf("policy %q for groups %v = %t, want %t", tt.expression, tt.crosspost, got, tt.want)
			}
		})
	}
}

func TestFirstMatchingStorageRule(t *testing.T) {
	rules := []groups.StorageRule{
		{Groups: compile(t, "kiel.*"), Destination: "kiel"},
		{Groups: compile(t, "comp.lang.go"), Destination: "go"},
		{Groups: compile(t, "*"), Destination: "default"},
	}
	if got, ok := groups.SelectStorageDestination(rules, []string{"comp.lang.go", "kiel.example"}); !ok || got != "kiel" {
		t.Fatalf("expected first matching storage rule for the whole crosspost, got %q, %t", got, ok)
	}
	if got, ok := groups.SelectStorageDestination(rules, []string{"local.admin"}); !ok || got != "default" {
		t.Fatalf("expected explicit catch-all for local.admin, got %q, %t", got, ok)
	}
}

// Wildmat gives a wildmat that selects the same groups although the last
// matching term counts in a wildmat (RFC 3977 section 4.2), and that does not
// start with "!" (section 4.1).
func TestPolicyWildmat(t *testing.T) {
	names := []string{"comp", "comp.test", "comp.lang", "comp.lang.go", "comp.lang.go.x", "sci.math"}
	for _, test := range []struct{ expression, want string }{
		{"", ""},
		{"*", "*"},
		{"comp.lang.go", "comp.lang.go"},
		{"sci.*, comp", "sci.*,comp"},
		{"*,!comp.*", "*,!comp.*"},
		{"!comp.*,comp.lang.*", "comp.lang.*"},
		{"comp.lang.*,!comp.*,*", "*,!comp.*,comp.lang.*"},
		{"!comp.*,comp.*", "comp.*,!comp.*"},
		{"!comp.*", ""},
		{"!comp.lang.go,comp,comp.lang.*,!sci.*", "comp,!sci.*,comp.lang.*,!comp.lang.go"},
	} {
		policy := compile(t, test.expression)
		got := policy.Wildmat()
		if got != test.want {
			t.Errorf("wildmat of %q = %q, want %q", test.expression, got, test.want)
		}
		for _, name := range names {
			if selected := wildmatMatch(got, name); selected != policy.Match(name) {
				t.Errorf("wildmat %q of %q selects %s: %v, want %v", got, test.expression, name, selected, !selected)
			}
		}
	}
}

// Policies of any patterns select what their wildmats select.
func TestPolicySelectsAsItsWildmat(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	name := func() string {
		parts := make([]string, 1+random.IntN(4))
		for i := range parts {
			parts[i] = string("abc"[random.IntN(3)])
		}
		return strings.Join(parts, ".")
	}
	for range 50_000 {
		patterns := make([]string, 1+random.IntN(6))
		for i := range patterns {
			switch random.IntN(9) {
			case 0:
				patterns[i] = "*"
			case 1, 2, 3, 4:
				patterns[i] = name() + ".*"
			default:
				patterns[i] = name()
			}
			if random.IntN(3) == 0 {
				patterns[i] = "!" + patterns[i]
			}
		}
		policy := compile(t, strings.Join(patterns, ","))
		wildmat := policy.Wildmat()
		for range 4 {
			if group := name(); policy.Match(group) != wildmatMatch(wildmat, group) {
				t.Fatalf("policy %v selects %s: %v; its wildmat %q says otherwise", patterns, group, policy.Match(group), wildmat)
			}
		}
	}
}

// A peer may ask for as many patterns as fit into 64 KiB, and an article may name
// as many groups as fit into its header. Both together must not hold up a feed.
func TestManyPatternsAndManyGroupsMatchQuickly(t *testing.T) {
	const limit = 100 * time.Millisecond // Each name against each pattern takes more than half a second.
	var names []string
	for i := range 25_000 {
		names = append(names, fmt.Sprintf("%x", i))
	}
	for _, pattern := range []string{"a", "l.*", "!*"} {
		policy := compile(t, strings.TrimSuffix(strings.Repeat(pattern+",", (64<<10)/(len(pattern)+1)), ","))
		var took time.Duration
		for range 3 { // Another program can make one try slow.
			start := time.Now()
			policy.MatchAny(names[11:]) // Without the group a.
			if took = time.Since(start); took < limit {
				break
			}
		}
		if took >= limit {
			t.Errorf("%d groups against 64 KiB of %q took %v, want less than %v", len(names), pattern, took, limit)
		}
	}
}

// wildmatMatch matches as RFC 3977 section 4.2 says: the last matching term
// decides.
func wildmatMatch(wildmat, name string) bool {
	selected := false
	for term := range strings.SplitSeq(wildmat, ",") {
		term, exclude := strings.CutPrefix(term, "!")
		if matched, _ := path.Match(term, name); matched {
			selected = !exclude
		}
	}
	return selected
}

func compile(t *testing.T, expression string) groups.Policy {
	t.Helper()
	policy, err := groups.Compile(expression)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}
