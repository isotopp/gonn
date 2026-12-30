package spamrules

import (
	"slices"
	"sync"
	"unicode"
	"unicode/utf8"
)

// foldRune returns the same character for all that a regular expression without
// case takes for each other, such as K, k and the sign for Kelvin.
func foldRune(r rune) rune {
	first := r
	for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
		first = min(first, other)
	}
	if first >= 'A' && first <= 'Z' {
		first += 'a' - 'A'
	}
	return first
}

// folded has foldRune for the characters up to U+FFFF. Without it, folding a text
// that is not in Latin letters would take longer than all the rest.
var folded = sync.OnceValue(func() *[1 << 16]uint16 {
	table := new([1 << 16]uint16)
	for r := range table {
		table[r] = uint16(foldRune(rune(r)))
	}
	return table
})

// appendFolded appends a valid text to out with each character folded.
func appendFolded(out, text []byte) []byte {
	table := folded()
	out = slices.Grow(out, len(text)+len(text)/16)
	for i := 0; i < len(text); {
		if c := text[i]; c < utf8.RuneSelf {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			out = append(out, c)
			i++
			continue
		}
		r, size := utf8.DecodeRune(text[i:])
		i += size
		if int(r) < len(table) {
			r = rune(table[r])
		} else {
			r = foldRune(r)
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}
