package article_test

import (
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
)

// These tests pin which bytes the header parser accepts in a framed article,
// for transit articles (Parse) and reader posts (CompletePost). NNTP framing
// already refuses NUL, bare CR and bare LF on the wire; the parser refuses
// them again so that it does not depend on its caller.

const headerSite = "submit.example.net"

func transitHeaders(extra string) []byte {
	return []byte("Path: source.example!not-for-mail\r\n" +
		"From: Poster <poster@example.net>\r\n" +
		"Newsgroups: local.test\r\n" +
		"Subject: Fixture\r\n" +
		"Message-ID: <header-bytes@example.net>\r\n" +
		"Date: Mon, 14 Dec 2026 10:00:00 +0000\r\n" +
		extra + "\r\nBody\r\n")
}

func readerHeaders(extra string) []byte {
	return []byte("From: Reader <reader@example.net>\r\n" +
		"Newsgroups: local.test\r\n" +
		"Subject: Fixture\r\n" +
		extra + "\r\nBody\r\n")
}

func injectHeaders(raw []byte) (article.InjectedPost, error) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	proto, err := article.CompletePost(raw, headerSite, now)
	if err != nil {
		return article.InjectedPost{}, err
	}
	return proto.Inject(headerSite, article.PostingTrace{}, "fixture-account", [32]byte{})
}

func TestHeaderNameRefusesNULEightBitControlAndBlanks(t *testing.T) {
	for _, test := range []struct{ name, field string }{
		{"NUL", "X-A\x00b: v\r\n"},
		{"8-bit", "X-\xe9: v\r\n"},
		{"UTF-8", "X-\xc3\xa9: v\r\n"},
		{"control", "X-\x01: v\r\n"},
		{"escape", "X-\x1b: v\r\n"},
		{"DEL", "X-\x7f: v\r\n"},
		{"tab inside", "X\tA: v\r\n"},
		{"space inside", "X A: v\r\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if parsed, err := article.Parse(transitHeaders(test.field)); err == nil {
				t.Errorf("Parse accepted %q: %q", test.field, parsed.Headers)
			}
			if post, err := injectHeaders(readerHeaders(test.field)); err == nil {
				t.Errorf("Inject accepted %q: %q", test.field, post.Raw)
			}
		})
	}
}

// RFC 5536 section 2.1 makes an article in RFC 5322's obsolete syntax
// non-conformant, and a blank between the field name and the colon is that
// syntax (RFC 5322 section 4.5.8). Other servers may still read "Path : x" as
// Path, so it is refused in transit and in posts, whatever the field.
func TestBlankBeforeColonIsRefused(t *testing.T) {
	for _, test := range []struct{ name, field string }{
		{"Path", "Path : evil.example!not-for-mail\r\n"},
		{"Control", "Control : cancel <victim@example.net>\r\n"},
		{"Xref", "xReF : old.example local.test:1\r\n"},
		{"Xref tab", "Xref\t: old.example local.test:1\r\n"},
		{"Control tab", "Control\t: cancel <victim@example.net>\r\n"},
		{"two blanks", "X-Note  : v\r\n"},
		{"blank and tab", "X-Note \t: v\r\n"},
		{"second Subject", "subject : Second\r\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if parsed, err := article.Parse(transitHeaders(test.field)); err == nil {
				t.Errorf("Parse accepted %q: %q", test.field, parsed.Headers)
			}
			if post, err := injectHeaders(readerHeaders(test.field)); err == nil {
				t.Errorf("Inject accepted %q: %q", test.field, post.Raw)
			}
		})
	}
	t.Run("the only Path", func(t *testing.T) {
		raw := strings.Replace(string(transitHeaders("")), "Path:", "Path :", 1)
		if parsed, err := article.Parse([]byte(raw)); err == nil {
			t.Errorf("Parse accepted %q: %q", raw, parsed.Headers)
		}
		post := "Path : client.example!not-for-mail\r\n" + string(readerHeaders(""))
		if injected, err := injectHeaders([]byte(post)); err == nil {
			t.Errorf("Inject accepted %q: %q", post, injected.Raw)
		}
	})
}

func TestHeaderValueRefusesCRNULAndControlBytes(t *testing.T) {
	for _, test := range []struct{ name, field string }{
		{"NUL", "X-Note: a\x00b\r\n"},
		{"bare CR", "X-Note: a\rb\r\n"},
		{"bare LF", "X-Note: a\nb\r\n"},
		{"bare LF at the end of the header", "X-Note: a\n\r\n"},
		{"bare LF starting a field", "X-Note: a\nControl: cancel <victim@example.net>\r\n"},
		{"control", "X-Note: a\x01b\r\n"},
		{"escape", "X-Note: a\x1b[2Jb\r\n"},
		{"DEL", "X-Note: a\x7fb\r\n"},
		{"NUL in continuation", "X-Note: a\r\n \x00b\r\n"},
		{"control in continuation", "X-Note: a\r\n \x01b\r\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if parsed, err := article.Parse(transitHeaders(test.field)); err == nil {
				t.Errorf("Parse accepted %q: %q", test.field, parsed.Headers)
			}
			if post, err := injectHeaders(readerHeaders(test.field)); err == nil {
				t.Errorf("Inject accepted %q: %q", test.field, post.Raw)
			}
		})
	}
}

// Tab is folding whitespace and legal in unstructured text, so it is kept
// inside a value. 8-bit bytes (obs-text, raw UTF-8 or legacy charsets in
// old transit articles) are kept unchanged.
func TestHeaderValueKeepsEightBitAndTab(t *testing.T) {
	for _, test := range []struct{ name, field, want string }{
		{"UTF-8", "X-Note: caf\xc3\xa9\r\n", "caf\xc3\xa9"},
		{"Latin-1", "X-Note: caf\xe9\r\n", "caf\xe9"},
		{"8-bit continuation", "X-Note: \xe9\r\n \xff\r\n", "\xe9 \xff"},
		{"tab inside", "X-Note: a\tb\r\n", "a\tb"},
		{"tab folded", "X-Note: a\r\n\tb\r\n", "a b"},
	} {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := article.Parse(transitHeaders(test.field))
			if err != nil {
				t.Fatal(err)
			}
			if got := parsed.Headers.Get("X-Note"); got != test.want {
				t.Errorf("Parse X-Note = %q, want %q", got, test.want)
			}
			post, err := injectHeaders(readerHeaders(test.field))
			if err != nil {
				t.Fatal(err)
			}
			if got := post.Parsed.Headers.Get("X-Note"); got != test.want {
				t.Errorf("Inject X-Note = %q, want %q", got, test.want)
			}
			if !strings.Contains(string(post.Raw), test.field) {
				t.Errorf("Inject changed the field bytes %q: %q", test.field, post.Raw)
			}
		})
	}
}

func TestContinuationLineCannotStartPathXrefOrControl(t *testing.T) {
	for _, test := range []struct{ name, fold string }{
		{"Path", " Path: evil.example!not-for-mail"},
		{"Path after tab", "\tPath: evil.example!not-for-mail"},
		{"Xref", " Xref: evil.example local.test:1"},
		{"Control", " Control: cancel <victim@example.net>"},
		{"Control after tab", "\tControl: cancel <victim@example.net>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			field := "X-Note: x\r\n" + test.fold + "\r\n"
			wantNote := "x " + strings.TrimLeft(test.fold, " \t")

			parsed, err := article.Parse(transitHeaders(field))
			if err != nil {
				t.Fatal(err)
			}
			checkFoldedHeaders(t, "Parse", parsed, wantNote, "source.example!not-for-mail")

			post, err := injectHeaders(readerHeaders(field))
			if err != nil {
				t.Fatal(err)
			}
			wantPath := headerSite + "!.POSTED!not-for-mail"
			checkFoldedHeaders(t, "Inject", post.Parsed, wantNote, wantPath)
			if !strings.Contains(string(post.Raw), field) {
				t.Errorf("Inject changed the folded field %q: %q", field, post.Raw)
			}
			reparsed, err := article.Parse(post.Raw)
			if err != nil {
				t.Fatal(err)
			}
			checkFoldedHeaders(t, "Parse(Inject)", reparsed, wantNote, wantPath)
		})
	}
}

func checkFoldedHeaders(t *testing.T, step string, parsed article.Parsed, note, path string) {
	t.Helper()
	if got := parsed.Headers.Values("X-Note"); len(got) != 1 || got[0] != note {
		t.Errorf("%s: X-Note = %q, want [%q]", step, got, note)
	}
	if got := parsed.Headers.Values("Path"); len(got) != 1 || got[0] != path {
		t.Errorf("%s: Path = %q, want [%q]", step, got, path)
	}
	if got := parsed.Headers.Values("Xref"); len(got) != 0 {
		t.Errorf("%s: Xref = %q, want none", step, got)
	}
	if got := parsed.Headers.Values("Control"); len(got) != 0 {
		t.Errorf("%s: Control = %q, want none", step, got)
	}
}

func TestLeadingContinuationLineIsRefused(t *testing.T) {
	fold := []byte(" Path: evil.example!not-for-mail\r\n")
	if parsed, err := article.Parse(append(fold, transitHeaders("")...)); err == nil {
		t.Errorf("Parse accepted a leading continuation line: %q", parsed.Headers)
	}
	if post, err := injectHeaders(append(fold, readerHeaders("")...)); err == nil {
		t.Errorf("Inject accepted a leading continuation line: %q", post.Raw)
	}
}
