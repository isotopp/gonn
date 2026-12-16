package articletext

import (
	"bytes"
	"strings"
)

// fieldSyntax says where encoded words may be in a field.
type fieldSyntax int

const (
	syntaxText    fieldSyntax = iota // anywhere
	syntaxAddress                    // in names and comments, which must stay apart from addresses
	syntaxProgram                    // nowhere: the field is for programs
)

// fieldSyntaxes holds the fields, in lower case, that are not plain text.
var fieldSyntaxes = map[string]fieldSyntax{
	"approved": syntaxAddress,
	"cc":       syntaxAddress,
	"from":     syntaxAddress,
	"reply-to": syntaxAddress,
	"sender":   syntaxAddress,
	"to":       syntaxAddress,

	"cancel-key":                syntaxProgram,
	"cancel-lock":               syntaxProgram,
	"content-disposition":       syntaxProgram,
	"content-transfer-encoding": syntaxProgram,
	"content-type":              syntaxProgram,
	"control":                   syntaxProgram,
	"date":                      syntaxProgram,
	"distribution":              syntaxProgram,
	"expires":                   syntaxProgram,
	"followup-to":               syntaxProgram,
	"in-reply-to":               syntaxProgram,
	"injection-date":            syntaxProgram,
	"injection-info":            syntaxProgram,
	"lines":                     syntaxProgram,
	"message-id":                syntaxProgram,
	"mime-version":              syntaxProgram,
	"newsgroups":                syntaxProgram,
	"path":                      syntaxProgram,
	"references":                syntaxProgram,
	"supersedes":                syntaxProgram,
	"xref":                      syntaxProgram,
}

// fieldValue decodes the value of a header field.
func (d *decoder) fieldValue(name, value []byte) string {
	syntax := fieldSyntaxes[strings.ToLower(string(name))]
	if syntax == syntaxProgram {
		return d.line(value)
	}
	return d.words(value, syntax)
}

// encodedWord is an encoded word of RFC 2047.
type encodedWord struct {
	charset string
	content []byte
}

// words decodes a value with encoded words. Words that only blanks separate
// are one text, and a character may begin in one and end in the next.
// Encoded words are also taken where RFC 2047 does not allow them, next to
// other characters and in quotation marks, since many senders put them
// there.
func (d *decoder) words(value []byte, syntax fieldSyntax) string {
	var out strings.Builder
	var place addressPlace
	var pending encodedWord
	flush := func() {
		if pending.charset == "" {
			return
		}
		text, _ := d.toText(pending.content, pending.charset)
		if syntax == syntaxAddress {
			text = place.escape(text)
		}
		out.WriteString(text)
		pending = encodedWord{}
	}
	literal := func(content []byte) {
		flush()
		if syntax == syntaxAddress {
			place.advance(content)
		}
		text, _ := d.toText(content, "")
		out.WriteString(text)
	}

	start := 0 // of what is not written yet
	for at := 0; ; {
		next := bytes.Index(value[at:], []byte("=?"))
		if next < 0 {
			break
		}
		at += next
		word, length := readEncodedWord(value[at:])
		if length == 0 {
			at += len("=?")
			continue
		}
		between := value[start:at]
		if pending.charset == "" || len(bytes.TrimSpace(between)) > 0 {
			literal(between)
		}
		if !strings.EqualFold(pending.charset, word.charset) {
			flush()
			pending.charset = word.charset
		}
		pending.content = append(pending.content, word.content...)
		at += length
		start = at
	}
	literal(value[start:])
	return oneLine(out.String())
}

// readEncodedWord reads the encoded word that s starts with. Its length is
// 0 if there is none, or none that can be decoded.
func readEncodedWord(s []byte) (word encodedWord, length int) {
	fields := bytes.SplitN(s, []byte("?"), 5)
	if len(fields) < 5 || len(fields[2]) != 1 || len(fields[4]) == 0 || fields[4][0] != '=' {
		return encodedWord{}, 0
	}
	// RFC 2231 section 5 allows a language after the character set.
	name, _, _ := bytes.Cut(fields[1], []byte("*"))
	word.charset = string(name)
	if _, known := charsetNamed(word.charset); !known {
		return encodedWord{}, 0
	}
	encoded := fields[3]
	switch fields[2][0] {
	case 'B', 'b':
		content := unpacked{limit: len(encoded)}
		content.base64(encoded)
		word.content = content.content
	case 'Q', 'q':
		for i := 0; i < len(encoded); i++ {
			c := encoded[i]
			if c == '_' {
				c = ' '
			} else if decoded, ok := hexByte(encoded[i+1:]); c == '=' && ok {
				c = decoded
				i += 2
			}
			word.content = append(word.content, c)
		}
	default:
		return encodedWord{}, 0
	}
	return word, len(s) - len(fields[4]) + 1
}

// addressPlace is a place in a list of addresses (RFC 5322 section 3.4).
type addressPlace struct {
	quoted   bool
	comments int
	escaped  bool
}

// advance moves the place behind content.
func (p *addressPlace) advance(content []byte) {
	for _, c := range content {
		switch {
		case p.escaped:
			p.escaped = false
		case c == '\\':
			p.escaped = p.quoted || p.comments > 0
		case p.quoted:
			p.quoted = c != '"'
		case c == '(':
			p.comments++
		case c == ')' && p.comments > 0:
			p.comments--
		case c == '"':
			p.quoted = p.comments == 0
		}
	}
}

// escape writes a decoded name so that it stays a name at this place.
// Otherwise a name such as "Boss <boss@example.com>" could pass for the
// address of the sender.
func (p *addressPlace) escape(name string) string {
	switch {
	case p.quoted:
		return escapeAny(name, `"\`)
	case p.comments > 0:
		return escapeAny(name, `()\`)
	case strings.ContainsAny(name, `()<>[]:;@\,"`):
		return `"` + escapeAny(name, `"\`) + `"`
	}
	return name
}

// escapeAny puts a backslash before each of some characters.
func escapeAny(s, characters string) string {
	var out strings.Builder
	for _, r := range s {
		if strings.ContainsRune(characters, r) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String()
}
