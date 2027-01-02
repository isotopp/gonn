package checkgroups_test

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/checkgroups"
	"github.com/isotopp/gonn/internal/groups"
)

// FuzzParse checks that every listed group is valid, listed once and in the scope,
// that the scope is read again as it is written, and that no text of the message
// gets out of its place in the script.
func FuzzParse(f *testing.F) {
	f.Add("checkgroups", []byte("comp.a\tx\r\ncomp.b\ty (Moderated)\r\n"), "A <a@example.org>")
	f.Add("checkgroups de !de.alt #7", []byte("de.a\tx'$(id)\r\nEOF\r\nde.b\t#x\r\n"), "x\r\nrm -rf")
	f.Add("checkgroups #0", []byte("a\r\n"), "")
	f.Fuzz(func(t *testing.T, control string, body []byte, sender string) {
		message, err := checkgroups.Parse(control, body, checkgroups.Limits{})
		if err != nil {
			return
		}
		again, err := checkgroups.ParseScope(message.Scope.String())
		if err != nil || again.String() != message.Scope.String() {
			t.Fatalf("scope %q is read as %q, %v", message.Scope, again, err)
		}
		for i, group := range message.Groups {
			if !groups.ValidName(group.Name) || !message.Scope.Contains(group.Name) || groups.CheckDescription(group.Description) != nil ||
				i > 0 && message.Groups[i-1].Name >= group.Name {
				t.Errorf("group %d: %+v", i, group)
			}
		}
		if strings.Trim(message.Serial, "0123456789") != "" {
			t.Errorf("serial %q", message.Serial)
		}
		script := checkgroups.Script(checkgroups.ScriptInput{Site: "/s", Binary: "/g", MessageID: "<a@b.c>", Scope: message.Scope,
			Serial: message.Serial, Sender: sender, Comparison: checkgroups.Compare(groups.Catalogue{}, message.Scope, message.Groups)})
		head, rest, found := strings.Cut(script, "<<'EOF'\n\"$GONN\"")
		if !found {
			head, rest, found = strings.Cut(script, "\"$GONN\" group apply --site \"$SITE\" <<'EOF'\n")
		}
		if !found {
			t.Fatalf("no group apply in %q", script)
		}
		for i, line := range strings.Split(strings.TrimSuffix(head, "\n"), "\n") {
			if line != "" && line[0] != '#' && i > 2 {
				t.Errorf("line %d of the head is %q", i, line)
			}
		}
		lines := strings.Split(rest, "\n")
		end := slices.Index(lines, "EOF")
		if end < 0 || len(lines) != end+3 {
			t.Fatalf("the here-document ends at %d of %d lines: %q", end, len(lines), rest)
		}
		for _, line := range lines[:end] {
			if !strings.HasPrefix(line, "add ") || strings.ContainsAny(line, "\r\x00\x1b") {
				t.Errorf("change %q", line)
			}
		}
	})
}

// containsPlainly says what Scope.Contains must say, by looking at every hierarchy of
// the scope.
func containsPlainly(scope, name string) bool {
	included, excluded := false, false
	for _, token := range strings.Fields(scope) {
		hierarchy, exclusion := strings.CutPrefix(token, "!")
		if name == hierarchy || strings.HasPrefix(name, hierarchy+".") {
			included, excluded = included || !exclusion, excluded || exclusion
		}
	}
	return included && !excluded
}

// FuzzScope compares the scope with one that looks at every hierarchy.
func FuzzScope(f *testing.F) {
	f.Add("de !de.alt", "de.alt.test", "de.*,!de.alt.*")
	f.Add("a a.b a-b a.b.c a", "a.b.d", "a.*,!a.b.*,a.b.c.*")
	f.Add("a+b a-b a !a.b.c !a.b", "a-b.c", "*,!a-b.c")
	f.Add("!a a", "a", "*")
	f.Fuzz(func(t *testing.T, text, name, patterns string) {
		scope, err := checkgroups.ParseScope(text)
		if err != nil {
			return
		}
		compareScope(t, scope, text, name)
		policy, err := groups.Compile(patterns)
		if err != nil {
			return
		}
		compareSelection(t, scope, text, policy, patterns)
	})
}

func compareScope(t *testing.T, scope checkgroups.Scope, text, name string) {
	t.Helper()
	if got, want := scope.Contains(name), containsPlainly(text, name); got != want {
		t.Errorf("scope %q contains %q: %v, want %v", text, name, got, want)
	}
}

func compareSelection(t *testing.T, scope checkgroups.Scope, text string, policy groups.Policy, patterns string) {
	t.Helper()
	want := true
	for _, token := range strings.Fields(text) {
		if !strings.HasPrefix(token, "!") {
			want = want && policy.SelectsBelow(token, func(name string) bool { return !containsPlainly(text, name) })
		}
	}
	if got := scope.SelectedBy(policy); got != want {
		t.Errorf("scope %q selected by %q: %v, want %v", text, patterns, got, want)
	}
}

// Every scope of up to six of these hierarchies, nested, repeated and excluded, is the
// same as one that looks at each of them. "-" and "+" come before the dot in ASCII.
func TestScopeOfManyKinds(t *testing.T) {
	t.Parallel()
	var names []string
	parts := []string{"a", "a-", "a+b", "ab", "b"}
	for _, first := range parts {
		names = append(names, first)
		for _, second := range parts {
			names = append(names, first+"."+second, first+"."+second+".a")
		}
	}
	random := rand.New(rand.NewPCG(1, 2))
	pick := func(most int, exclusion, separator, end string) string {
		var tokens []string
		for range 1 + random.IntN(most) {
			token := names[random.IntN(len(names))] + end
			if random.IntN(3) == 0 {
				token = exclusion + token
			}
			tokens = append(tokens, token)
		}
		return strings.Join(tokens, separator)
	}
	for range 3000 {
		text := pick(6, "!", " ", "")
		scope, err := checkgroups.ParseScope(text)
		if err != nil {
			continue // It has only exclusions.
		}
		for _, name := range names {
			compareScope(t, scope, text, name)
		}
		patterns := pick(4, "!", ",", ".*") + "," + pick(2, "!", ",", "")
		policy, err := groups.Compile(patterns)
		if err != nil {
			t.Fatal(err)
		}
		compareSelection(t, scope, text, policy, patterns)
	}
}
