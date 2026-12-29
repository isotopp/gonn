// Package headerfile keeps what a search for articles by subject and author
// needs of each article, in a directory of segments. A search reads all of it,
// the newest first, and uses no index.
//
// The rows are data that can be lost: they are made from the articles, and can
// be made again. So damage is skipped and reported, and never an error.
package headerfile

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// foldedLetters are Latin letters that Unicode does not take apart, in lower
// case, and what people write who do not have them on their keyboard.
var foldedLetters = map[rune]string{
	'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th",
	'ø': "o", 'đ': "d", 'ð': "d", 'ħ': "h", 'ł': "l", 'ŧ': "t", 'ı': "i",
}

// Fold brings a decoded text into the form in which subjects and authors are
// stored and compared: in lower case, without accents, with ligatures and
// full-width letters as plain ones, and with one blank for each run of blanks
// and control characters. The words of a search must be folded too. The
// result is valid UTF-8 without control characters; a run of bytes that
// were not valid becomes one U+FFFD.
//
// Marks that make another letter and are no accent stay, such as those for the
// voiced sounds of Japanese and the vowels of Thai. An umlaut only loses its
// dots: "Grüße" is "grusse" and not "gruesse".
//
// The result has at most limit bytes. Fold reads no more than four times as
// many of the text, so a hostile header costs little. No normal text becomes
// that much shorter.
func Fold(text string, limit int) string {
	text = cut(text, limit*4)
	if folded, ok := foldASCII(text); ok {
		return strings.TrimSuffix(cut(folded, limit), " ")
	}
	var out strings.Builder
	out.Grow(len(text))
	for _, r := range norm.NFKD.String(strings.ToValidUTF8(text, "\ufffd")) {
		switch {
		case r != '\u3099' && r != '\u309a' && unicode.Is(unicode.Inherited, r), unicode.Is(unicode.Cf, r):
			// An accent, or a character that is not seen.
		case unicode.IsSpace(r), unicode.IsControl(r):
			out.WriteByte(' ')
		default:
			r = unicode.ToLower(r)
			if plain, found := foldedLetters[r]; found {
				out.WriteString(plain)
				continue
			}
			// Some letters have two small forms, such as the Greek sigma.
			out.WriteRune(unicode.ToLower(unicode.ToUpper(r)))
		}
	}
	// Korean syllables and voiced Japanese sounds become one character again.
	folded := strings.Join(strings.Fields(norm.NFC.String(out.String())), " ")
	return strings.TrimSuffix(cut(folded, limit), " ")
}

// foldASCII folds a text that is all ASCII, as most are. ok is false for
// others.
func foldASCII(text string) (folded string, ok bool) {
	out := make([]byte, 0, len(text))
	for i := range len(text) {
		c := text[i]
		switch {
		case c >= utf8.RuneSelf:
			return "", false
		case c <= ' ' || c == 0x7f:
			if len(out) == 0 || out[len(out)-1] == ' ' {
				continue
			}
			c = ' '
		case 'A' <= c && c <= 'Z':
			c += 'a' - 'A'
		}
		out = append(out, c)
	}
	return strings.TrimSuffix(string(out), " "), true
}

// cut returns at most limit bytes of a text, and no part of a character.
func cut(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}
