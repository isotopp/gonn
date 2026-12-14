package article_test

import (
	"slices"
	"strings"
	"testing"

	"gonn/internal/article"
)

func parseWithPath(t *testing.T, path string) article.Parsed {
	t.Helper()
	raw := strings.Replace(string(transitHeaders("")), "source.example!not-for-mail", path, 1)
	parsed, err := article.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse with Path %q: %v", path, err)
	}
	return parsed
}

// TestPathIdentitiesForTheLoopCheck checks which Path entries count as
// Path identities when gonn decides whether a peer has seen an article: not
// the tail entry, not a diagnostic, and none after a POSTED diagnostic
// (RFC 5537 sections 3.2 and 3.6).
func TestPathIdentitiesForTheLoopCheck(t *testing.T) {
	for _, test := range []struct {
		name, path string
		want       []string
	}{
		{"tail only", "not-for-mail", nil},
		{"tail does not count", "a.example!b-host", []string{"a.example"}},
		{"matched and other diagnostics", "a.example!!b.example!.MISMATCH.c.example!d.example!x", []string{"a.example", "b.example", "d.example"}},
		{"POSTED", "relay.example!inject.example!.POSTED!pre.example!not-for-mail", []string{"relay.example", "inject.example"}},
		{"POSTED with host", "inject.example!.POSTED.dialup.example!not-for-mail", []string{"inject.example"}},
		{"POSTED with address", "inject.example!.POSTED.192.0.2.1!not-for-mail", []string{"inject.example"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := parseWithPath(t, test.path).Path; !slices.Equal(got, test.want) {
				t.Fatalf("Path identities of %q = %q, want %q", test.path, got, test.want)
			}
		})
	}
}

// TestPathNames checks the loop check's match: any of a peer's identities,
// compared without case, among the Path identities that count (RFC 5537
// sections 3.2 and 3.6).
func TestPathNames(t *testing.T) {
	parsed := parseWithPath(t, "Relay.Example!inject.example!.POSTED.dialup.example!pre.example!tail")
	for _, test := range []struct {
		name       string
		identities []string
		want       bool
	}{
		{"case", []string{"relay.example"}, true},
		{"one of several", []string{"other.example", "INJECT.example"}, true},
		{"after POSTED", []string{"pre.example"}, false},
		{"POSTED host", []string{"dialup.example"}, false},
		{"tail", []string{"tail"}, false},
		{"part of an entry", []string{"relay"}, false},
		{"none", nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := parsed.PathNames(test.identities); got != test.want {
				t.Fatalf("PathNames(%q) = %v, want %v", test.identities, got, test.want)
			}
		})
	}
}
