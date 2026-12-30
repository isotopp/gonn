package articletext

import (
	"fmt"
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Visible returns each character of a text with its place, as somebody who judges the
// text has to see it: one that has an effect and is not seen is written as its number,
// such as [U+202E]. These are the characters that Unseen has, but those that a text may
// need stay as they are:
//
//   - the tab,
//   - U+200C and U+200D, which some scripts and emoji need, and U+00AD, which is common,
//   - a variation selector after a character that takes one: a symbol or an emoji, also
//     one of a key such as 1️⃣, a Chinese character, or a Mongolian letter.
//
// web/admin/src/logic/control.ts has the same for the browser, and both are tested with
// testdata/visible.json.
func Visible(text string) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		before := rune(-1)
		for at, r := range text {
			_, width := utf8.DecodeRuneInString(text[at:]) // Of a broken character, 1.
			shown := string(r)
			if hides(before, r, text[at+width:]) {
				shown = fmt.Sprintf("[U+%04X]", r)
			}
			if !yield(at, shown) {
				return
			}
			before = r
		}
	}
}

// HidesText reports whether a text has a character that Visible writes as its number.
func HidesText(text string) bool {
	before := rune(-1)
	for at, r := range text {
		_, width := utf8.DecodeRuneInString(text[at:])
		if hides(before, r, text[at+width:]) {
			return true
		}
		before = r
	}
	return false
}

func hides(before, r rune, after string) bool {
	return Unseen(r) && !mayStay(before, r, after)
}

// Unseen reports whether a character may have an effect that nobody sees, or shows
// nothing where somebody would expect a letter: a control character, one that changes
// the direction of writing, and one that Unicode says to ignore if it cannot be shown,
// such as the blank letters of Hangul and the variation selectors. The blank of Braille is
// one too. A blank that is known as one, such as U+00A0, is not among them.
func Unseen(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == '\u2800' ||
		unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) &&
			!unicode.Is(unicode.Prepended_Concatenation_Mark, r) // Such as the Arabic sign for a year.
}

// mayStay reports whether an unseen character is what a text may need there.
func mayStay(before, r rune, after string) bool {
	switch {
	case r == '\t', r == '\u00AD', r == '\u200C', r == '\u200D':
		return true
	case !unicode.Is(unicode.Variation_Selector, r):
		return false
	case r < 0x2000: // Those of Mongolian.
		return unicode.Is(unicode.Mongolian, before) && !Unseen(before)
	case unicode.Is(unicode.Han, before):
		return true
	case r > 0xFFFF:
		return false
	}
	switch before {
	case '\u203C', '\u2049', '\u2139', '\u3030': // The emoji that are no symbols.
		return true
	}
	if before < 0x80 {
		return strings.ContainsRune("0123456789#*", before) && strings.HasPrefix(after, "\u20E3")
	}
	return unicode.In(before, unicode.So, unicode.Sm, unicode.Sk)
}

// VisibleText returns text as Visible has it, but with its line feeds. It ends before
// the first character for which size bytes are not enough, and whole says whether
// there is none.
func VisibleText(text string, size int) (shown string, whole bool) {
	var out strings.Builder
	for at, character := range Visible(text) {
		if text[at] == '\n' {
			character = "\n"
		}
		if out.Len()+len(character) > size {
			return out.String(), false
		}
		out.WriteString(character)
	}
	return out.String(), true
}

// VisibleLine is VisibleText for one line, in which a line feed is visible too.
func VisibleLine(text string, size int) (shown string, whole bool) {
	return VisibleText(strings.ReplaceAll(text, "\n", "[U+000A]"), size)
}
