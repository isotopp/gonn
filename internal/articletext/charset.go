package articletext

import (
	"bytes"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// charsetAliases holds character sets that are in use under names that are
// not registered, or that x/text has only as part of a larger set.
var charsetAliases = map[string]encoding.Encoding{
	"big5-hkscs":     traditionalchinese.Big5,
	"cp1250":         charmap.Windows1250,
	"cp1251":         charmap.Windows1251,
	"cp1252":         charmap.Windows1252,
	"cp932":          japanese.ShiftJIS,
	"cp936":          simplifiedchinese.GBK,
	"cp949":          korean.EUCKR,
	"euc-cn":         simplifiedchinese.GBK,
	"gb2312":         simplifiedchinese.GBK,
	"iso-8859-11":    charmap.Windows874,
	"ks_c_5601-1987": korean.EUCKR,
	"tis-620":        charmap.Windows874,
	"utf8":           encoding.Nop,
	"windows-31j":    japanese.ShiftJIS,
	"x-sjis":         japanese.ShiftJIS,
}

// charsetNamed finds a character set. It gives nil for US-ASCII, which says
// nothing about 8-bit text, and encoding.Nop for UTF-8.
func charsetNamed(name string) (set encoding.Encoding, known bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if set, known := charsetAliases[name]; known {
		return set, true
	}
	set, err := ianaindex.MIME.Encoding(name)
	if err != nil || set == nil {
		return nil, false
	}
	if set == charmap.ISO8859_1 {
		// Texts with this label often have the characters of Windows-1252,
		// where ISO 8859-1 has only control characters.
		return charmap.Windows1252, true
	}
	switch registered, _ := ianaindex.MIME.Name(set); registered {
	case "US-ASCII":
		return nil, true
	case "UTF-8":
		return encoding.Nop, true
	}
	return set, true
}

// KnownCharset reports whether Decode can use a character set of this name.
func KnownCharset(name string) bool {
	_, known := charsetNamed(name)
	return known
}

// decodeCharset reads content in the character set its sender declared. An
// empty or unknown one leaves the choice to the caller of Decode, then to
// the content itself. unknown is a name that was not known.
//
// The result is not cleaned yet.
func (d *decoder) decodeCharset(content []byte, declared string) (text []byte, unknown string) {
	var set encoding.Encoding
	for _, name := range []string{declared, d.charset} {
		if name == "" {
			continue
		}
		found, known := charsetNamed(name)
		if !known {
			if unknown == "" {
				unknown = printableName(name)
			}
			continue
		}
		if found != nil {
			set = found
			break
		}
	}
	if set == nil {
		if utf8.Valid(content) {
			return content, unknown
		}
		set = charmap.Windows1252
	}
	if set == encoding.Nop {
		return content, unknown
	}
	// The decoders of x/text replace what they cannot read. An error is not
	// expected, and what was read before it is kept.
	text, _ = io.ReadAll(io.LimitReader(set.NewDecoder().Reader(bytes.NewReader(content)), maxText+1))
	if len(text) > maxText {
		d.cut(LimitText)
		text = trimPartialRune(text)
	}
	return text, unknown
}

// printableName gives the name of an unknown character set in printable
// ASCII and a length to show.
func printableName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r <= ' ' || r > '~' {
			return '?'
		}
		return r
	}, name)
	return name[:min(len(name), maxCharsetName)]
}

// toText reads content as decodeCharset does and gives it as clean text: at
// most maxText bytes of valid UTF-8, each line ended by a line feed, and no
// control characters but that and the tab.
func (d *decoder) toText(content []byte, declared string) (text, unknown string) {
	decoded, unknown := d.decodeCharset(content, declared)
	decoded = bytes.TrimPrefix(decoded, []byte("\uFEFF"))
	text, complete := cleanText(decoded, maxText)
	if !complete {
		d.cut(LimitText)
	}
	return text, unknown
}

// cleanText gives content as valid UTF-8, with line feeds as line ends, and
// without control characters but that and the tab. It stops at limit bytes,
// and reports whether that was enough.
func cleanText(content []byte, limit int) (text string, complete bool) {
	if run := cleanRun(content); run == len(content) && run <= limit {
		return string(content), true
	}
	clean, complete := appendClean(make([]byte, 0, min(len(content), limit)), content, limit)
	return string(clean), complete
}

// cleanRun returns how many bytes at the beginning of content cleanText leaves as
// they are, as far as that is quick to see.
func cleanRun(content []byte) int {
	for i, c := range content {
		if (c < ' ' || c >= 0x7F) && c != '\n' && c != '\t' {
			return i
		}
	}
	return len(content)
}

// appendClean appends to dst what cleanText gives.
func appendClean(dst, content []byte, limit int) (clean []byte, complete bool) {
	end := len(dst) + limit
	for len(content) > 0 {
		// Most characters stay as they are, so they are copied in runs.
		run := cleanRun(content)
		if room := end - len(dst); run > room {
			return append(dst, content[:room]...), false
		}
		dst = append(dst, content[:run]...)
		if content = content[run:]; len(content) == 0 {
			break
		}
		r, size := utf8.DecodeRune(content)
		content = content[size:]
		if r == '\r' {
			if len(content) > 0 && content[0] == '\n' {
				continue
			}
			r = '\n'
		}
		if isControl(r) && r != '\n' && r != '\t' {
			continue
		}
		if len(dst)+utf8.RuneLen(r) > end {
			return dst, false
		}
		dst = utf8.AppendRune(dst, r)
	}
	return dst, true
}

// truncate gives the characters of a text that fit into size bytes.
func truncate(text string, size int) string {
	if len(text) <= size {
		return text
	}
	return string(trimPartialRune([]byte(text[:size])))
}

// trimPartialRune takes an incomplete UTF-8 character from the end of
// content that was cut off there.
func trimPartialRune(content []byte) []byte {
	for i := len(content) - 1; i >= 0 && i > len(content)-utf8.UTFMax; i-- {
		if utf8.RuneStart(content[i]) {
			if !utf8.FullRune(content[i:]) {
				return content[:i]
			}
			break
		}
	}
	return content
}

// isControl reports whether r is a control character of ASCII or of ISO
// 8859.
func isControl(r rune) bool {
	return r < ' ' || r >= 0x7F && r < 0xA0
}

// line gives the content of a header field or parameter as one line of
// clean text.
func (d *decoder) line(content []byte) string {
	text, _ := d.toText(content, "")
	return oneLine(text)
}

// oneLine makes a clean text one line.
func oneLine(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch r {
		case '\t', '\n', '\u2028', '\u2029':
			return ' '
		}
		return r
	}, text))
}

// SafeLine returns text that was decoded already, or never encoded, as one line
// that is safe to show on a terminal, with at most size bytes. Unlike the texts of
// this package it has no characters that change the direction of writing.
func SafeLine(text string, size int) string {
	var clean strings.Builder
	for _, r := range text { // A broken character comes as U+FFFD.
		if r = safe(r); r < 0 {
			continue
		}
		if clean.Len()+utf8.RuneLen(r) > size {
			break
		}
		clean.WriteRune(r)
	}
	return strings.TrimSpace(clean.String())
}

// SafeText is SafeLine for a text of several lines, without a limit: line feeds
// stay, and so do the blanks at the beginning of a line.
func SafeText(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		return safe(r)
	}, text)
}

// safe returns what stands for a character on a terminal, or -1 for nothing.
func safe(r rune) rune {
	switch {
	case unicode.IsSpace(r), r == '\u2028', r == '\u2029':
		return ' '
	case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r):
		return -1
	}
	return r
}

// hasBidi reports whether a text has a character that changes the direction
// of writing: one with the Unicode property Bidi_Control. Letters of scripts
// that are written from right to left do not count.
func hasBidi(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool {
		return r == '\u061C' || r == '\u200E' || r == '\u200F' ||
			r >= '\u202A' && r <= '\u202E' || r >= '\u2066' && r <= '\u2069'
	})
}
