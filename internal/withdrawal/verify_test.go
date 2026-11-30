package withdrawal_test

import (
	"testing"

	"gonn/internal/withdrawal"
)

func TestRFC8315KeyAndNestedComments(t *testing.T) {
	// RFC 8315 §5.1 supplies this independent lock/key test vector.
	const lock = "sha256:s/pmK/3grrz++29ce2/mQydzJuc7iqHn1nqcJiQTPMc="
	const key = "SHA256:qv1VXHYiCGjkX/N1nhfYKcAeUn8bCVhrWhoKuBSnpMA="
	if !withdrawal.Matches("future:aaa (ignored (nested) text) "+key, "future:bbb(comment)"+lock) {
		t.Fatal("failed to match the RFC key and lock in a multi-value header")
	}
	if withdrawal.Matches("future:aaa", "future:bbb") {
		t.Fatal("unsupported key matched an unsupported lock")
	}
}
