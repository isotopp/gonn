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

// TestOwnIdentityInPath checks how a relaying agent finds its own identity
// in an article's Path before accepting it: as any Path identity, compared
// without case, but not as the tail entry (RFC 5537 sections 3.2 and 3.6).
func TestOwnIdentityInPath(t *testing.T) {
	for _, test := range []struct {
		name, path, identity string
		want                 bool
	}{
		{"leftmost", "gonn.example!!source.example!not-for-mail", "gonn.example", true},
		{"inside", "relay.example!.MISMATCH.peer.example!gonn.example!source.example!not-for-mail", "gonn.example", true},
		{"tail only", "source.example!gonn", "gonn", false},
		{"different case", "relay.example!GONN.Example!not-for-mail", "gonn.example", true},
		{"absent", "relay.example!!source.example!not-for-mail", "gonn.example", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := parseWithPath(t, test.path).PathNames([]string{test.identity}); got != test.want {
				t.Fatalf("PathNames(%s) for %q = %v, want %v", test.identity, test.path, got, test.want)
			}
		})
	}
}

// TestRelayPath checks the Path a relaying agent stores when it accepts an
// article (RFC 5537 section 3.2.1): its own identity, then "!" when the
// leftmost Path identity is one the source is expected to use (giving
// "!!"), else ".MISMATCH." and the source's first identity. Only the Path
// field changes, at the start of its value.
func TestRelayPath(t *testing.T) {
	const rest = "From: Poster <poster@example.net>\r\n" +
		"Newsgroups: local.test\r\n" +
		"Subject: Fixture\r\n" +
		"\t folded subject\r\n" +
		"Message-ID: <relay@example.net>\r\n" +
		"Date: Mon, 14 Dec 2026 10:00:00 +0000\r\n" +
		"\r\nPath: in the body stays\r\n"
	source := []string{"peer.example", "Source.Example"}
	for _, test := range []struct {
		name, path, want string
		identities       []string
	}{
		{"match", "Path: source.example!not-for-mail\r\n",
			"Path: gonn.example!!source.example!not-for-mail\r\n",
			[]string{"gonn.example", "source.example"}},
		{"mismatch", "Path: other.example!source.example!not-for-mail\r\n",
			"Path: gonn.example!.MISMATCH.peer.example!other.example!source.example!not-for-mail\r\n",
			[]string{"gonn.example", "other.example", "source.example"}},
		{"tail only", "Path: not-for-mail\r\n",
			"Path: gonn.example!.MISMATCH.peer.example!not-for-mail\r\n",
			[]string{"gonn.example"}},
		{"folded", "pAtH:\tsource.example!\r\n other.example!not-for-mail\r\n",
			"pAtH:\tgonn.example!!source.example!\r\n other.example!not-for-mail\r\n",
			[]string{"gonn.example", "source.example", "other.example"}},
		{"value after a fold", "Path:\r\n source.example!not-for-mail\r\n",
			"Path:\r\n gonn.example!!source.example!not-for-mail\r\n",
			[]string{"gonn.example", "source.example"}},
		{"no blank after the colon", "Path:source.example!not-for-mail\r\n",
			"Path: gonn.example!!source.example!not-for-mail\r\n",
			[]string{"gonn.example", "source.example"}},
		{"after other fields", "",
			"",
			[]string{"gonn.example", "source.example"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := test.path + rest
			want := test.want + rest
			if test.path == "" {
				raw = "X-Before: one\r\n" + strings.Replace(rest, "\r\n\r\n", "\r\nPath: source.example!x\r\n\r\n", 1)
				want = "X-Before: one\r\n" + strings.Replace(rest, "\r\n\r\n", "\r\nPath: gonn.example!!source.example!x\r\n\r\n", 1)
			}
			parsed, err := article.Parse([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			before := parsed.Headers.Get("Path")
			relayed, relayedParsed, err := article.RelayPath([]byte(raw), parsed, "gonn.example", source)
			if err != nil {
				t.Fatalf("RelayPath: %v", err)
			}
			if string(relayed) != want {
				t.Fatalf("RelayPath = %q, want %q", relayed, want)
			}
			if !slices.Equal(relayedParsed.Path, test.identities) {
				t.Fatalf("relayed Path identities = %q, want %q", relayedParsed.Path, test.identities)
			}
			reparsed, err := article.Parse(relayed)
			if err != nil {
				t.Fatalf("Parse of the relayed article: %v", err)
			}
			if got := relayedParsed.Headers.Get("Path"); got != reparsed.Headers.Get("Path") {
				t.Fatalf("relayed Path header = %q, want %q as parsed", got, reparsed.Headers.Get("Path"))
			}
			if !slices.Equal(reparsed.Path, test.identities) {
				t.Fatalf("parsed relayed Path identities = %q, want %q", reparsed.Path, test.identities)
			}
			original := article.BeforeRelay(reparsed, "Gonn.Example")
			if original.Headers.Get("Path") != before || !slices.Equal(original.Path, parsed.Path) {
				t.Fatalf("before the relay: Path %q, identities %q; want %q, %q", original.Headers.Get("Path"), original.Path, before, parsed.Path)
			}
			if other := article.BeforeRelay(parsed, "gonn.example"); other.Headers.Get("Path") != before || !slices.Equal(other.Path, parsed.Path) {
				t.Fatalf("an article that was not relayed got the Path %q", other.Headers.Get("Path"))
			}
			if parsed.Headers.Get("Path") != before {
				t.Fatalf("RelayPath changed the original's Path header to %q", parsed.Headers.Get("Path"))
			}
		})
	}
}

// TestRelayPathNeedsASourceIdentity checks that RelayPath refuses to guess
// a diagnostic without the source's identities.
func TestRelayPathNeedsASourceIdentity(t *testing.T) {
	raw := transitHeaders("")
	parsed, err := article.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := article.RelayPath(raw, parsed, "gonn.example", nil); err == nil {
		t.Fatal("RelayPath without source identities succeeded")
	}
}
