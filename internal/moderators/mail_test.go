package moderators_test

import (
	"bytes"
	"mime"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"gonn/internal/groups"
	"gonn/internal/moderators"
)

// The header of a wrapped mail is gonn's own: one line for each field, no
// raw 8-bit and nothing from the post but a checked form of its subject
// (RFC 5537 §4.1, RFC 2047).
func TestWrappedMailHeader(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	group := groups.Group{Name: "local.test", Moderated: true}
	for _, test := range []struct{ name, subject, want string }{
		{"ASCII", "Hello there", "Hello there"},
		{"UTF-8", "Grüße", "Grüße"},
		{"Latin-1", "Gr\xfc\xdfe", "Gr?e"},
		{"encoded", "=?iso-8859-1?q?Gr=FC=DFe?=", "Grüße"},
		{"unknown charset", "=?x-none?q?a?=", "=?x-none?q?a?="},
		{"encoded line break", "=?utf-8?q?a=0D=0ABcc:_b@example.net?=", "a\r\nBcc: b@example.net"},
		{"long", strings.Repeat("ü", 500), strings.Repeat("ü", 100) + "..."},
		{"empty", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			text := moderators.Mail(group, "news@site.example", "mod@example.net", []byte("From: a\r\n\r\nx\r\n"),
				textproto.MIMEHeader{"Subject": {test.subject}}, now)
			if bytes.ContainsFunc(text, func(r rune) bool { return r > '~' }) {
				t.Errorf("8-bit bytes in\n%s", text)
			}
			for line := range strings.SplitSeq(string(text), "\r\n") {
				if len(line) > 78 {
					t.Errorf("line of %d bytes: %q", len(line), line)
				}
			}
			message, err := mail.ReadMessage(bytes.NewReader(text))
			if err != nil {
				t.Fatal(err)
			}
			subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
			if want := strings.TrimSpace("Post to local.test: " + test.want); test.name != "unknown charset" && (err != nil || subject != want) {
				t.Errorf("subject %q, %v; want %q", subject, err, want)
			}
			if len(message.Header) != 8 || message.Header.Get("From") != "news@site.example" || message.Header.Get("To") != "mod@example.net" ||
				message.Header.Get("Date") != "Tue, 15 Dec 2026 12:00:00 +0000" || !strings.HasSuffix(message.Header.Get("Message-Id"), "@site.example>") {
				t.Errorf("header %q", message.Header)
			}
		})
	}
}
