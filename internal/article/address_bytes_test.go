package article_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

// Names in From and Approved are often in a legacy character set. An encoded
// one is good in any (RFC 2047). One in raw bytes breaks RFC 5536 section 2.2,
// but old newsreaders write it, and a peer's article is not refused for it. A
// reader's post is: its author can correct it.
func TestNamesInLegacyCharacterSets(t *testing.T) {
	for _, test := range []struct {
		name, value string
		peer, post  bool
	}{
		{"ISO-8859-15", "=?ISO-8859-15?Q?J=FCrgen?= <j@example.net>", true, true},
		{"Windows-1252", "=?windows-1252?B?SvxyZ2Vu?= <j@example.net>", true, true},
		{"with a language", "=?iso-8859-2*de?Q?J=FCrgen?= <j@example.net>", true, true},
		{"unknown character set", "=?x-unknown?Q?J=FCrgen?= <j@example.net>", true, true},
		{"encoded in a comment", "j@example.net (=?koi8-r?B?8A==?=)", true, true},
		{"raw UTF-8", "J\u00fcrgen <j@example.net>", true, true},
		{"raw Latin-1", "J\xfcrgen <j@example.net>", true, false},
		{"raw Latin-1 in quotation marks", "\"J\xfcrgen M.\" <j@example.net>", true, false},
		{"raw Latin-1 in a comment", "j@example.net (J\xfcrgen)", true, true},
		{"raw Latin-1 without an address", "J\xfcrgen", false, false},
		{"encoded without an address", "=?ISO-8859-15?Q?J=FCrgen?=", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			with := func(raw []byte, from string) []byte {
				head, rest, _ := strings.Cut(string(raw), "From: ")
				_, rest, _ = strings.Cut(rest, "\r\n")
				return []byte(head + "From: " + from + "\r\n" + rest)
			}
			raw := with(transitHeaders(""), test.value)
			parsed, err := article.Parse(raw)
			if (err == nil) != test.peer {
				t.Errorf("From of a peer's article: %v", err)
			}
			if err == nil && parsed.Headers.Get("From") != test.value {
				t.Errorf("From changed to %q", parsed.Headers.Get("From"))
			}
			if _, err := injectHeaders(with(readerHeaders(""), test.value)); (err == nil) != test.post {
				t.Errorf("From of a post: %v", err)
			}
			parsed, err = article.Parse(transitHeaders("Approved: " + test.value + "\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Approved() != test.peer {
				t.Errorf("a peer's article is approved: %v", parsed.Approved())
			}
			if article.ValidMailboxList(test.value) != test.post {
				t.Errorf("Approved of a post is valid: %v", !test.post)
			}
		})
	}
}
