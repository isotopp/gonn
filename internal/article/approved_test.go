package article_test

import (
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

// Approved holds a mailbox-list (RFC 5536 §3.2.1), which is RFC 5322 §3.4
// mailboxes without groups.
func TestValidMailboxList(t *testing.T) {
	for value, want := range map[string]bool{
		"mod@example.net":                                 true,
		"The Moderator <mod@example.net>":                 true,
		"mod@example.net, Second <second@example.net>":    true,
		"mod@example.net (on duty; week 50)":              true,
		"(Moderator) mod@example.net":                     true,
		"One <a@b.net>, (on (holiday;\\))) Two <c@d.net>": true,
		"(mod@example.net)":                               false,
		"(open mod@example.net":                           false,
		`"not (a comment" <mod@example.net>`:              true,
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
		`"a\"b;c" <mod@example.net>`:                      true,
		"\"J\u00fc\\\"rgen\" <mod@example.net>":           true,
		"mod@[192.0.2.1]":                                 true,
		"mod@[192.0.2.1], second@example.net":             true,
		"mod@[192.0.2.1];":                                false,
		`mod@example.net \`:                               false,
		`\`:                                               false,
		")mod@example.net(":                               false,
		"mod@example.net)":                                false,
		"mod@example(comment)net":                         false,
	} {
		if got := article.ValidMailboxList(value); got != want {
			t.Errorf("ValidMailboxList(%q) = %v, want %v", value, got, want)
		}
	}
}

// RFC 5536 section 3.2.1: the body of Approved is a mailbox list.
func TestApprovedNeedsAMailbox(t *testing.T) {
	const headers = "Path: upstream.example!not-for-mail\r\nFrom: Poster <poster@example.net>\r\n" +
		"Newsgroups: local.test\r\nSubject: Approved test\r\nMessage-ID: <approved@example.net>\r\n" +
		"Date: Tue, 15 Dec 2026 12:00:00 +0000\r\n"
	for _, c := range []struct {
		field string
		want  bool
	}{
		{"", false},
		{"Approved:\r\n", false},
		{"Approved: \r\n", false},
		{"Approved: yes\r\n", false},
		{"Approved: mod@example.net, yes\r\n", false},
		{"Approved: nobody:;\r\n", false},
		{"Approved: mod@example.net\r\n", true},
		{"approved: mod@example.net (The Moderator)\r\n", true},
		{"Approved: One <one@example.net>,\r\n Two <two@example.net>\r\n", true},
	} {
		parsed, err := article.Parse([]byte(headers + c.field + "\r\nbody\r\n"))
		if err != nil {
			t.Fatalf("%q: %v", c.field, err)
		}
		if got := parsed.Approved(); got != c.want {
			t.Errorf("%q: approved = %v, want %v", c.field, got, c.want)
		}
	}
}
