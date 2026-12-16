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
		if name == "a" {
			// A link also ends where the next one starts.
			w.endLink()
			if !end {
				w.address = linkAddress(s.href)
			}
		}
		if name == "pre" {
			// A line end right after the tag is no content.
			s.rest = strings.TrimPrefix(s.rest, "\n")
		}
	}
	w.endLink()
	w.breakLine()
	w.blocks.end()
}

// htmlScanner reads tags from a text. Each character is looked at a fixed
// number of times at most: when a search fails, the scanner remembers that
// it would fail again.
type htmlScanner struct {
	rest string
	// href is the first attribute of that name in the last tag, still
	// escaped.
	href string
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
	s.href = ""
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

	nameEnd := s.until(at, " \t\n/>")
	name = s.rest[at:nameEnd]
	tagEnd := s.attributes(nameEnd)
	if tagEnd == len(s.rest) {
		s.href = "" // it may be cut off
	}
	s.skip(tagEnd)
	return strings.ToLower(name), end, true
}

// attributes reads the attributes of a tag from a place on, and gives the
// place of the ">" that ends it.
func (s *htmlScanner) attributes(at int) int {
	hasHref := false
	for at < len(s.rest) && s.rest[at] != '>' {
		if isBlank(s.rest[at]) || s.rest[at] == '/' {
			at++
			continue
		}
		// A "=" where a name should start belongs to the name.
		end := s.until(at+1, " \t\n/>=")
		name := s.rest[at:end]
		at = s.skipBlanks(end)
		value := ""
		if at < len(s.rest) && s.rest[at] == '=' {
			value, at = s.value(s.skipBlanks(at + 1))
		}
		if !hasHref && strings.EqualFold(name, "href") {
			s.href, hasHref = value, true
		}
	}
	return at
}

// value reads the value of an attribute at a place, and gives the place
// behind it. A quotation mark without its other is a part of the value.
func (s *htmlScanner) value(at int) (value string, next int) {
	if at < len(s.rest) && (s.rest[at] == '"' || s.rest[at] == '\'') {
		if closing := s.find(s.rest[at:at+1], at+1); closing >= 0 {
			return s.rest[at+1 : closing], closing + 1
		}
	}
	end := s.until(at, " \t\n>")
	return s.rest[at:end], end
}

// until gives the place of the first of some characters from a place on, or
// the end of the text.
func (s *htmlScanner) until(at int, characters string) int {
	if at < len(s.rest) {
		if i := strings.IndexAny(s.rest[at:], characters); i >= 0 {
			return at + i
		}
	}
	return len(s.rest)
}

// skipBlanks gives the place of the first character from a place on that is
// no blank.
func (s *htmlScanner) skipBlanks(at int) int {
	for at < len(s.rest) && isBlank(s.rest[at]) {
		at++
	}
	return at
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
	// address is that of the link whose label is being written, and label
	// is its beginning, as much as an address can have.
	address string
	label   strings.Builder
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
				w.put(' ')
			}
			w.blank = false
			w.put(c)
		default:
			w.blank = true
		}
	}
}

// put adds a byte to the line, and to the label of a link.
func (w *htmlWriter) put(c byte) {
	w.line.WriteByte(c)
	w.addLabel(c)
}

// addLabel adds a byte to the label if it is in a link.
func (w *htmlWriter) addLabel(c byte) {
	if w.address != "" && w.label.Len() <= 2*maxAddress {
		w.label.WriteByte(c)
	}
}

// endLink writes the address of a link behind its label, unless the label
// shows it already.
func (w *htmlWriter) endLink() {
	if w.address != "" && !isLabelOf(w.label.String(), w.address) {
		if w.line.Len() > 0 {
			w.line.WriteByte(' ')
		}
		w.line.WriteString("<" + w.address + ">")
	}
	w.address = ""
	w.label.Reset()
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
	w.addLabel('\n')
	w.line.Reset()
	w.blank = false
}
