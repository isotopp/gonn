package articletext_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articletext"
)

// The limits of the ticket, and those of the package comment.
const (
	maxText       = 1 << 20
	maxParts      = 100
	maxHeaders    = 1000
	maxHeaderText = 256 << 10
	maxTextParts  = 2000
	maxLevel      = 100
)

// walk calls visit for each part, also for those of articles in the article.
func walk(parts []articletext.Part, visit func(articletext.Part)) {
	for _, part := range parts {
		visit(part)
		walk(part.Parts, visit)
	}
}

// allText gives the length of all texts of a result together.
func allText(parts []articletext.Part) int {
	size := 0
	walk(parts, func(part articletext.Part) { size += len(part.Text) })
	return size
}

// nested gives an article with a multipart in a multipart, depth of them,
// and a text in the last.
func nested(depth int) string {
	var raw strings.Builder
	for i := range depth {
		fmt.Fprintf(&raw, "Content-Type: multipart/mixed; boundary=b%d.\r\n\r\n--b%d.\r\n", i, i)
	}
	raw.WriteString("\r\ninnermost\r\n")
	return raw.String()
}

func TestTextLimit(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, raw string
		size      int
		cut       bool
	}{
		{"as much as allowed", "\r\n" + strings.Repeat("a", maxText), maxText, false},
		{"one more", "\r\n" + strings.Repeat("a", maxText+1), maxText, true},
		// The limit is inside the last character, which must not turn the
		// text into Windows-1252.
		{"UTF-8", "\r\na" + strings.Repeat("ü", maxText), maxText - 1, true},
		{"growing with the character set", "Content-Type: text/plain; charset=windows-1251\r\n\r\na" + strings.Repeat("\xe0", maxText), maxText - 1, true},
		{"HTML", "Content-Type: text/html\r\n\r\n" + strings.Repeat("a", maxText+1), maxText, true},
		{"together", "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n\r\n" + strings.Repeat("a", maxText-1) +
			"\r\n--b\r\n\r\nbc\r\n--b--\r\n", maxText, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := articletext.Decode([]byte(test.raw), "")
			if size := allText(got.Parts); size != test.size {
				t.Errorf("the text has %d bytes, want %d", size, test.size)
			}
			if cut := slices.Equal(got.Cut, []articletext.Limit{articletext.LimitText}); cut != test.cut || !cut && got.Cut != nil {
				t.Errorf("Cut = %v, want the text cut: %t", got.Cut, test.cut)
			}
			if text := got.Parts[0].Text; !utf8.ValidString(text) || strings.ContainsAny(text, "�Ã") {
				t.Errorf("the text has a broken end: %q", text[len(text)-8:])
			}
		})
	}
}

func TestPartsLimit(t *testing.T) {
	t.Parallel()
	article := func(parts int) []byte {
		return []byte("Content-Type: multipart/mixed; boundary=b\r\n\r\n" +
			strings.Repeat("--b\r\nContent-Type: image/png\r\n\r\n1\r\n", parts) + "--b--\r\n")
	}
	if got := articletext.Decode(article(maxParts), ""); len(got.Parts) != maxParts || got.Cut != nil {
		t.Errorf("%d parts give %d and Cut = %v", maxParts, len(got.Parts), got.Cut)
	}
	got := articletext.Decode(article(maxParts+1), "")
	if len(got.Parts) != maxParts || !slices.Equal(got.Cut, []articletext.Limit{articletext.LimitParts}) {
		t.Errorf("%d parts give %d and Cut = %v", maxParts+1, len(got.Parts), got.Cut)
	}
}

func TestDepthLimit(t *testing.T) {
	t.Parallel()
	got := articletext.Decode([]byte(nested(10)), "")
	if len(got.Parts) != 1 || got.Parts[0].Text != "innermost" || got.Cut != nil {
		t.Errorf("ten levels give %+v", got)
	}
	// What is too deep is not lost.
	raw := []byte(nested(11))
	got = articletext.Decode(raw, "")
	if len(got.Parts) != 1 || got.Parts[0].Type != "multipart/mixed" || !slices.Equal(got.Cut, []articletext.Limit{articletext.LimitDepth}) {
		t.Fatalf("eleven levels give %+v", got)
	}
	if _, content, _ := articletext.Attachment(raw, "", got.Parts[0].Number); string(content) != "--b10.\r\n\r\ninnermost" {
		t.Errorf("the part that is too deep holds %q", content)
	}
}

func TestHeaderLimits(t *testing.T) {
	t.Parallel()
	cut := []articletext.Limit{articletext.LimitHeaders}
	got := articletext.Decode([]byte(strings.Repeat("A: b\r\n", maxHeaders+1)+"\r\nbody\r\n"), "")
	if len(got.Headers) != maxHeaders || !slices.Equal(got.Cut, cut) || len(got.Parts) != 1 {
		t.Errorf("%d fields give %d, %d parts and Cut = %v", maxHeaders+1, len(got.Headers), len(got.Parts), got.Cut)
	}
	// Each raw byte becomes a character of two.
	got = articletext.Decode([]byte("A: "+strings.Repeat("\xe4", maxHeaderText)+"\r\nB: c\r\n\r\nbody\r\n"), "")
	if len(got.Headers) != 1 || len(got.Headers[0].Value) != maxHeaderText || !slices.Equal(got.Cut, cut) || len(got.Parts) != 1 {
		t.Errorf("a long field gives %d fields, %d parts and Cut = %v", len(got.Headers), len(got.Parts), got.Cut)
	}
}

// Text with very many changes of the level stays complete, but in no more
// parts than a page can show.
func TestManyQuotations(t *testing.T) {
	t.Parallel()
	const pairs = 5000
	got := articletext.Decode([]byte("\r\n"+strings.Repeat("a\r\n> b\r\n", pairs)), "")
	if len(got.Parts) > maxTextParts+1 || got.Cut != nil {
		t.Errorf("%d parts, Cut = %v", len(got.Parts), got.Cut)
	}
	lines := 0
	walk(got.Parts, func(part articletext.Part) { lines += strings.Count(part.Text, "\n") + 1 })
	if lines != 2*pairs {
		t.Errorf("%d lines, want %d", lines, 2*pairs)
	}
	if last := got.Parts[len(got.Parts)-1].Text; !strings.HasSuffix(last, "a\n> b") {
		t.Errorf("the text ends in %q", last[max(0, len(last)-10):])
	}
}

func TestQuotationLevelLimit(t *testing.T) {
	t.Parallel()
	for _, contentType := range []string{"text/plain", "text/plain; format=flowed", "text/html"} {
		line := strings.Repeat(">", maxLevel+2) + "a"
		want := ">>a"
		if contentType == "text/html" {
			line, want = strings.Repeat("<blockquote>", maxLevel+2)+"a", "a"
		}
		got := articletext.Decode([]byte("Content-Type: "+contentType+"\r\n\r\n"+line), "")
		if len(got.Parts) != 1 || got.Parts[0].Level != maxLevel || got.Parts[0].Text != want {
			t.Errorf("%s: %+v", contentType, got.Parts)
		}
	}
}

func TestLongNames(t *testing.T) {
	t.Parallel()
	got := articletext.Decode([]byte("Content-Type: image/png; name=a"+strings.Repeat("ü", 200)+"\r\n\r\n1"), "")
	if want := "a" + strings.Repeat("ü", 127); got.Parts[0].Name != want {
		t.Errorf("Name = %q, want %q", got.Parts[0].Name, want)
	}
	got = articletext.Decode([]byte("Content-Type: text/plain; charset=\"ü "+strings.Repeat("x", 1000)+"\"\r\n\r\na"), "")
	if want := "??" + strings.Repeat("x", 62); got.Parts[0].UnknownCharset != want {
		t.Errorf("UnknownCharset = %q, want %q", got.Parts[0].UnknownCharset, want)
	}
}

// hostile holds beginnings of articles that go on with many repetitions of
// something. They are made to find work that grows with the square of the
// length.
var hostile = []struct{ name, start, repeated string }{
	{"encoded words", "Subject: ", "=?utf-8?Q?a?= "},
	{"encoded words, sets in turn", "Subject: ", "=?utf-8?Q?a?= =?gbk?B?YQ?= "},
	{"starts of encoded words", "Subject: ", "=?"},
	{"unfinished encoded words", "Subject: ", "=?utf-8?Q?"},
	{"a folded field", "Subject: a", "\r\n a"},
	{"fields", "", "A: b\r\n"},
	{"comments in an address", "From: ", "("},
	{"quoted names", "From: ", "=?utf-8?Q?=22?= \""},
	{"parameters", "Content-Type: text/plain", "; a=b"},
	{"pieces of a parameter", "Content-Type: image/png; name*0=a", "; name*1=b"},
	{"semicolons", "Content-Type: text/plain", "; "},
	{"comments in a type", "Content-Type: text/plain", "(;"},
	{"a long boundary", "Content-Type: multipart/mixed; boundary=" + strings.Repeat("-", 1000) + "\r\n\r\n", "--\r\n"},
	{"boundaries", "Content-Type: multipart/mixed; boundary=b\r\n\r\n", "--b\r\n"},
	{"multiparts", "Content-Type: multipart/mixed; boundary=b\r\n\r\n", "--b\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n"},
	{"messages", "Content-Type: message/rfc822\r\n\r\n", "Content-Type: message/rfc822\r\n\r\n"},
	{"lines deep inside", nested(10), "--b8\r\n"},
	{"empty lines", "\r\n", "\r\n"},
	{"lone carriage returns", "\r\n", "\r"},
	{"quotation marks", "\r\n", ">"},
	{"levels in turn", "\r\n", "a\r\n> b\r\n"},
	{"levels in turn, empty", "\r\n", "\r\n> \r\n"},
	{"signatures", "\r\n", "-- \r\n"},
	{"flowing lines", "Content-Type: text/plain; format=flowed\r\n\r\n", "a \r\n"},
	{"blanks in quoted-printable", "Content-Transfer-Encoding: quoted-printable\r\n\r\n", " "},
	{"codes in quoted-printable", "Content-Transfer-Encoding: quoted-printable\r\n\r\n", "="},
	{"base64", "Content-Transfer-Encoding: base64\r\n\r\n", "AAAA"},
	{"a character set with states", "Content-Type: text/plain; charset=iso-2022-jp\r\n\r\n", "\x1b$B\x1b(B"},
	{"tags", "Content-Type: text/html\r\n\r\n", "<"},
	{"tags without an end", "Content-Type: text/html\r\n\r\n", "<a "},
	{"attributes without an end", "Content-Type: text/html\r\n\r\n", "<a b='>"},
	{"attributes without an end, both", "Content-Type: text/html\r\n\r\n", `<a b=">'`},
	{"comments without an end", "Content-Type: text/html\r\n\r\n", "<!-->a<!-- >"},
	{"scripts", "Content-Type: text/html\r\n\r\n", "<script></s"},
	{"block quotations", "Content-Type: text/html\r\n\r\n", "<blockquote>a"},
	{"links", "Content-Type: text/html\r\n\r\n", "<a href=http://a>b"},
	{"links that are closed", "Content-Type: text/html\r\n\r\n", "<a href='news:a&gt;&#10;b'>news:a</a>"},
	{"links without an end", "Content-Type: text/html\r\n\r\n", "<a href='http://a"},
	{"a long address", "Content-Type: text/html\r\n\r\n<a href=http://", "a=&#62;&b"},
	{"a long label", "Content-Type: text/html\r\n\r\n<a href=http://a>", "http://a"},
	{"paragraphs", "Content-Type: text/html\r\n\r\n", "<p>"},
	{"preformatted", "Content-Type: text/html\r\n\r\n<pre>", "\n\n"},
	{"character references", "Content-Type: text/html\r\n\r\n", "&"},
	{"long character references", "Content-Type: text/html\r\n\r\n&", "a"},
}

// Each article takes a few milliseconds. Work that grows with the square of
// the length takes minutes.
func TestHostileArticlesTakeLittleTime(t *testing.T) {
	t.Parallel()
	const size = 256 << 10
	for _, test := range hostile {
		t.Run(test.name, func(t *testing.T) {
			raw := []byte(test.start + strings.Repeat(test.repeated, size/len(test.repeated)))
			start := time.Now()
			checkResult(t, raw, "")
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("%d bytes took %v", len(raw), took)
			}
		})
	}
}

// checkResult checks what holds for the result of every article.
func checkResult(t *testing.T, raw []byte, charset string) {
	t.Helper()
	article := articletext.Decode(raw, charset)

	clean := func(what, text, allowed string) {
		if !utf8.ValidString(text) {
			t.Errorf("%s is not valid UTF-8: %q", what, text)
		}
		if i := strings.IndexFunc(text, func(r rune) bool {
			return (r < ' ' || r >= 0x7F && r < 0xA0) && !strings.ContainsRune(allowed, r)
		}); i >= 0 {
			t.Errorf("%s has a control character at %d: %q", what, i, text)
		}
	}
	bidi := func(what, text string, flag bool) {
		if flag != strings.ContainsAny(text, "؜‎‏‪‫‬‭‮⁦⁧⁨⁩") {
			t.Errorf("%s has the flag %t: %+q", what, flag, text)
		}
	}
	fields, headerText := 0, 0
	headers := func(list []articletext.Header) {
		for _, header := range list {
			clean("the name of a field", header.Name, "")
			clean("a field", header.Value, "")
			bidi("a field", header.Value, header.Bidi)
			fields++
			headerText += len(header.Value)
		}
	}
	headers(article.Headers)
	texts, attachments, last := 0, 0, 0
	walk(article.Parts, func(part articletext.Part) {
		clean("a text", part.Text, "\t\n")
		clean("a file name", part.Name, "")
		clean("a character set", part.UnknownCharset, "")
		bidi("a part", part.Text+part.Name, part.Bidi)
		headers(part.Headers)
		switch part.Kind {
		case articletext.KindText, articletext.KindQuote, articletext.KindSignature:
			texts++
			if part.Text == "" || (part.Level > 0) != (part.Kind == articletext.KindQuote) || part.Level > maxLevel {
				t.Errorf("bad text part: %+v", part)
			}
		case articletext.KindAttachment:
			attachments++
			if part.Number <= last || part.Number > maxParts+1 {
				t.Errorf("part %d after part %d", part.Number, last)
			}
			last = part.Number
			again, content, ok := articletext.Attachment(raw, charset, part.Number)
			if !ok || len(content) != part.Size || part.Size > len(raw) || again.Name != part.Name || again.Type != part.Type {
				t.Errorf("Attachment gives %+v with %d bytes, %t, for %+v", again, len(content), ok, part)
			}
		case articletext.KindArticle:
		default:
			t.Errorf("unknown kind: %+v", part)
		}
	})
	if fields > maxHeaders || headerText > maxHeaderText {
		t.Errorf("%d fields with %d bytes", fields, headerText)
	}
	// Each body part can add a part after the limit is reached.
	if size := allText(article.Parts); size > maxText || texts > maxTextParts+2*maxParts || attachments > maxParts {
		t.Errorf("%d bytes in %d texts, %d attachments", size, texts, attachments)
	}
}
