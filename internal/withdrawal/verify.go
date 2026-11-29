// Package withdrawal verifies Cancel-Key and Cancel-Lock authentication.
package withdrawal

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"strings"
)

// Authorized requires a matching key for a locked target. Unlocked targets
// require the same complete set of newsgroups.
func Authorized(groups []string, keys string, targetGroups []string, locks string, locked bool) bool {
	if locked {
		return matchingKey(keys, locks)
	}
	if len(groups) != len(targetGroups) {
		return false
	}
	target := make(map[string]bool, len(targetGroups))
	for _, group := range targetGroups {
		target[group] = true
	}
	for _, group := range groups {
		if !target[group] {
			return false
		}
	}
	return true
}

func matchingKey(keys, locks string) bool {
	availableLocks := make(map[string]bool)
	for _, lock := range elements(locks) {
		scheme, value, found := strings.Cut(lock, ":")
		if found {
			availableLocks[strings.ToLower(scheme)+":"+value] = true
		}
	}
	for _, key := range elements(keys) {
		scheme, text, found := strings.Cut(key, ":")
		if !found || text == "" || strings.IndexFunc(text, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=')
		}) >= 0 {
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
