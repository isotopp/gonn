package article_test

import (
	"strings"
	"testing"
	"time"

	"gonn/internal/article"
)

// These tests pin which bytes the header parser accepts in a framed article,
// for transit articles (Parse) and reader posts (InjectPost). NNTP framing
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
	return article.InjectPost(raw, headerSite, now, article.PostingTrace{}, "fixture-account", nil)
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
		{"space before colon, second Path", "Path : evil!not-for-mail\r\n"},
		{"tab before colon", "Control\t: cancel <victim@example.net>\r\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if parsed, err := article.Parse(transitHeaders(test.field)); err == nil {
				t.Errorf("Parse accepted %q: %q", test.field, parsed.Headers)
			}
			if post, err := injectHeaders(readerHeaders(test.field)); err == nil {
				t.Errorf("InjectPost accepted %q: %q", test.field, post.Raw)
			}
		})
	}
}

// RFC 5322 obsolete syntax allows blanks before the colon, and old transit
// articles use it. Parse reads such a field under its name, so it counts
// against the one-field limits and is seen as Path or Control. Posts must use
// the current syntax.
func TestBlankBeforeColonNamesTheField(t *testing.T) {
	for _, test := range []struct{ name, field, key, want string }{
		{"Xref", "xReF : old.example local.test:1\r\n", "Xref", "old.example local.test:1"},
		{"Control", "Control : cancel <victim@example.net>\r\n", "Control", "cancel <victim@example.net>"},
		{"two blanks", "X-Note  : v\r\n", "X-Note", "v"},
	} {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := article.Parse(transitHeaders(test.field))
			if err != nil {
				t.Fatal(err)
			}
			if got := parsed.Headers.Values(test.key); len(got) != 1 || got[0] != test.want {
				t.Errorf("Parse %s = %q, want [%q]", test.key, got, test.want)
			}
			if post, err := injectHeaders(readerHeaders(test.field)); err == nil {
				t.Errorf("InjectPost accepted %q: %q", test.field, post.Raw)
			}
		})
	}
	for _, field := range []string{"Path : evil.example!not-for-mail\r\n", "subject : Second\r\n"} {
		if parsed, err := article.Parse(transitHeaders(field)); err == nil {
			t.Errorf("Parse accepted a second field %q: %q", field, parsed.Headers)
		}
	}
	parsed, err := article.Parse([]byte(strings.Replace(string(transitHeaders("")), "Path:", "Path :", 1)))
	if err != nil || len(parsed.Path) != 1 || parsed.Path[0] != "source.example" {
		t.Errorf("Parse of a blank-before-colon Path = %q, %v", parsed.Path, err)
	}
}

func TestHeaderValueRefusesCRNULAndControlBytes(t *testing.T) {
	for _, test := range []struct{ name, field string }{
		{"NUL", "X-Note: a\x00b\r\n"},
		{"bare CR", "X-Note: a\rb\r\n"},
		{"bare LF", "X-Note: a\nb\r\n"},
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
				t.Errorf("InjectPost accepted %q: %q", test.field, post.Raw)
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
				t.Errorf("InjectPost X-Note = %q, want %q", got, test.want)
			}
			if !strings.Contains(string(post.Raw), test.field) {
				t.Errorf("InjectPost changed the field bytes %q: %q", test.field, post.Raw)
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
			checkFoldedHeaders(t, "InjectPost", post.Parsed, wantNote, wantPath)
			if !strings.Contains(string(post.Raw), field) {
				t.Errorf("InjectPost changed the folded field %q: %q", field, post.Raw)
			}
			reparsed, err := article.Parse(post.Raw)
			if err != nil {
				t.Fatal(err)
			}
			checkFoldedHeaders(t, "Parse(InjectPost)", reparsed, wantNote, wantPath)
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
		t.Errorf("InjectPost accepted a leading continuation line: %q", post.Raw)
	}
}
