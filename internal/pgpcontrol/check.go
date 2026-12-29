// Package pgpcontrol checks the PGP signatures of group control messages. It
// rebuilds the signed text from the X-PGP-Sig header as INN's pgpverify does
// and has GnuPG 1.4 check it against a keyring.
//
// It says which key signed an article and when, and reads public keys and
// keyrings without the program. Which groups a key is good for is in
// internal/controlkeys, and what a message may do is up to the caller.
package pgpcontrol

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Outcome is what a check found.
type Outcome uint8

const (
	// Unchecked means that the signature could not be judged: the program is
	// missing, took too long or gave an answer that is not understood, or the
	// signature leaves out Message-ID or Date.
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
	// Temporary is set for an Unchecked if the program did not run to its end
	// or the keyring could not be opened, so that the same check may well
	// succeed later. What the article or the answer of the program shows is
	// never temporary.
	Temporary bool
}

// Check checks the signature of an article, given with CRLF line ends and
// without dot-stuffing, against the public keys in the file keyring. It only
// reads that file and writes none. When ctx ends, the result is Unchecked.
func (p Program) Check(ctx context.Context, keyring string, article []byte) Result {
	text, armor, err := signedMessage(article)
	switch {
	case errors.Is(err, errUnsigned):
		return Result{Outcome: Unsigned, Reason: err.Error()}
	case errors.Is(err, errNotCovered):
		return Result{Outcome: Unchecked, Reason: err.Error()}
	case err != nil:
		return Result{Outcome: Bad, Reason: err.Error()}
	}
	// gpg looks up a name without a slash in its home directory. It would
	// create a missing keyring, and answer that it does not know the key.
	if keyring, err = filepath.Abs(keyring); err != nil {
		return failed(err)
	}
	file, err := os.Open(keyring)
	if err != nil {
		return failed(err)
	}
	_ = file.Close()

	answer, err := p.run(ctx, noHome, text, armor,
		"--no-default-keyring", "--keyring", keyring, "--secret-keyring", os.DevNull,
		"--trust-model", "always", "--enable-special-filenames", "--verify", "--", "-&3", "-")
	if err != nil {
		return failed(err)
	}
	return judge(answer)
}

// failed is the result of a check that got no answer, because of err.
func failed(err error) Result {
	lasting := errors.Is(err, errNoProgram) || errors.Is(err, errTooMuchOutput)
	return Result{Outcome: Unchecked, Reason: printable(err.Error()), Temporary: !lasting}
}

// judge reads the answer to --verify. GnuPG ends with exit code 0 and a
// VALIDSIG for a revoked key too; only REVKEYSIG in place of GOODSIG shows it.
// EXPKEYSIG in its place means a good signature by a key past its date. That
// counts as good: the operator decides which keys to use, and not their dates.
// GOODSIG itself has just the short ID and a user ID that anyone can put into a
// key.
func judge(a answer) Result {
	found := map[string][][]string{}
	for line := range strings.Lines(a.status) {
		if words := strings.Fields(line); len(words) > 1 && words[0] == "[GNUPG:]" {
			found[words[1]] = append(found[words[1]], words[2:])
		}
	}
	switch {
	case found["BADSIG"] != nil:
		return Result{Outcome: Bad, Reason: "the signature does not fit the article"}
	case found["REVKEYSIG"] != nil:
		return Result{Outcome: Bad, Reason: "the key is revoked"}
	case found["EXPSIG"] != nil:
		return Result{Outcome: Bad, Reason: "the signature is past its date"}
	case found["NODATA"] != nil:
		return Result{Outcome: Bad, Reason: "X-PGP-Sig has no signature that can be read"}
	case found["NO_PUBKEY"] != nil:
		// The answer is the same if the keyring is damaged.
		if strings.Contains(a.stderr, "keydb_search failed") {
			return Result{Outcome: Unchecked, Reason: "the keyring is damaged"}
		}
		return Result{Outcome: UnknownKey, Reason: printable("no key " + strings.Join(found["NO_PUBKEY"][0], " "))}
	}
	if a.exitCode == 0 && len(found["GOODSIG"])+len(found["EXPKEYSIG"]) == 1 && len(found["VALIDSIG"]) == 1 && found["ERRSIG"] == nil {
		if fingerprint, signedAt, ok := readValidSig(found["VALIDSIG"][0]); ok {
			return Result{Outcome: Good, Fingerprint: fingerprint, SignedAt: signedAt, KeyExpired: found["EXPKEYSIG"] != nil}
		}
	}
	said, _, _ := strings.Cut(strings.TrimSpace(a.stderr), "\n")
	return Result{Outcome: Unchecked,
		Reason: printable(fmt.Sprintf("the answer of the program is not understood, exit code %d: %s", a.exitCode, said))}
}

// readValidSig reads the arguments of VALIDSIG: the fingerprint of the key that
// signed, the day, the time in seconds, five more, the class of the signature,
// and the fingerprint of the primary key. That one names the key in a list of
// keys, also when a subkey signed. The classes 00 and 01 are those for a
// document; others do not sign a text.
func readValidSig(args []string) (fingerprint string, signedAt time.Time, ok bool) {
	if len(args) != 10 || args[8] != "00" && args[8] != "01" {
		return "", time.Time{}, false
	}
	seconds, err := strconv.ParseInt(args[2], 10, 64)
	fingerprint = args[9]
	// A key in the format of PGP 2 has a fingerprint of 32 digits.
	if err != nil || seconds <= 0 || len(fingerprint) != 32 && len(fingerprint) != 40 ||
		strings.Trim(fingerprint, "0123456789ABCDEF") != "" {
		return "", time.Time{}, false
	}
	return fingerprint, time.Unix(seconds, 0).UTC(), true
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
