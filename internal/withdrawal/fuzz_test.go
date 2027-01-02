package withdrawal_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/withdrawal"
)

// FuzzMatches checks that no key opens the lock of a post but the post's own, and
// that nothing around that one takes the match away, unless it is in a comment.
func FuzzMatches(f *testing.F) {
	lock, key := withdrawal.NewPostLock("account", "<a@example.org>")
	own := withdrawal.EncodeKey(key)
	f.Add("sha256:AAAA (comment \\) x)", "sha512:BBBB")
	f.Add("sha1:x sha256:", "SHA256:== ((nested))")
	f.Add("(", ")")
	f.Fuzz(func(t *testing.T, keys, locks string) {
		if withdrawal.Matches([]string{keys}, []string{lock}) {
			t.Errorf("keys %q open the lock %q", keys, lock)
		}
		for _, beside := range []struct{ keys, locks []string }{
			{[]string{own + " " + keys}, []string{lock + " " + locks}},
			{[]string{keys, own}, []string{locks, lock}},
		} {
			if !withdrawal.Matches(beside.keys, beside.locks) {
				t.Errorf("the own key is refused beside %q and %q", keys, locks)
			}
		}
		// What is taken over into a post is read again as the same.
		for _, values := range [][]string{withdrawal.ValidLocks([]string{locks}), withdrawal.ValidKeys([]string{keys})} {
			for _, value := range values {
				if strings.ContainsAny(value, " \t\r\n()") {
					t.Errorf("value %q", value)
				}
			}
		}
		if target := withdrawal.CancelTarget("cancel " + keys); strings.ContainsAny(target, " \t\r\n") {
			t.Errorf("target %q", target)
		}
	})
}
