// Package pgpcontrol checks the PGP signatures of group control messages. It
// rebuilds the signed text from the X-PGP-Sig header as INN's pgpverify does,
// and checks it by RFC 4880 with the cryptography of Go's standard library.
//
// It says which key signed an article and when, and reads public keys and
// keyrings. Which groups a key is good for is in
// internal/controlkeys, and what a message may do is up to the caller.
package pgpcontrol

import (
	"errors"
	"strings"
	"time"
)

// Outcome is what a check found.
type Outcome uint8

const (
	// Unchecked means that the signature could not be judged: it leaves out
	// Message-ID or Date, it was made with a method that gonn does not have, or
	// its key cannot be used.
	// It is the zero value, so that a forgotten result is not a good one.
	Unchecked Outcome = iota
	// Unsigned means that the article has no X-PGP-Sig header.
	Unsigned
	// UnknownKey means that the keyring does not have the key.
	UnknownKey
	// Bad means that the signature does not fit the article, that X-PGP-Sig
	// or a signed header is malformed or repeated, that Control is not
	// signed, that the signature is past its date, or that its key is revoked.
	Bad
	// Good means that the key signed the article, its Control, Message-ID and
	// Date headers included.
	Good
)

// String returns the outcome in the words of the review list.
func (o Outcome) String() string {
	switch o {
	case Unsigned:
		return "unsigned"
	case UnknownKey:
		return "unknown key"
	case Bad:
		return "bad signature"
	case Good:
		return "good signature"
	default:
		return "cannot be checked"
	}
}

// Result is the answer of a check.
type Result struct {
	Outcome Outcome
	// Fingerprint is the full fingerprint of the primary key, in upper case,
	// and SignedAt the time that the signer's program put into the signature.
	// Only a good signature has them.
	Fingerprint string
	SignedAt    time.Time
	// KeyExpired is whether the key of a good signature is past its date. The
	// signature counts all the same.
	KeyExpired bool
	// Reason explains an outcome other than Good, for the log and the
	// operator: one line of printable ASCII.
	Reason string
}

// refused is the result for an article with the error err of signedMessage.
func refused(err error) Result {
	outcome := Bad
	switch {
	case errors.Is(err, errUnsigned):
		outcome = Unsigned
	case errors.Is(err, errNotCovered):
		outcome = Unchecked
	case errors.Is(err, errOtherAlgorithm):
		outcome = UnknownKey
	}
	return Result{Outcome: outcome, Reason: err.Error()}
}

// printable makes a short line of printable ASCII from words that may be from
// a stranger.
func printable(s string) string {
	const most = 200
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return '?'
		}
		return r
	}, s)
	return s[:min(len(s), most)]
}
