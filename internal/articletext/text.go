package articletext

import "bytes"

// Text returns the text of an article for a program: the texts of the body with
// their transfer encodings and character sets undone, one after the other, each
// line ended by a line feed. HTML becomes plain text, attachments are left out, and
// of a multipart/alternative only the form that Decode shows is there. Quoted lines
// begin with ">".
//
// Only the first limit bytes of the body are read, and the result has at most
// limit bytes. It is valid UTF-8 without control characters but line feeds and
// tabs. Text is much faster than Decode, which also decodes the header.
func Text(raw []byte, limit int) string {
	w, root := newTextWriter(nil, raw, limit)
	w.shown(root)
	return string(w.text())
}

// AppendTexts appends to dst what Text returns, and then the forms of the text that
// a reader does not see, such as the HTML behind a plain text. Those begin at
// others. The limit holds for both together.
func AppendTexts(dst, raw []byte, limit int) (texts []byte, others int) {
	w, root := newTextWriter(dst, raw, limit)
	w.shown(root)
	others = len(w.text())
	w.others(root)
	return w.text(), others
}

// textWriter collects the texts of an article in out, up to the length end.
type textWriter struct {
	decoder
	out []byte
	end int
}

func newTextWriter(dst, raw []byte, limit int) (*textWriter, *entity) {
	if _, body := splitHeader(raw); len(body) > limit {
		raw = trimPartialRune(raw[:len(raw)-len(body)+limit])
	}
	w := &textWriter{out: dst, end: len(dst) + limit}
	return w, w.parse(raw, "text/plain", 0)
}

// text returns what was collected, without what goes beyond the limit.
func (w *textWriter) text() []byte {
	if len(w.out) > w.end {
		w.out = trimPartialRune(w.out[:w.end])
	}
	return w.out
}

// shown adds the texts of an entity that Decode shows.
func (w *textWriter) shown(e *entity) {
	switch e.role {
	case roleText, roleHTML:
		w.leaf(e)
	case roleMultipart:
		if e.mediaType == "multipart/alternative" {
			w.shown(e.plainest())
			return
		}
		for _, child := range e.children {
			w.shown(child)
		}
	case roleMessage:
		w.shown(e.children[0])
	case roleAttachment:
	}
}

// others adds the texts of an entity that shown leaves out.
func (w *textWriter) others(e *entity) {
	var plainest *entity
	if e.role == roleMultipart && e.mediaType == "multipart/alternative" {
		plainest = e.plainest()
	}
	for _, child := range e.children {
		if plainest != nil && child != plainest {
			w.shown(child)
		}
		w.others(child)
	}
}

// leaf adds the text of an entity that has no others in it.
func (w *textWriter) leaf(e *entity) {
	room := w.end - len(w.out)
	if room <= 0 {
		return
	}
	content := unpacked{limit: maxText}
	content.unpack(e.body, e.encoding)
	if e.role == roleHTML {
		w.textLeft = room
		w.htmlText(content.content, e.contentType)
		for _, part := range w.parts {
			for line := range splitLines(part.Text) {
				if part.Kind == KindQuote {
					w.out = append(w.out, "> "...)
				}
				w.out = append(append(w.out, line...), '\n')
			}
		}
		w.parts = nil
		return
	}
	charset, _ := e.contentType.get("charset")
	decoded, _ := w.decodeCharset(content.content, w.line(charset))
	before := len(w.out)
	w.out, _ = appendClean(w.out, bytes.TrimPrefix(decoded, []byte("\uFEFF")), room)
	if size := len(w.out); size > before && w.out[size-1] != '\n' {
		w.out = append(w.out, '\n')
	}
}
