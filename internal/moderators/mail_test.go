package moderators_test

import (
	"bytes"
	"fmt"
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
				textproto.MIMEHeader{"From": {"a@example.org"}, "Subject": {test.subject}}, now)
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
			if len(message.Header) != 9 || message.Header.Get("From") != "news@site.example" || message.Header.Get("To") != "mod@example.net" ||
				message.Header.Get("Date") != "Tue, 15 Dec 2026 12:00:00 +0000" || !strings.HasSuffix(message.Header.Get("Message-Id"), "@site.example>") {
				t.Errorf("header %q", message.Header)
			}
		})
	}
}

// wrapped is the mail for a post with headers to a wrapped group.
func wrapped(t *testing.T, headers textproto.MIMEHeader) *mail.Message {
	t.Helper()
	group := groups.Group{Name: "local.test", Moderated: true}
	text := moderators.Mail(group, "news@site.example", "mod@example.net", []byte("From: a\r\n\r\nx\r\n"), headers, time.Now())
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
		t.Fatalf("%v\n%s", err, text)
	}
	return message
}

// A wrapped mail answers the poster: Reply-To is the post's own if it
// parses, else its From, written from the parsed addresses (US-01).
func TestWrappedMailReplyTo(t *testing.T) {
	t.Parallel()
	alice := "Alice Example <alice@example.org>"
	for _, test := range []struct {
		name    string
		from    string
		replyTo []string
		want    []mail.Address
	}{
		{"the post's Reply-To", alice, []string{"Bob <bob@example.org>"}, []mail.Address{{Name: "Bob", Address: "bob@example.org"}}},
		{"From only", alice, nil, []mail.Address{{Name: "Alice Example", Address: "alice@example.org"}}},
		{"a Reply-To that does not parse", alice, []string{"not an address"}, []mail.Address{{Name: "Alice Example", Address: "alice@example.org"}}},
		{"a quote and a backslash", `"A \"B\" \\ C" <abc@example.org>`, nil, []mail.Address{{Name: `A "B" \ C`, Address: "abc@example.org"}}},
		{"beyond ASCII", "=?utf-8?q?J=C3=BCrgen?= <j@example.org>", nil, []mail.Address{{Name: "Jürgen", Address: "j@example.org"}}},
		{"several addresses", "a@example.org, B <b@example.org>", nil, []mail.Address{{Address: "a@example.org"}, {Name: "B", Address: "b@example.org"}}},
		{"a smuggled field does not parse", alice, []string{"=?utf-8?q?x=0D=0ABcc:_evil@example.net?= <x@example.org>"},
			[]mail.Address{{Name: "Alice Example", Address: "alice@example.org"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			headers := textproto.MIMEHeader{"From": {test.from}, "Subject": {"s"}}
			if test.replyTo != nil {
				headers["Reply-To"] = test.replyTo
			}
			message := wrapped(t, headers)
			if len(message.Header["Bcc"]) != 0 {
				t.Fatalf("a Bcc field: %q", message.Header)
			}
			got, err := message.Header.AddressList("Reply-To")
			if err != nil || len(got) != len(test.want) {
				t.Fatalf("Reply-To %q: %v, %v; want %v", message.Header.Get("Reply-To"), got, err, test.want)
			}
			for i := range got {
				if *got[i] != test.want[i] {
					t.Errorf("address %d is %v; want %v", i, *got[i], test.want[i])
				}
			}
			if message.Header.Get("From") != "news@site.example" {
				t.Errorf("From %q", message.Header.Get("From"))
			}
		})
	}
	t.Run("long", func(t *testing.T) {
		var list []string
		for i := range 10 {
			list = append(list, fmt.Sprintf("Somebody With A Long Name %d <somebody.with.a.long.address.%d@example.org>", i, i))
		}
		message := wrapped(t, textproto.MIMEHeader{"From": {strings.Join(list, ", ")}})
		if got, err := message.Header.AddressList("Reply-To"); err != nil || len(got) != 10 {
			t.Fatalf("Reply-To %q: %v, %v", message.Header.Get("Reply-To"), got, err)
		}
	})
}
