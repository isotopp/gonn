package withdrawal_test

import (
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/withdrawal"
)

// The hashes of "abc" from FIPS 180, in Base64.
const (
	sha256OfABC = "ungWv48Bz+pBQUDeXa4iI7ADYaOWF3qctBD/YfIAFa0="
	sha512OfABC = "3a81oZNherrMQXNJriBBMRLm+k6JqX6iCp7u5ktV05ohkpkqJ0/BqDa6PCOj/uu9RU1EI2Q86A4qmslPpUyknw=="
)

// A key opens a lock of the same scheme that has its hash (RFC 8315 sections 2
// and 3). Comments, also nested ones, have no part in it.
func TestMatches(t *testing.T) {
	// RFC 8315 §5.1 supplies this independent lock/key test vector.
	const lock = "sha256:s/pmK/3grrz++29ce2/mQydzJuc7iqHn1nqcJiQTPMc="
	const key = "SHA256:qv1VXHYiCGjkX/N1nhfYKcAeUn8bCVhrWhoKuBSnpMA="
	for _, test := range []struct {
		name, keys, locks string
		want              bool
	}{
		{"the pair of the RFC", key, lock, true},
		{"SHA-512", "sha512:abc", "SHA512:" + sha512OfABC, true},
		{"one of several", "future:aaa sha256:abc\t" + key, "future:bbb sha256:" + sha512OfABC + "\t" + lock, true},
		{"after nested comments", "(ignored (nested) text) " + key, "(a (b) \\) c)" + lock + "(d)", true},
		{"a comment ends a key", "sha256:abc(comment)def", "sha256:" + sha256OfABC, true},

		{"key in a comment", "(" + key + ")", lock, false},
		{"key behind a nested comment, inside the outer one", "(outer (inner) " + key + " )", lock, false},
		{"key in the inner comment", "(outer ( " + key + " ) )", lock, false},
		{"key behind an escaped parenthesis", `(\) ` + key + " )", lock, false},
		{"lock in a comment", key, "(outer (inner) " + lock + " )", false},

		{"another key", "sha256:abd", "sha256:" + sha256OfABC, false},
		{"another scheme", "sha512:abc", "sha256:" + sha256OfABC, false},
		{"unknown scheme", "future:aaa", "future:bbb", false},
		{"unknown scheme with the same text", "future:aaa", "future:aaa", false},
		{"no scheme", "abc", sha256OfABC, false},
		{"the lock as its key", lock, lock, false},
		{"no key", "", lock, false},
		{"no lock", key, "", false},
	} {
		if got := withdrawal.Matches([]string{test.keys}, []string{test.locks}); got != test.want {
			t.Errorf("%s: Matches(%q, %q) = %v, want %v", test.name, test.keys, test.locks, got, test.want)
		}
	}
}

// A comment that does not end takes the rest of its own header, and nothing of
// another one.
func TestABrokenHeaderHidesNoOther(t *testing.T) {
	const key, lock = "sha256:abc", "sha256:" + sha256OfABC
	for _, broken := range []string{"sha256:other (open", "(", `sha256:other (\`} {
		for _, test := range []struct{ keys, locks []string }{
			{[]string{key}, []string{broken, lock}},
			{[]string{key}, []string{lock, broken}},
			{[]string{broken, key}, []string{lock}},
			{[]string{broken, key}, []string{broken, lock}},
		} {
			if !withdrawal.Matches(test.keys, test.locks) {
				t.Errorf("Matches(%q, %q) = false", test.keys, test.locks)
			}
		}
	}
}

// RFC 8315 section 6: an old key may have the characters of Base64 in any order. A
// text with another is no key, also if the lock has its hash.
func TestCharactersOfAKey(t *testing.T) {
	check := func(text string, want bool) {
		t.Helper()
		digest := sha256.Sum256([]byte(text))
		key := "sha256:" + text
		if got := withdrawal.Matches([]string{key}, []string{"sha256:" + base64.StdEncoding.EncodeToString(digest[:])}); got != want {
			t.Errorf("Matches with the key %q = %v, want %v", key, got, want)
		}
		if got := slices.Equal(withdrawal.ValidKeys([]string{key}), []string{key}); got != want {
			t.Errorf("ValidKeys keeps %q: %v, want %v", key, got, want)
		}
	}
	for _, text := range []string{"azAZ09+/=", "a", "=a", "+", "/", "="} {
		check(text, true)
	}
	check("", false)
	for _, other := range "!*,-.:;<>@[\\]_`{~\x7f\u00e9" {
		check(string(other)+"a", false)
		check("a"+string(other), false)
	}
}

// The elements that a post keeps, in their order and spelling. A scheme has letters,
// digits, "-" and "/" (RFC 8315 section 2).
func TestValidLocksAndKeys(t *testing.T) {
	const (
		sha256Lock = "sha256:" + sha256OfABC
		sha512Lock = "SHA512:" + sha512OfABC
	)
	badSchemes := " bare :YWJj a.b:YWJj a:b:YWJj a@b:YWJj a[b:YWJj a`b:YWJj a{b:YWJj a+b:YWJj \u00e9:YWJj "
	locks := []string{
		sha512Lock + badSchemes + "azAZ09-/:YWJj",
		"(" + sha256Lock + ") " + sha256Lock + " x: x:YWJj! x:YWJ x:YWJjYW== x:YWJjYR==",
		"sha256:YWJj sha512:YWJj sha512:" + sha256OfABC + " Sha256:" + sha512OfABC,
	}
	if got, want := withdrawal.ValidLocks(locks), []string{sha512Lock, "azAZ09-/:YWJj", sha256Lock}; !slices.Equal(got, want) {
		t.Errorf("ValidLocks = %q, want %q", got, want)
	}
	keys := []string{"SHA256:abc" + badSchemes + "azAZ09-/:YWJj", "(sha256:abd) sha512:abe"}
	if got, want := withdrawal.ValidKeys(keys), []string{"SHA256:abc", "azAZ09-/:YWJj", "sha512:abe"}; !slices.Equal(got, want) {
		t.Errorf("ValidKeys = %q, want %q", got, want)
	}
}

// Two posts of one account have different locks, and each only its own key.
func TestNewPostLock(t *testing.T) {
	lock, key := withdrawal.NewPostLock("account", "<a@example.org>")
	other, otherKey := withdrawal.NewPostLock("account", "<a@example.org>")
	matches := func(key [32]byte) bool {
		return withdrawal.Matches([]string{withdrawal.EncodeKey(key)}, []string{lock})
	}
	if !matches(key) || matches(otherKey) || lock == other {
		t.Errorf("locks %s and %s", lock, other)
	}
	if got := withdrawal.EncodeKey([32]byte{31: 1}); got != "sha256:"+strings.Repeat("A", 42)+"E=" {
		t.Errorf("EncodeKey = %s", got)
	}
}

// RFC 5537 section 5.3: "cancel" and one Message-ID.
func TestCancelTarget(t *testing.T) {
	for control, want := range map[string]string{
		"cancel <a@b.example>": "<a@b.example>", "CANCEL \t<a@b.example> ": "<a@b.example>",
		"": "", "cancel": "", "<a@b.example>": "", "cancel <a@b.example> <c@d.example>": "",
		"newgroup local.test": "", "cancels <a@b.example>": "",
	} {
		if got := withdrawal.CancelTarget(control); got != want {
			t.Errorf("CancelTarget(%q) = %q, want %q", control, got, want)
		}
	}
}
