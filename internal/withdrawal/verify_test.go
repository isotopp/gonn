package withdrawal_test

import (
	"testing"

	"gonn/internal/withdrawal"
)

func TestRFC8315KeyAndNestedComments(t *testing.T) {
	// RFC 8315 §5.1 supplies this independent lock/key test vector.
	const lock = "sha256:s/pmK/3grrz++29ce2/mQydzJuc7iqHn1nqcJiQTPMc="
	const key = "SHA256:qv1VXHYiCGjkX/N1nhfYKcAeUn8bCVhrWhoKuBSnpMA="
	if !withdrawal.Authorized([]string{"local.one"}, "future:aaa (ignored (nested) text) "+key,
		[]string{"local.two"}, "future:bbb(comment)"+lock, true) {
		t.Fatal("failed to match the RFC key and lock in a multi-value header")
	}
	if withdrawal.Authorized([]string{"local.same"}, "", []string{"local.same"}, "future:bbb", true) {
		t.Fatal("unsupported lock fell back to unlocked group matching")
	}
}
