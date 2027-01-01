// Package articletext turns a stored article into text to show: decoded
// headers and a list of parts. It undoes MIME (RFC 2045 to 2049, 2231 and
// 3676), but reads an article that is not MIME, or wrongly so, as well as
// it can. No article is an error.
//
// Articles come from anybody. The results are limited in size, and the
// time to make them grows with the length of the article only. The text is
// always valid UTF-8, but it is text: a "<" in it is a character, and who
// shows it must not read it as markup.
package articletext

import "slices"

// The limits of a result. What they cut off is in Article.Cut.
const (
	// maxText is the size of all texts together, in bytes.
	maxText = 1 << 20
	// maxParts is the number of body parts, counting those that hold others.
	maxParts = 100
	// maxDepth is how deep multiparts and messages may be inside each other.
	maxDepth = 10
	// maxTextParts is the number of parts that texts are split into. After
	// it, quotations stay in the text with their marks, so nothing is lost.
	maxTextParts = 2000
	// maxLevel is the highest level of a quotation. Further marks stay in
	// the text.
	maxLevel = 100
	// maxHeaders and maxHeaderText are the number of header fields and the
	// size of their values together, with those of articles inside.
	maxHeaders    = 1000
	maxHeaderText = 256 << 10
	// maxName is the length of an attachment's name in bytes, as long as
	// the usual file systems allow.
	maxName = 255
	// maxAddress is the length of a link's address in bytes. A longer one
	// is left out, since a part of an address leads elsewhere.
	maxAddress = 2000
	// maxCharsetName is the length of the name of an unknown character set.
	maxCharsetName = 64
)

// MaxQuoteLevel is how deep the quotations of a post may be. Lines writes deeper
// ones, which other sites send, with that many marks. Eight leave room for a line
// that has marks of its own, such as ">>>>>>> main" of a merge conflict in Git, and
// for one answer to it.
const MaxQuoteLevel = 8

// Article is a decoded article.
type Article struct {
	// Headers holds the header fields in their order in the article.
	Headers []Header `json:"headers"`
	Parts   []Part   `json:"parts"`
	// Cut names each limit that kept something out of the result.
	Cut []Limit `json:"cut,omitempty"`
}

// Header is a header field. Its value is one line.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Bidi is as in Part.
	Bidi bool `json:"bidi,omitempty"`
}

// Kind is the kind of a Part.
type Kind string

const (
	KindText       Kind = "text"
	KindQuote      Kind = "quote"
	KindSignature  Kind = "signature"
	KindAttachment Kind = "attachment"
	// KindArticle is an article inside the article, such as a forwarded one.
	KindArticle Kind = "article"
)

// Limit is a limit of a result.
type Limit string

const (
	LimitText Limit = "text"
	// LimitParts cuts off the body parts after the last allowed one.
	LimitParts Limit = "parts"
	// LimitDepth leaves what is too deep as an attachment.
	LimitDepth Limit = "depth"
	// LimitHeaders cuts off header fields, or the end of a value.
	LimitHeaders Limit = "headers"
)

// Part is a piece of an article's body.
type Part struct {
	Kind Kind `json:"kind"`
	// Level is the level of a quotation, from 1.
	Level int `json:"level,omitempty"`
	// Text holds lines with a line feed between them.
	Text string `json:"text,omitempty"`
	// Bidi says that the text or name has characters that change the
	// direction of writing. Who shows it must keep their effect inside.
	Bidi bool `json:"bidi,omitempty"`
	// UnknownCharset is a character set that the article or the caller
	// named and that is not known. The text was read without it.
	UnknownCharset string `json:"unknownCharset,omitempty"`
	// Signed says that the part was inside a signed one. Nothing checked
	// the signature.
	Signed bool `json:"signed,omitempty"`

	// Number is the number of an attachment, for Attachment. It does not
	// depend on the character set.
	Number int `json:"number,omitempty"`
	// Name is the file name of an attachment as its sender gave it, without
	// directories. It may be empty.
	Name string `json:"name,omitempty"`
	// Type is the media type the sender claims, valid in its syntax.
	Type string `json:"type,omitempty"`
	// Size is the number of bytes of an attachment.
	Size int `json:"size,omitempty"`

	// Headers and Parts are those of an article inside the article.
	Headers []Header `json:"headers,omitempty"`
	Parts   []Part   `json:"parts,omitempty"`
}

// QuoteLevel returns the level of the deepest quotation in the article's own text,
// and 0 if it has none. Signatures, attachments and articles inside do not count.
func (a Article) QuoteLevel() int {
	deepest := 0
	for _, part := range a.Parts {
		deepest = max(deepest, part.Level)
	}
	return deepest
}

// Decode decodes an article, or the header of one. Text that does not say
// its character set, as 8-bit text in a header never does, is read in
// charset. If that is empty, such text is UTF-8 if it is valid as that,
// and Windows-1252 if not.
func Decode(raw []byte, charset string) Article {
	d := decoder{
		charset:        charset,
		textLeft:       maxText,
		headersLeft:    maxHeaders,
		headerTextLeft: maxHeaderText,
		parts:          []Part{},
	}
	root := d.parse(raw, "text/plain", 0)
	headers := d.headers(root.header)
	d.show(root)
	return Article{Headers: headers, Parts: d.parts, Cut: d.limits}
}

// Attachment gives the bytes of an attachment by its number in the result
// of Decode for the same article and character set, and its Part there. ok
// is false if there is none. The bytes may be a part of raw.
func Attachment(raw []byte, charset string, number int) (part Part, content []byte, ok bool) {
	d := decoder{charset: charset}
	e := d.parse(raw, "text/plain", 0).find(number)
	if e == nil || e.role != roleAttachment {
		return Part{}, nil, false
	}
	bytes := unpacked{limit: len(e.body)}
	bytes.unpack(e.body, e.encoding)
	return d.attachment(e), bytes.content, true
}

// decoder makes the result for one article.
type decoder struct {
	charset        string // that the caller names
	entities       int    // read so far
	textLeft       int    // of maxText
	textParts      int    // made so far
	headersLeft    int    // of maxHeaders
	headerTextLeft int    // of maxHeaderText
	signed         bool   // the parts are inside a signed one
	parts          []Part
	limits         []Limit
}

// cut notes that a limit kept something out of the result.
func (d *decoder) cut(limit Limit) {
	if !slices.Contains(d.limits, limit) {
		d.limits = append(d.limits, limit)
	}
}

// add adds a part to the result.
func (d *decoder) add(part Part) {
	part.Signed = d.signed
	d.parts = append(d.parts, part)
}

// headers decodes the fields of a header.
func (d *decoder) headers(fields header) []Header {
	headers := []Header{}
	for name, value := range fields.all() {
		if d.headersLeft == 0 || d.headerTextLeft == 0 {
			d.cut(LimitHeaders)
			break
		}
		// What is longer cannot fit, so it is not worth decoding.
		if value = unfold(value); len(value) > maxHeaderText {
			d.cut(LimitHeaders)
			value = value[:maxHeaderText]
		}
		text := d.fieldValue(name, value)
		if len(text) > d.headerTextLeft {
			d.cut(LimitHeaders)
			text = truncate(text, d.headerTextLeft)
		}
		d.headersLeft--
		d.headerTextLeft -= len(text)
		headers = append(headers, Header{Name: string(name), Value: text, Bidi: hasBidi(text)})
	}
	return headers
}
