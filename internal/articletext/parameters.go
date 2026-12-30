package articletext

import (
	"bytes"
	"strconv"
	"strings"
)

// maxParameters is the number of parameters read from a field.
const maxParameters = 100

// parameters is the value of a field such as Content-Type: a value, then
// parameters with names.
type parameters struct {
	value string // in lower case
	list  []parameter
}

type parameter struct {
	name  string // in lower case
	value []byte
}

// parseParameters reads a value after RFC 2045 section 5.1. Blanks and
// comments may be between all elements. Where the syntax is broken it takes
// what is there.
func parseParameters(field []byte) parameters {
	value, rest := nextParameter(field)
	p := parameters{value: strings.ToLower(string(value))}
	for len(rest) > 0 && len(p.list) < maxParameters {
		var name []byte
		// The blanks, comments and semicolons before a name.
		rest = bytes.TrimLeft(skipBlanks(rest), ";")
		name, rest = untilAny(rest, "=;")
		if len(rest) == 0 || rest[0] == ';' {
			continue
		}
		value, rest = nextParameter(rest[1:])
		p.list = append(p.list, parameter{strings.ToLower(string(bytes.TrimSpace(name))), value})
	}
	return p
}

// get gives the value of the first parameter of a name, with the pieces of
// a long value (RFC 2231 section 3) put together.
func (p parameters) get(name string) (value []byte, found bool) {
	value, _, found = p.extended(name)
	if !found {
		value, found = p.exactly(name)
	}
	return value, found
}

// exactly gives the value of the first parameter that has this very name.
func (p parameters) exactly(name string) (value []byte, found bool) {
	for _, parameter := range p.list {
		if parameter.name == name {
			return parameter.value, true
		}
	}
	return nil, false
}

// extended gives a value in the syntax of RFC 2231, and its character set if
// it names one. Such a value goes before one in the old syntax, which is
// there for software that does not know the new one (section 4.1).
func (p parameters) extended(name string) (value []byte, charset string, found bool) {
	if encoded, found := p.exactly(name + "*"); found {
		charset, encoded = splitCharset(encoded)
		return unpercent(encoded), charset, true
	}
	for i := 0; ; i++ {
		piece := name + "*" + strconv.Itoa(i)
		if plain, ok := p.exactly(piece); ok {
			value = append(value, plain...)
		} else if encoded, ok := p.exactly(piece + "*"); ok {
			if i == 0 {
				charset, encoded = splitCharset(encoded)
			}
			value = append(value, unpercent(encoded)...)
		} else {
			return value, charset, i > 0
		}
	}
}

// splitCharset splits the character set and language from a value.
func splitCharset(value []byte) (charset string, rest []byte) {
	pieces := bytes.SplitN(value, []byte("'"), 3)
	if len(pieces) < 3 {
		return "", value
	}
	return string(pieces[0]), pieces[2]
}

// unpercent replaces the codes in a value by their bytes.
func unpercent(value []byte) []byte {
	var decoded []byte
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '%' {
			if code, ok := hexByte(value[i+1:]); ok {
				c = code
				i += 2
			}
		}
		decoded = append(decoded, c)
	}
	return decoded
}

// parameterText decodes the text of a parameter. Many senders use encoded
// words there, although RFC 2047 does not allow them.
func (d *decoder) parameterText(p parameters, name string) string {
	if value, charset, found := p.extended(name); found {
		text, _ := d.toText(value, charset)
		return oneLine(text)
	}
	value, _ := p.exactly(name)
	return d.words(value, syntaxText)
}

// nextParameter reads a value, as a word or in quotation marks, and gives
// what follows its semicolon.
func nextParameter(field []byte) (value, rest []byte) {
	field = skipBlanks(field)
	if len(field) == 0 || field[0] != '"' {
		// A word has no blanks, but senders forget the quotation marks.
		value, rest = untilAny(field, ";(")
		_, rest = untilAny(skipBlanks(rest), ";")
		return bytes.TrimSpace(value), bytes.TrimPrefix(rest, []byte(";"))
	}
	i := 1
	for ; i < len(field) && field[i] != '"'; i++ {
		if field[i] == '\\' && i+1 < len(field) {
			i++
		}
		value = append(value, field[i])
	}
	_, rest = untilAny(skipBlanks(field[min(i+1, len(field)):]), ";")
	return value, bytes.TrimPrefix(rest, []byte(";"))
}

// untilAny splits s before the first of some characters.
func untilAny(s []byte, characters string) (before, rest []byte) {
	if i := bytes.IndexAny(s, characters); i >= 0 {
		return s[:i], s[i:]
	}
	return s, nil
}

// skipBlanks skips blanks and comments (RFC 5322 section 3.2.2).
func skipBlanks(s []byte) []byte {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == '\\' && depth > 0:
			i++
		case c != ' ' && c != '\t' && depth == 0:
			return s[i:]
		}
	}
	return nil
}

// Parameters reads an unfolded field such as Injection-Info: a value, which it
// returns in lower case, then parameters with names. parameter returns the first
// one of a name, which is in lower case, and nothing if there is none.
func Parameters(field []byte) (value string, parameter func(name string) string) {
	p := parseParameters(field)
	return p.value, func(name string) string {
		value, _ := p.exactly(name)
		return string(value)
	}
}
