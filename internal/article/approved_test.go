package article_test

import (
	"testing"

	"gonn/internal/article"
)

// Approved holds a mailbox-list (RFC 5536 §3.2.1), which is RFC 5322 §3.4
// mailboxes without groups.
func TestValidMailboxList(t *testing.T) {
	for value, want := range map[string]bool{
		"mod@example.net":                                 true,
		"The Moderator <mod@example.net>":                 true,
		"mod@example.net, Second <second@example.net>":    true,
		"mod@example.net (on duty; week 50)":              true,
		`"Friends: us;" <mod@example.net>`:                true,
		`"a \"quoted; name" <mod@example.net>`:            true,
		"":                                                false,
		"  ":                                              false,
		"yes":                                             false,
		"mod@example.net second@example.net":              false,
		"mod@example.net, nobody":                         false,
		"Moderators: mod@example.net;":                    false,
		"Moderators: a@example.net, b@example.net;":       false,
		"mod@example.net, Others: second@example.net;":    false,
		`"The; Moderator" <mod@example.net>, M: a@b.net;`: false,
	} {
		if got := article.ValidMailboxList(value); got != want {
			t.Errorf("ValidMailboxList(%q) = %v, want %v", value, got, want)
		}
	}
}
