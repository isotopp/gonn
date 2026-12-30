package main

import (
	"strings"
	"testing"
)

// History does not say why it has a Message-ID without an article, so the answer
// names each cause, also a drop whose hits have left the list.
func TestFateOfAKnownArticleThatIsNotHere(t *testing.T) {
	for _, cause := range []string{"dropped", "rejected", "withdrawn", "gone"} {
		if got := (shownArticle{Known: true}).fate(); !strings.Contains(got, cause) {
			t.Errorf("%q does not name %q", got, cause)
		}
	}
}
