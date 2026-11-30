package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MaxLength  = 1024
	memoryKiB  = 64 * 1024
	iterations = 3
	threads    = 1
	saltSize   = 16
	keySize    = 32
	prefix     = "$argon2id$v=19$m=65536,t=3,p=1$"
)

// ValidateSecret checks the password length and the bytes reserved by the
// line-oriented NNTP authentication exchange.
func ValidateSecret(secret string) error {
	if len(secret) == 0 || len(secret) > MaxLength || !utf8.ValidString(secret) || strings.ContainsAny(secret, "\x00\r\n") {
		return errors.New("password must be 1–1024 bytes of UTF-8 without NUL or line breaks")
	}
	return nil
}

func Hash(secret string) (string, error) {
	if err := ValidateSecret(secret); err != nil {
		return "", err
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(secret), salt, iterations, memoryKiB, threads, keySize)
	encoding := base64.RawStdEncoding
	return prefix + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(hash), nil
}

func ValidateVerifier(verifier string) error {
	_, _, err := parse(verifier)
	return err
}

func Verify(verifier, secret string) bool {
	if ValidateSecret(secret) != nil {
		return false
	}
	salt, hash, err := parse(verifier)
	if err != nil {
		return false
	}
	key := argon2.IDKey([]byte(secret), salt, iterations, memoryKiB, threads, keySize)
	return subtle.ConstantTimeCompare(key, hash) == 1
}

func parse(verifier string) (salt, hash []byte, err error) {
	remainder, ok := strings.CutPrefix(verifier, prefix)
	if !ok {
		return nil, nil, errors.New("unsupported Argon2id verifier format")
	}
	saltPart, hashPart, ok := strings.Cut(remainder, "$")
	encoding := base64.RawStdEncoding.Strict()
	if !ok || len(saltPart) != encoding.EncodedLen(saltSize) || len(hashPart) != encoding.EncodedLen(keySize) {
		return nil, nil, errors.New("invalid Argon2id verifier length")
	}
	salt, err = encoding.DecodeString(saltPart)
	if err != nil || len(salt) != saltSize {
		return nil, nil, errors.New("invalid Argon2id salt")
	}
	hash, err = encoding.DecodeString(hashPart)
	if err != nil || len(hash) != keySize {
		return nil, nil, errors.New("invalid Argon2id hash")
	}
	return salt, hash, nil
}

// ValidUsername reports whether name is a supported login name.
func ValidUsername(name string) bool {
	if len(name) == 0 || len(name) > 255 {
		return false
	}
	for _, ch := range name {
		if ch < '!' || ch > '~' || ch == ':' {
			return false
		}
	}
	return true
}
