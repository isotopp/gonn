// Package withdrawal verifies Cancel-Key and Cancel-Lock authentication.
package withdrawal

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"strings"
)

// Matches reports whether any supported key in the Cancel-Key headers of a request
// matches one in the Cancel-Lock headers of an article. An article should have one
// header, and some have more.
func Matches(keys, locks []string) bool {
	availableLocks := make(map[string]bool)
	for _, lock := range allElements(locks) {
		scheme, value, found := strings.Cut(lock, ":")
		if found {
			availableLocks[strings.ToLower(scheme)+":"+value] = true
		}
	}
	for _, key := range allElements(keys) {
		scheme, text, found := strings.Cut(key, ":")
		if !found || !validKeyText(text) {
			continue
		}

		// RFC 8315 hashes the Base64 key text exactly as received.
		scheme = strings.ToLower(scheme)
		var digest []byte
		switch scheme {
		case "sha256":
			sum := sha256.Sum256([]byte(text))
			digest = sum[:]
		case "sha512":
			sum := sha512.Sum512([]byte(text))
			digest = sum[:]
		default:
			continue
		}
		if availableLocks[scheme+":"+base64.StdEncoding.EncodeToString(digest)] {
			return true
		}
	}
	return false
}

func validKeyText(text string) bool {
	return text != "" && strings.IndexFunc(text, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=')
	}) < 0
}

// CancelTarget extracts the Message-ID argument of a cancel control command.
func CancelTarget(control string) string {
	fields := strings.Fields(control)
	if len(fields) == 2 && strings.EqualFold(fields[0], "cancel") {
		return fields[1]
	}
	return ""
}

// allElements reads each header by itself, so that a comment that does not end in
// one hides nothing of the next.
func allElements(values []string) []string {
	var all []string
	for _, value := range values {
		all = append(all, elements(value)...)
	}
	return all
}

// CFWS can contain nested comments and backslash-escaped comment characters.
func elements(value string) []string {
	var text strings.Builder
	depth := 0
	escaped := false
	for _, r := range value {
		if depth == 0 {
			if r == '(' {
				depth++
				text.WriteByte(' ')
			} else {
				text.WriteRune(r)
			}
			continue
		}
		if escaped {
			escaped = false
			continue
		}
		switch r {
		case '\\':
			escaped = true
		case '(':
			depth++
		case ')':
			depth--
		}
	}
	return strings.Fields(text.String())
}
