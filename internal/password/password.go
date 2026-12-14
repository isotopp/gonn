package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"sync/atomic"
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

// verifyHook is called by Verify before each hash; see SetVerifyHook.
var verifyHook atomic.Pointer[func()]

// SetVerifyHook makes Verify call hook before each hash it computes, and
// nil removes it. It is a test seam: the daemon sets it only in a build with
// the gonnfaults tag, whose fault hooks count and slow the hashes. Verify
// calls the hook from many goroutines at once.
func SetVerifyHook(hook func()) {
	if hook == nil {
		verifyHook.Store(nil)
		return
	}
	verifyHook.Store(&hook)
}

// Verify reports whether secret matches verifier. Logins use CheckLogin.
func Verify(verifier, secret string) bool {
	if ValidateSecret(secret) != nil {
		return false
	}
	salt, hash, err := parse(verifier)
	if err != nil {
		return false
	}
	if hook := verifyHook.Load(); hook != nil {
		(*hook)()
	}
	key := argon2.IDKey([]byte(secret), salt, iterations, memoryKiB, threads, keySize)
	return subtle.ConstantTimeCompare(key, hash) == 1
}

// dummyVerifier is what CheckLogin checks a login against when the name
// cannot log in. It has the parameters of every verifier Hash makes, so the
// check costs the same as a real one. Its salt and hash are random bytes,
// not the hash of any secret, and CheckLogin never accepts a match anyway.
var dummyVerifier = newDummyVerifier()

func newDummyVerifier() string {
	salt := make([]byte, saltSize)
	hash := make([]byte, keySize)
	_, _ = rand.Read(salt) // crypto/rand.Read does not fail.
	_, _ = rand.Read(hash)
	encoding := base64.RawStdEncoding
	return prefix + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(hash)
}

// CheckLogin is the password check of every login: reader, inbound peer and
// management. canLogIn says whether the login name has an account that may
// log in, and verifier is that account's verifier. When the name is unknown
// or its account is disabled, CheckLogin checks secret against a dummy
// verifier instead and reports false. Either way an attempt with a valid
// secret costs one hash, so the time a login takes does not tell whether its
// name exists.
func CheckLogin(verifier string, canLogIn bool, secret string) bool {
	if !canLogIn {
		Verify(dummyVerifier, secret)
		return false
	}
	return Verify(verifier, secret)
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
