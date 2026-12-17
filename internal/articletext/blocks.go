package articletext

import (
	"iter"
	"strings"
)

// signatureSeparator is the line before a signature. It does not flow (RFC
// 3676 section 4.3).
const signatureSeparator = "-- "

// splitLines gives the lines of a text without their line feeds.
func splitLines(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for text != "" {
			line, rest, _ := strings.Cut(text, "\n")
			if !yield(line) {
				return
			}
			text = rest
		}
	}
}

// splitSignature splits a text at the last separator of a signature.
func splitSignature(text string) (body, signature string) {
	const separator = "\n" + signatureSeparator + "\n"
	if i := strings.LastIndex(text, separator); i >= 0 {
		return text[:i+1], text[i+len(separator):]
	}
	if signature, found := strings.CutPrefix(text, separator[1:]); found {
		return "", signature
	}
	return text, ""
}

// plainText adds a text/plain body part whose transfer encoding is undone.
func (d *decoder) plainText(content []byte, contentType parameters) {
	charset, _ := contentType.get("charset")
	text, unknown := d.toText(content, d.line(charset))
	body, signature := splitSignature(text)
	blocks := blockWriter{d: d, unknownCharset: unknown}
	add := func(text string) {
		for line := range splitLines(text) {
			level := 0
			if !blocks.signature {
				level, line = unquote(line)
			}
			blocks.add(level, line)
		}
	}
	if format, _ := contentType.get("format"); strings.EqualFold(string(format), "flowed") {
		value, _ := contentType.get("delsp")
		delSp := strings.EqualFold(string(value), "yes")
		add = func(text string) { blocks.addFlowed(text, delSp) }
	}
	add(body)
	blocks.end()
	blocks.signature = true
	add(signature)
	blocks.end()
}

// unquote takes the quotation marks from the start of a line. A mark is a
// ">" and at most one blank.
func unquote(line string) (level int, rest string) {
	for level < maxLevel && strings.HasPrefix(line, ">") {
		line = strings.TrimPrefix(line[1:], " ")
		level++
	}
	return level, line
}

// blockWriter collects the lines of a text into parts: those of one level
// of quotation are a part. Blank lines at the start and end of a part are
// left out.
type blockWriter struct {
	d              *decoder
	unknownCharset string // for the first part only
	signature      bool   // the lines are those of a signature
	level          int
	text           strings.Builder
	blanks         int
}

// add adds a line with its level of quotation. In a signature, and after
// too many parts, that is no quotation.
func (w *blockWriter) add(level int, line string) {
	if level > 0 && (w.signature || w.d.textParts >= maxTextParts) {
		line = strings.Repeat(">", level) + " " + line
		level = 0
	}
	if level != w.level {
		w.end()
		w.level = level
	}
	if strings.TrimSpace(line) == "" {
		w.blanks++
		return
	}
	if w.text.Len() > 0 {
		w.write(strings.Repeat("\n", w.blanks+1))
	}
	w.blanks = 0
	w.write(line)
}

// addFlowed adds text in the format of RFC 3676: a line that ends in a
// blank goes on in the next one of the same level. Its quotation marks have
// no blanks between them, and after them a blank is stuffing.
func (w *blockWriter) addFlowed(text string, delSp bool) {
	var paragraph strings.Builder
	level, open := 0, false
	end := func() {
		if open {
			w.add(level, paragraph.String())
			paragraph.Reset()
			open = false
		}
	}
	for line := range splitLines(text) {
		lineLevel := min(len(line)-len(strings.TrimLeft(line, ">")), maxLevel)
		rest := strings.TrimPrefix(line[lineLevel:], " ")
		if lineLevel != level || rest == signatureSeparator {
			end()
		}
		level, open = lineLevel, true
		flows := strings.HasSuffix(rest, " ") && rest != signatureSeparator
		if flows && delSp {
			rest = rest[:len(rest)-1]
		}
		paragraph.WriteString(rest)
		if !flows {
			end()
		}
	}
	end()
}

// write adds text as far as the limit for all texts allows.
func (w *blockWriter) write(text string) {
	if len(text) > w.d.textLeft {
		w.d.cut(LimitText)
		text = truncate(text, w.d.textLeft)
	}
	w.d.textLeft -= len(text)
	w.text.WriteString(text)
}

// end ends the part that is being written.
func (w *blockWriter) end() {
	if text := w.text.String(); text != "" {
		part := Part{Kind: KindText, Text: text, Bidi: hasBidi(text), UnknownCharset: w.unknownCharset}
		switch {
		case w.signature:
			part.Kind = KindSignature
		case w.level > 0:
			part.Kind = KindQuote
			part.Level = w.level
		}
		w.d.add(part)
		w.d.textParts++
		w.unknownCharset = ""
	}
	w.text = strings.Builder{}
	w.blanks = 0
}
