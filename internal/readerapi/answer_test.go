package readerapi

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/article"
)

// The time for an answer grows with the size of the article that it answers, and of the
// text, and no faster.
func TestHostileArticlesAreAnsweredInLittleTime(t *testing.T) {
	const size, limit = 1 << 20, 1500 * time.Millisecond
	different := func(format string) string {
		var list strings.Builder
		for i := 0; list.Len() < size; i++ {
			fmt.Fprintf(&list, format, i)
		}
		return list.String()
	}
	for name, answer := range map[string]func(){
		"different references":         func() { followUpReferences(different("<%x@b>"), "<p@b>") },
		"one reference":                func() { followUpReferences(strings.Repeat("<a@b>", size/5), "<p@b>") },
		"different groups":             func() { groupList(different("a%x,")) },
		"one paragraph":                func() { flow(strings.Repeat("word ", size/5)) },
		"a signature of one long line": func() { flow("-- \n" + strings.Repeat("word ", size/5)) },
	} {
		// A busy machine can make one try slow, but not three in a row.
		var took time.Duration
		for range 3 {
			start := time.Now()
			answer()
			if took = time.Since(start); took <= limit {
				break
			}
		}
		t.Logf("%s: %v", name, took)
		if took > limit {
			t.Errorf("%s took %v, and no less in two tries before", name, took)
		}
	}
}

// Each name and each Message-ID is there once, at its first place.
func TestListsOfAnAnswerHaveNothingTwice(t *testing.T) {
	t.Parallel()
	for _, list := range []string{"", ",", " , ", "a", "a,a", "a, b ,a,,b,c", "b,a,b,a", "a,A", "a b,a b"} {
		var want []string
		for name := range strings.SplitSeq(list, ",") {
			if name = strings.TrimSpace(name); name != "" && !slices.Contains(want, name) {
				want = append(want, name)
			}
		}
		if got := groupList(list); !slices.Equal(got, want) {
			t.Errorf("groups of %q: %q, want %q", list, got, want)
		}
	}
	const parent = "<p@b>"
	for _, references := range []string{"", "<a@b>", "<a@b><a@b>", "<a@b> <p@b> <c@d> x <a@b> <c@d>", "<p@b>", "<a@b <c@d>", "a@b", "<a@b>\t<c@d>"} {
		var want []string
		for id := range strings.FieldsSeq(strings.NewReplacer("<", " <", ">", "> ").Replace(references)) {
			if article.ValidMessageID(id) && id != parent && !slices.Contains(want, id) {
				want = append(want, id)
			}
		}
		if got := followUpReferences(references, parent); !slices.Equal(got, append(want, parent)) {
			t.Errorf("references of %q: %q, want %q and the parent", references, got, want)
		}
	}
}

func TestLongerThan(t *testing.T) {
	t.Parallel()
	for _, character := range []string{"a", "ü", "茶", "🍵", "\xff"} {
		for count := range 12 {
			text := strings.Repeat(character, count) + "a"
			for width := range 12 {
				if got, want := longerThan(text, width), utf8.RuneCountInString(text) > width; got != want {
					t.Errorf("%q is longer than %d: %v", text, width, got)
				}
			}
		}
	}
}

// The marks of a quotation are in each of its lines, so a text with very many of them
// could grow without end. Those over the limit stay as text.
func TestManyQuoteMarksDoNotMakeATextGrow(t *testing.T) {
	t.Parallel()
	text := strings.Repeat(">", 60_000) + " " + strings.Repeat("word ", 12_000) + "end"
	lines := flow(text)
	size := 0
	var back strings.Builder
	for _, line := range lines {
		size += len(line)
		back.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, strings.Repeat(">", maxQuoteLevel)), " "))
	}
	if size > 4*len(text) {
		t.Errorf("%d bytes became %d", len(text), size)
	}
	if got := strings.Repeat(">", maxQuoteLevel) + back.String(); got != text {
		t.Errorf("the text has %d bytes afterwards, and had %d", len(got), len(text))
	}
	if got, want := flow(">>> three"), []string{">>> three"}; !slices.Equal(got, want) {
		t.Errorf("an ordinary quotation: %q, want %q", got, want)
	}
}
