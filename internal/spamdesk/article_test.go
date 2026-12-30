package spamdesk

import (
	"strings"
	"testing"
)

// History does not say why it has a Message-ID without an article, so the answer
// names each cause, also a drop whose hits have left the list.
func TestFateOfAKnownArticleThatIsNotHere(t *testing.T) {
	for _, cause := range []string{"dropped", "rejected", "withdrawn", "gone"} {
		if got := (ShownArticle{Known: true}).fate(); !strings.Contains(got, cause) {
			t.Errorf("%q does not name %q", got, cause)
		}
	}
}

// The browser asks for the words before the article is decoded, and the command after.
func TestFatesOfArticles(t *testing.T) {
	t.Parallel()
	here := new(articleContent)
	for want, shown := range map[string]ShownArticle{
		"dropped, with a copy in the group spam":           {Result: "dropped", Known: true, Groups: []string{"spam"}, Article: here},
		"dropped; there is no copy, or not any more":       {Result: "dropped", Known: true},
		"accepted, and is in a, b":                         {Result: "accepted", Known: true, Groups: []string{"a", "b"}, Article: here},
		"accepted, and is in a, but cannot be read":        {Result: "accepted", Known: true, Groups: []string{"a"}, Unreadable: true},
		"accepted, but not here any more":                  {Result: "accepted", Known: true},
		"junk, and is in junk":                             {Result: "junk", Known: true, Groups: []string{"junk"}, Article: here},
		"refused when a reader posted it; no copy is kept": {Result: "refused"},
		"forwarded to the moderator, and not here":         {Result: "forwarded"},
		"rejected after the filter had seen it":            {Result: "rejected"},
		"gonn knows the Message-ID, but has no article: it was dropped, rejected or withdrawn, or is gone": {Known: true},
		"gonn does not know this Message-ID": {},
	} {
		if got := shown.fate(); got != want {
			t.Errorf("%+v: %q; want %q", shown, got, want)
		}
	}
}
