package articletext_test

import (
	"iter"
	"slices"
	"strings"
	"testing"

	"gonn/internal/articletext"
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

// A megabyte of empty lines in a deep quotation is a text of a hundred megabytes. Whoever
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
