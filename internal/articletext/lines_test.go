package articletext_test

import (
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/articletext"
)

func TestLines(t *testing.T) {
	t.Parallel()
	text := func(text string) articletext.Part { return articletext.Part{Kind: articletext.KindText, Text: text} }
	file := articletext.Part{Kind: articletext.KindAttachment, Name: "a.png"}
	parts := []articletext.Part{
		text("one\n\ntwo"),
		{Kind: articletext.KindQuote, Level: 2, Text: "said\n\nmore"},
		{Kind: articletext.KindSignature, Text: "me\nthere"},
		file,
		{Kind: articletext.KindArticle, Headers: []articletext.Header{{Name: "Subject", Value: "inside"}}, Parts: []articletext.Part{text("inner\n"), file}},
		text(""),
		text("end"),
	}
	const before, inside, end = "one\n\ntwo\n>> said\n>> \n>> more\n-- \nme\nthere\n", "Subject: inside\n\ninner\n", "end"
	named := func(part articletext.Part) iter.Seq[string] {
		return slices.Values([]string{"[" + part.Name + "\n", "]"})
	}
	for name, c := range map[string]struct {
		attachment func(articletext.Part) iter.Seq[string]
		want       string
	}{
		"without attachments": {nil, before + inside + end},
		"with attachments":    {named, before + "[a.png\n]\n" + inside + "[a.png\n]\n" + end},
	} {
		lines := slices.Collect(articletext.Lines(parts, c.attachment))
		if got := strings.Join(lines, ""); got != c.want {
			t.Errorf("%s: %q; want %q", name, got, c.want)
		}
		if want := slices.Collect(strings.Lines(c.want)); !slices.Equal(lines, want) {
			t.Errorf("%s: the lines are %q; want %q", name, lines, want)
		}
		// Whoever has enough gets no more, wherever that is.
		for enough := 1; enough < len(lines); enough++ {
			var got []string
			for line := range articletext.Lines(parts, c.attachment) {
				if got = append(got, line); len(got) == enough {
					break
				}
			}
			if !slices.Equal(got, lines[:enough]) {
				t.Errorf("%s: the first %d lines are %q", name, enough, got)
			}
		}
	}
	if got := slices.Collect(articletext.Lines(nil, nil)); got != nil {
		t.Errorf("no parts: %q", got)
	}
}

// The levels of other sites have no end that helps a reader.
func TestLinesHaveAtMostEightMarks(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ text, want string }{
		{strings.Repeat(">", 8) + " eight", ">>>>>>>> eight\n"},
		{strings.Repeat(">", 9) + " nine", ">>>>>>>> nine\n"},
		{strings.Repeat("> ", 99) + "  code", ">>>>>>>>   code\n"},
		{strings.Repeat(">", 100_000) + " many\r\n" + strings.Repeat("> ", 100) + "  a hundred", ">>>>>>>> many\n>>>>>>>>   a hundred\n"},
	} {
		article := articletext.Decode([]byte("\r\n"+test.text+"\r\n"), "")
		got := strings.Join(slices.Collect(articletext.Lines(article.Parts, nil)), "")
		if got = strings.TrimSuffix(got, "\n") + "\n"; got != test.want {
			t.Errorf("%.20q gives %.60q; want %q", test.text, got, test.want)
		}
	}
}

func TestQuoteLevelIsThatOfTheDeepestQuotationInTheOwnText(t *testing.T) {
	t.Parallel()
	const mixed = "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n"
	for _, test := range []struct {
		name, article string
		want          int
	}{
		{"no quotation", "\r\ntext > more\r\n", 0},
		{"the deepest in the middle", "\r\n> a\r\n>>> b\r\n>> c\r\n", 3},
		{"blanks between the marks", "\r\n> > > a\r\n", 3},
		{"a second part", mixed + "\r\n> a\r\n--b\r\n\r\n>> b\r\n--b--\r\n", 2},
		{"HTML", "Content-Type: text/html\r\n\r\n<blockquote>a<blockquote>b</blockquote></blockquote>", 2},
		{"a signature", "\r\n> a\r\n-- \r\n>>>> me\r\n", 1},
		{"an attachment", mixed + "\r\n> a\r\n--b\r\nContent-Type: text/plain\r\nContent-Disposition: attachment\r\n\r\n>>> b\r\n--b--\r\n", 1},
		{"an article inside", mixed + "\r\n> a\r\n--b\r\nContent-Type: message/rfc822\r\n\r\nSubject: b\r\n\r\n>>> b\r\n--b--\r\n", 1},
	} {
		if got := articletext.Decode([]byte(test.article), "").QuoteLevel(); got != test.want {
			t.Errorf("%s: level %d; want %d", test.name, got, test.want)
		}
	}
}

// A megabyte of empty lines in a deep quotation is a text of nine megabytes. Whoever
// stops after a few lines does not pay for the rest.
func TestLinesOfADeepQuotationAreMadeOneByOne(t *testing.T) {
	deep := []articletext.Part{{Kind: articletext.KindQuote, Level: 100, Text: strings.Repeat("\n", 1<<20)}}
	if allocations := testing.AllocsPerRun(5, func() {
		count := 0
		for range articletext.Lines(deep, nil) {
			if count++; count == 10 {
				break
			}
		}
	}); allocations > 100 {
		t.Errorf("ten lines took %v allocations", allocations)
	}
}
