package withdrawal

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"strings"
)

// NewPostLock creates an RFC 8315 SHA-256 lock for a published Message-ID.
// Derive each key from a fresh per-post secret and keep only the resulting key.
func NewPostLock(accountID, messageID string) (lock string, key [32]byte) {
	var secret [32]byte
	rand.Read(secret[:])
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(accountID))
	mac.Write([]byte{0})
	mac.Write([]byte(messageID))
	key = [32]byte(mac.Sum(nil))
	encoded := base64.StdEncoding.EncodeToString(key[:])
	digest := sha256.Sum256([]byte(encoded))
	return "sha256:" + base64.StdEncoding.EncodeToString(digest[:]), key
}

// ValidLocks extracts valid lock values in their original order and spelling.
func ValidLocks(values []string) []string {
	var valid []string
	for _, value := range values {
		for _, element := range elements(value) {
			scheme, digest, found := strings.Cut(element, ":")
			if !found || !validScheme(scheme) {
				continue
			}
			decoded, err := base64.StdEncoding.Strict().DecodeString(digest)
			if err != nil || len(decoded) == 0 {
				continue
			}
			switch strings.ToLower(scheme) {
			case "sha256":
				if len(decoded) != sha256.Size {
					continue
				}
			case "sha512":
				if len(decoded) != sha512.Size {
					continue
				}
			}
			valid = append(valid, element)
		}
	}
	return valid
}

// EncodeKey formats a site's private withdrawal key for a Cancel-Key field.
func EncodeKey(key [32]byte) string {
	return "sha256:" + base64.StdEncoding.EncodeToString(key[:])
}

// ValidKeys extracts key values, including the legacy key syntax accepted by RFC 8315.
func ValidKeys(values []string) []string {
	var valid []string
	for _, value := range values {
		for _, element := range elements(value) {
			scheme, text, found := strings.Cut(element, ":")
			if found && validScheme(scheme) && validKeyText(text) {
				valid = append(valid, element)
			}
		}
	}
	return valid
}

func validScheme(scheme string) bool {
	return scheme != "" && strings.IndexFunc(scheme, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '/')
	}) < 0
}
