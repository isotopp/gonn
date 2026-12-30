package articletext

import "strings"

// Text returns the text of an article for a program that compares or searches
// it: the texts of the body with their transfer encodings and character sets
// undone, one after the other, each line ended by a line feed. HTML becomes plain
// text, attachments are left out, and of a multipart/alternative only the form
// that Decode shows is there. Quoted lines begin with ">".
//
// Only the first limit bytes of the body are read, and the result has at most
// limit bytes. It is valid UTF-8 without control characters but line feeds and
// tabs. Text is much faster than Decode, which also decodes the header.
func Text(raw []byte, limit int) string {
	if _, body := splitHeader(raw); len(body) > limit {
		raw = trimPartialRune(raw[:len(raw)-len(body)+limit])
	}
	d := decoder{textLeft: limit}
	var out strings.Builder
	d.collect(d.parse(raw, "text/plain", 0), &out)
	return truncate(out.String(), limit)
}

// collect adds the texts of an entity to out.
func (d *decoder) collect(e *entity, out *strings.Builder) {
	switch e.role {
	case roleText, roleHTML:
		if d.textLeft == 0 {
			return
		}
		content := unpacked{limit: maxText}
		content.unpack(e.body, e.encoding)
		if e.role == roleHTML {
			d.htmlText(content.content, e.contentType)
			for _, part := range d.parts {
				for line := range splitLines(part.Text) {
					if part.Kind == KindQuote {
						out.WriteString("> ")
					}
					out.WriteString(line)
					out.WriteByte('\n')
				}
			}
			d.parts = nil
			return
		}
		charset, _ := e.contentType.get("charset")
		text, _ := d.toText(content.content, d.line(charset))
		text = truncate(text, d.textLeft)
		d.textLeft -= len(text)
		out.WriteString(text)
		if text != "" && !strings.HasSuffix(text, "\n") {
			out.WriteByte('\n')
		}
	case roleMultipart:
		if e.mediaType == "multipart/alternative" {
			d.collect(e.plainest(), out)
			return
		}
		for _, child := range e.children {
			d.collect(child, out)
		}
	case roleMessage:
		d.collect(e.children[0], out)
	case roleAttachment:
	}
}
