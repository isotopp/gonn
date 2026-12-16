package articletext

import (
	"bytes"
	"html"
	"strings"
)

// htmlBreak is what an HTML element does to the line it is in.
type htmlBreak int

const (
	breakNone      htmlBreak = iota
	breakCell                // a blank
	breakLine                // its own lines
	breakParagraph           // its own lines, with a blank line around them
)

var htmlBreaks = map[string]htmlBreak{
	"td": breakCell, "th": breakCell,

	"article": breakLine, "aside": breakLine, "body": breakLine, "caption": breakLine,
	"center": breakLine, "dd": breakLine, "div": breakLine, "dt": breakLine,
	"footer": breakLine, "form": breakLine, "header": breakLine, "li": breakLine,
	"main": breakLine, "nav": breakLine, "option": breakLine, "section": breakLine,
	"tr": breakLine,

	"address": breakParagraph, "blockquote": breakParagraph, "dl": breakParagraph,
	"fieldset": breakParagraph, "figure": breakParagraph, "h1": breakParagraph,
	"h2": breakParagraph, "h3": breakParagraph, "h4": breakParagraph, "h5": breakParagraph,
	"h6": breakParagraph, "hr": breakParagraph, "ol": breakParagraph, "p": breakParagraph,
	"pre": breakParagraph, "table": breakParagraph, "ul": breakParagraph,
}

// htmlHidden holds the elements whose content is not for reading.
var htmlHidden = map[string]bool{
	"iframe": true, "noembed": true, "noframes": true, "script": true,
	"style": true, "template": true, "title": true,
}

// htmlText adds a text/html body part whose transfer encoding is undone, as
// plain text. It understands just enough HTML for that, and has no need to
// understand it as a browser does: what comes out is never read as HTML.
func (d *decoder) htmlText(content []byte, contentType parameters) {
	charset, _ := contentType.get("charset")
	text, unknown := d.toText(content, d.line(charset))
	w := htmlWriter{d: d, blocks: blockWriter{d: d, unknownCharset: unknown}}
	s := htmlScanner{rest: text}
	for s.rest != "" {
		start := strings.IndexByte(s.rest, '<')
		if start < 0 {
			start = len(s.rest)
		}
		if start > 0 {
			w.text(s.rest[:start])
			s.rest = s.rest[start:]
			continue
		}
		name, end, found := s.tag()
		if !found {
			w.text("<")
			s.rest = s.rest[1:]
			continue
		}
		if htmlHidden[name] {
			if !end {
				s.skipTo(name)
			}
			continue
		}
		w.tag(name, end)
		if name == "pre" {
			// A line end right after the tag is no content.
			s.rest = strings.TrimPrefix(s.rest, "\n")
		}
	}
	w.breakLine()
	w.blocks.end()
}

// htmlScanner reads tags from a text. Each character is looked at a fixed
// number of times at most: when a search fails, the scanner remembers that
// it would fail again.
type htmlScanner struct {
	rest string
	// missing holds strings that are not in rest.
	missing map[string]bool
}

// find gives the place of what in rest from a place on, or -1.
func (s *htmlScanner) find(what string, from int) int {
	if s.missing[what] {
		return -1
	}
	if i := strings.Index(s.rest[from:], what); i >= 0 {
		return from + i
	}
	if s.missing == nil {
		s.missing = map[string]bool{}
	}
	s.missing[what] = true
	return -1
}

// tag reads the tag, comment or declaration that rest starts with, and
// gives the name of a tag in lower case. found is false if there is only a
// "<". A tag that does not end goes to the end of the text.
func (s *htmlScanner) tag() (name string, end, found bool) {
	const comment = "<!--"
	at := len("<")
	switch {
	case strings.HasPrefix(s.rest, comment):
		// The end may share its hyphens with the start, as in "<!-->".
		if i := s.find("-->", len("<!")); i >= 0 {
			s.rest = s.rest[i+len("-->"):]
			return "", false, true
		}
		s.skip(s.find(">", at))
		return "", false, true
	case strings.HasPrefix(s.rest, "<!"), strings.HasPrefix(s.rest, "<?"):
		s.skip(s.find(">", at))
		return "", false, true
	case strings.HasPrefix(s.rest, "</"):
		end = true
		at++
		if at == len(s.rest) || !isLetter(s.rest[at]) {
			s.skip(s.find(">", at))
			return "", false, true
		}
	case len(s.rest) < 2 || !isLetter(s.rest[at]):
		return "", false, false
	}

	length := strings.IndexAny(s.rest[at:], " \t\n/>")
	if length < 0 {
		length = len(s.rest) - at
	}
	name = s.rest[at : at+length]
	// Attributes matter only because a ">" may be inside quotation marks,
	// which follow a "=".
	for at += length; at < len(s.rest) && s.rest[at] != '>'; at++ {
		if s.rest[at] != '=' {
			continue
		}
		for at+1 < len(s.rest) && isBlank(s.rest[at+1]) {
			at++
		}
		if at+1 < len(s.rest) && (s.rest[at+1] == '"' || s.rest[at+1] == '\'') {
			if closing := s.find(s.rest[at+1:at+2], at+2); closing >= 0 {
				at = closing
			}
		}
	}
	s.skip(at)
	return strings.ToLower(name), end, true
}

// skip moves behind the character at a place, or to the end of the text if
// there is none.
func (s *htmlScanner) skip(at int) {
	if at < 0 || at >= len(s.rest) {
		s.rest = ""
		return
	}
	s.rest = s.rest[at+1:]
}

// skipTo moves to the end tag of an element whose content is hidden, or to
// the end of the text if there is none.
func (s *htmlScanner) skipTo(name string) {
	for {
		i := s.find("</", 0)
		if i < 0 {
			s.rest = ""
			return
		}
		s.rest = s.rest[i:]
		after := len("</") + len(name)
		if len(s.rest) <= after {
			s.rest = ""
			return
		}
		if c := s.rest[after]; strings.EqualFold(s.rest[len("</"):after], name) && (c == '>' || c == '/' || isBlank(c)) {
			return
		}
		s.rest = s.rest[len("</"):]
	}
}

func isLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// isBlank reports whether c separates words in HTML.
func isBlank(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n'
}

// htmlWriter makes lines from the text and the tags of HTML.
type htmlWriter struct {
	d      *decoder
	blocks blockWriter
	line   bytes.Buffer
	// blank is a blank that is written only before more text on the line.
	blank bool
	// paragraph is a blank line that is written only before the next line.
	paragraph bool
	level     int // of block quotations
	pre       int // of preformatted elements
}

// text adds text that is still escaped.
func (w *htmlWriter) text(escaped string) {
	// References can stand for any character, also for those that toText
	// removed.
	text, complete := cleanText([]byte(html.UnescapeString(escaped)), maxText)
	if !complete {
		w.d.cut(LimitText)
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case w.pre > 0 && c == '\n':
			w.endLine()
		case w.pre > 0 || !isBlank(c):
			if w.blank && w.line.Len() > 0 {
				w.line.WriteByte(' ')
			}
			w.blank = false
			w.line.WriteByte(c)
		default:
			w.blank = true
		}
	}
}

// tag does what a start or end tag does to the lines.
func (w *htmlWriter) tag(name string, end bool) {
	if name == "br" {
		w.endLine()
		return
	}
	switch htmlBreaks[name] {
	case breakCell:
		w.blank = true
	case breakLine:
		w.breakLine()
	case breakParagraph:
		w.breakLine()
		w.paragraph = true
	}
	step := 1
	if end {
		step = -1
	}
	switch name {
	case "blockquote":
		w.level = min(max(0, w.level+step), maxLevel)
	case "pre":
		w.pre = max(0, w.pre+step)
	case "li":
		if !end {
			w.line.WriteString("-")
			w.blank = true
		}
	}
}

// breakLine ends the line if there is something on it.
func (w *htmlWriter) breakLine() {
	if w.line.Len() > 0 {
		w.endLine()
	}
	w.blank = false
}

// endLine ends the line, also an empty one.
func (w *htmlWriter) endLine() {
	if w.paragraph {
		w.blocks.add(w.level, "")
		w.paragraph = false
	}
	w.blocks.add(w.level, w.line.String())
	w.line.Reset()
	w.blank = false
}
