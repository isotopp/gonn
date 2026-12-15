package article

import "testing"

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
		parsed, err := Parse([]byte(headers + c.field + "\r\nbody\r\n"))
		if err != nil {
			t.Fatalf("%q: %v", c.field, err)
		}
		if got := parsed.Approved(); got != c.want {
			t.Errorf("%q: approved = %v, want %v", c.field, got, c.want)
		}
	}
}
