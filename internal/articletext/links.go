package articletext

import (
	"html"
	"net/url"
	"strings"
	"unicode"
)

// linkSchemes holds the beginnings of the addresses that are shown. Others
// can run a program, or mean nothing outside their page.
var linkSchemes = []string{"http://", "https://", "mailto:", "news:"}

// linkAddress gives the address in an href attribute as it is shown between
// angle brackets, or nothing for one that is not shown.
func linkAddress(attribute string) string {
	text, _ := cleanText([]byte(unescapeAttribute(attribute)), maxText)
	// As a browser does, take out the line ends and tabs.
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return -1
		}
		return r
	}, text)
	scheme, rest := splitScheme(strings.Trim(text, " "))
	if rest == "" {
		return ""
	}
	address := scheme + escapeAddress(rest)
	if len(address) > maxAddress {
		return ""
	}
	return address
}

// splitScheme splits one of linkSchemes, in lower case, from an address.
func splitScheme(address string) (scheme, rest string) {
	for _, scheme := range linkSchemes {
		if len(address) >= len(scheme) && strings.EqualFold(address[:len(scheme)], scheme) {
			return scheme, address[len(scheme):]
		}
	}
	return "", ""
}

// escapeAddress encodes the characters that could fake the end of an
// address, or that nobody sees: blanks of all kinds, angle brackets, and
// characters that change the direction of writing.
func escapeAddress(address string) string {
	var out strings.Builder
	for _, r := range address {
		if r == ' ' || r == '<' || r == '>' || !unicode.IsPrint(r) {
			out.WriteString(url.PathEscape(string(r)))
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// isLabelOf reports whether a label already shows an address. It may lack
// the scheme and a "/" at the end, and write the host in other case.
func isLabelOf(label, address string) bool {
	label = strings.TrimSpace(label)
	scheme, rest := splitScheme(address)
	if labelScheme, labelRest := splitScheme(label); labelScheme != "" {
		if labelScheme != scheme {
			return false
		}
		label = labelRest
	}
	return comparableAddress(scheme, escapeAddress(label)) == comparableAddress(scheme, rest)
}

// comparableAddress gives an address without its scheme in a form to compare.
func comparableAddress(scheme, rest string) string {
	if scheme == "mailto:" {
		name, host, _ := strings.Cut(rest, "@")
		return name + "@" + strings.ToLower(host)
	}
	if scheme == "news:" {
		return rest
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	return strings.ToLower(rest[:end]) + strings.TrimSuffix(rest[end:], "/")
}

// unescapeAttribute undoes the character references in an attribute. There
// a name without its semicolon is often a parameter of an address, as in
// "?a=1&copy=2", and is not a reference.
func unescapeAttribute(value string) string {
	var out strings.Builder
	for {
		start := strings.IndexByte(value, '&')
		if start < 0 {
			break
		}
		out.WriteString(value[:start])
		value = value[start:]
		end := 1
		for end < len(value) && (isLetter(value[end]) || value[end] >= '0' && value[end] <= '9' || value[end] == '#') {
			end++
		}
		named := end > 1 && value[1] != '#'
		if end < len(value) && value[end] == ';' {
			end++
		} else if named {
			out.WriteString(value[:end])
			value = value[end:]
			continue
		}
		text := html.UnescapeString(value[:end])
		if named && len(text) > 1 && strings.HasSuffix(text, ";") {
			text = value[:end] // only its beginning is a name
		}
		out.WriteString(text)
		value = value[end:]
	}
	out.WriteString(value)
	return out.String()
}
