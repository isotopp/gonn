package articletext

import (
	"bytes"
	"iter"
	"strings"
)

// role is what becomes of an entity in the result.
type role int

const (
	roleText       role = iota // shown as text
	roleHTML                   // shown as text made from HTML
	roleAttachment             // offered as a file
	roleMultipart              // its children are shown
	roleMessage                // its child is shown as an article
)

// entity is an article or a body part, a node in the tree that MIME makes
// of an article. Bodies are parts of the raw article and still encoded.
type entity struct {
	// number counts the entities in the order of the article from 1, so it
	// is the same for each reading of the article.
	number      int
	role        role
	header      header
	mediaType   string
	contentType parameters
	disposition parameters
	encoding    string
	body        []byte
	children    []*entity
	// plainness says how well the entity serves as the plain form of a
	// text, for multipart/alternative.
	plainness int
}

// Values of entity.plainness.
const (
	plainnessNone = iota
	plainnessOther
	plainnessHTML
	plainnessPlain
)

// parse reads an entity and those in it. An entity without a usable type is
// of defaultType.
func (d *decoder) parse(raw []byte, defaultType string, depth int) *entity {
	d.entities++
	e := &entity{number: d.entities}
	e.header, e.body = splitHeader(raw)
	e.contentType = parseParameters(e.header.get("Content-Type"))
	e.disposition = parseParameters(e.header.get("Content-Disposition"))
	e.encoding = parseParameters(e.header.get("Content-Transfer-Encoding")).value
	e.mediaType = e.contentType.value
	switch {
	case e.mediaType == "":
		e.mediaType = defaultType
	case e.mediaType == "text":
		e.mediaType = "text/plain" // before MIME, RFC 1049
	case !validMediaType(e.mediaType):
		e.mediaType = "text/plain"
		if e.disposition.value == "attachment" {
			e.mediaType = unknownType
		}
	}
	e.role = e.leafRole()

	kind, subtype, _ := strings.Cut(e.mediaType, "/")
	isMessage := e.role == roleAttachment && kind == "message" &&
		(subtype == "rfc822" || subtype == "news" || subtype == "global") && isIdentity(e.encoding)
	if kind != "multipart" && !isMessage {
		return e
	}
	if depth >= maxDepth {
		d.cut(LimitDepth)
		e.role = roleAttachment
		return e
	}
	if isMessage {
		if d.entities > maxParts {
			d.cut(LimitParts)
			return e
		}
		e.role = roleMessage
		e.children = []*entity{d.parse(e.body, "text/plain", depth+1)}
		return e
	}

	defaultType = "text/plain"
	if subtype == "digest" {
		defaultType = "message/rfc822"
	}
	boundary, _ := e.contentType.get("boundary")
	for part := range splitParts(e.body, boundary) {
		if d.entities > maxParts {
			d.cut(LimitParts)
			break
		}
		child := d.parse(part, defaultType, depth+1)
		e.children = append(e.children, child)
		e.plainness = max(e.plainness, child.plainness)
	}
	if len(e.children) > 0 {
		e.role = roleMultipart
	}
	return e
}

// unknownType is the type of content that nothing is known about.
const unknownType = "application/octet-stream"

// leafRole gives the role of an entity as far as it depends on the entity
// alone, and sets its plainness. A multipart is text until parts are found.
func (e *entity) leafRole() role {
	_, hasName := e.contentType.get("name")
	if !hasName {
		_, hasName = e.disposition.get("filename")
	}
	switch {
	case strings.HasPrefix(e.mediaType, "multipart/"):
		// The encoding of a multipart is always that of its parts.
		e.encoding = ""
		return roleText
	case !isKnownEncoding(e.encoding):
		e.mediaType = unknownType // RFC 2045 section 6.4
		return roleAttachment
	case e.mediaType == "message/partial":
		return roleText
	case e.disposition.value == "attachment":
		return roleAttachment
	case e.mediaType == "text/plain":
		if len(bytes.TrimSpace(e.body)) > 0 {
			e.plainness = plainnessPlain
		}
		return roleText
	case e.mediaType == "text/html":
		e.plainness = plainnessHTML
		return roleHTML
	case strings.HasPrefix(e.mediaType, "text/") && !hasName:
		// RFC 2046 section 4.1.4. With a name it is a file, such as a patch.
		e.plainness = plainnessOther
		return roleText
	}
	return roleAttachment
}

// validMediaType reports whether a type has the syntax of RFC 2045 and a
// usual length, so that it can be used in a header field.
func validMediaType(mediaType string) bool {
	kind, subtype, _ := strings.Cut(mediaType, "/")
	for _, token := range []string{kind, subtype} {
		if token == "" || len(token) > 127 || strings.ContainsFunc(token, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < '0' || r > '9') && !strings.ContainsRune("!#$&-^_.+", r)
		}) {
			return false
		}
	}
	return true
}

// splitParts gives the body parts of a multipart body (RFC 2046 section
// 5.1.1). The last one may lack its boundary.
func splitParts(body, boundary []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		boundary = bytes.TrimRight(boundary, " \t")
		if len(boundary) == 0 {
			return
		}
		start := -1 // of the part that is being read
		for at := 0; at < len(body); {
			line := body[at:]
			if end := bytes.IndexByte(line, '\n'); end >= 0 {
				line = line[:end+1]
			}
			delimiter, last := isDelimiter(line, boundary)
			if delimiter {
				if start >= 0 && !yield(trimLineEnd(body[start:at])) {
					return
				}
				start = at + len(line)
			}
			if last {
				return
			}
			at += len(line)
		}
		if start >= 0 {
			yield(trimLineEnd(body[start:]))
		}
	}
}

// isDelimiter reports whether a line is a boundary, and the last one.
func isDelimiter(line, boundary []byte) (delimiter, last bool) {
	rest, found := bytes.CutPrefix(line, []byte("--"))
	if !found {
		return false, false
	}
	if rest, found = bytes.CutPrefix(rest, boundary); !found {
		return false, false
	}
	rest, last = bytes.CutPrefix(rest, []byte("--"))
	delimiter = len(bytes.TrimRight(rest, " \t\r\n")) == 0
	return delimiter, delimiter && last
}

// trimLineEnd takes one line end from the end of s.
func trimLineEnd(s []byte) []byte {
	return bytes.TrimSuffix(bytes.TrimSuffix(s, []byte("\n")), []byte("\r"))
}

// find gives the entity with a number, or nil.
func (e *entity) find(number int) *entity {
	if e.number == number {
		return e
	}
	for _, child := range e.children {
		if found := child.find(number); found != nil {
			return found
		}
	}
	return nil
}

// show adds an entity to the result.
func (d *decoder) show(e *entity) {
	switch e.role {
	case roleText, roleHTML:
		content := unpacked{limit: maxText}
		if !content.unpack(e.body, e.encoding) {
			d.cut(LimitText)
			content.content = trimPartialRune(content.content)
		}
		if e.role == roleHTML {
			d.htmlText(content.content, e.contentType)
		} else {
			d.plainText(content.content, e.contentType)
		}
	case roleAttachment:
		d.add(d.attachment(e))
	case roleMessage:
		outer := d.parts
		d.parts = []Part{}
		message := e.children[0]
		headers := d.headers(message.header)
		d.show(message)
		inner := d.parts
		d.parts = outer
		d.add(Part{Kind: KindArticle, Headers: headers, Parts: inner})
	case roleMultipart:
		d.showMultipart(e)
	}
}

// showMultipart adds the parts of a multipart entity.
func (d *decoder) showMultipart(e *entity) {
	switch e.mediaType {
	case "multipart/alternative":
		best := e.plainest()
		for _, child := range e.children {
			if child == best {
				d.show(child)
			} else {
				d.showAttachments(child)
			}
		}
	case "multipart/signed":
		outer := d.signed
		d.signed = true
		d.show(e.children[0])
		d.signed = outer
		for _, child := range e.children[1:] {
			d.show(child)
		}
	default:
		for _, child := range e.children {
			d.show(child)
		}
	}
}

// plainest gives the best form of a multipart/alternative, which is the plainest
// child, and of these the last.
func (e *entity) plainest() *entity {
	best := e.children[0]
	for _, child := range e.children {
		if child.plainness >= best.plainness {
			best = child
		}
	}
	return best
}

// showAttachments adds the attachments in an entity that is not shown.
func (d *decoder) showAttachments(e *entity) {
	if e.role == roleAttachment {
		d.show(e)
	}
	for _, child := range e.children {
		d.showAttachments(child)
	}
}

// attachment describes an entity that is an attachment.
func (d *decoder) attachment(e *entity) Part {
	content := unpacked{limit: len(e.body), discard: true}
	content.unpack(e.body, e.encoding)
	name := d.fileName(e)
	return Part{
		Kind:   KindAttachment,
		Number: e.number,
		Name:   name,
		Type:   e.mediaType,
		Size:   content.size,
		Bidi:   hasBidi(name),
	}
}

// fileName gives the name of an attachment without its directories (RFC
// 2183 section 2.3), or nothing if it has no usable one.
func (d *decoder) fileName(e *entity) string {
	name := d.parameterText(e.disposition, "filename")
	if name == "" {
		name = d.parameterText(e.contentType, "name")
	}
	name = strings.TrimSpace(name[strings.LastIndexAny(name, `/\`)+1:])
	if name == "." || name == ".." {
		return ""
	}
	return truncate(name, maxName)
}
