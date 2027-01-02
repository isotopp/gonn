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

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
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
			text := moderators.Mail(group, "news@site.example", "mod@example.net", "site.example", []byte("From: a\r\n\r\nx\r\n"),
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
	text := moderators.Mail(group, "news@site.example", "mod@example.net", "site.example", []byte("From: a\r\n\r\nx\r\n"), headers, time.Now())
	return readMail(t, string(text))
}

// readMail reads a mail gonn wrote, after checking that it has no 8-bit
// byte and no line longer than 78 characters.
func readMail(t *testing.T, text string) *mail.Message {
	t.Helper()
	if strings.ContainsFunc(text, func(r rune) bool { return r > '~' }) {
		t.Errorf("8-bit bytes in\n%s", text)
	}
	for line := range strings.SplitSeq(text, "\r\n") {
		if len(line) > 78 {
			t.Errorf("line of %d bytes: %q", len(line), line)
		}
	}
	message, err := mail.ReadMessage(strings.NewReader(text))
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
		{"another character set", "=?windows-1252?q?J=FCrgen_=80?= <j@example.org>", nil, []mail.Address{{Name: "Jürgen €", Address: "j@example.org"}}},
		{"a smuggled field in another character set", alice, []string{"=?windows-1252?q?x=0D=0ABcc:_evil@example.net?= <x@example.org>"},
			[]mail.Address{{Name: "Alice Example", Address: "alice@example.org"}}},
		{"runs of blanks", "\"Alice   Example\tthe Second\" <a@example.org>", nil, []mail.Address{{Name: "Alice   Example\tthe Second", Address: "a@example.org"}}},
		{"a long name without a blank", `"` + strings.Repeat("x", 90) + `" <x@example.org>`, nil, []mail.Address{{Name: strings.Repeat("x", 90), Address: "x@example.org"}}},
		{"a long name beyond ASCII", "=?utf-8?q?" + strings.Repeat("=C3=BC", 60) + "?= <u@example.org>", nil, []mail.Address{{Name: strings.Repeat("ü", 60), Address: "u@example.org"}}},
		{"a long name and an address with quotation marks", `"` + strings.Repeat("x", 70) + `" <"a>, <b@example.org"@example.net>`, nil,
			[]mail.Address{{Name: strings.Repeat("x", 70), Address: `a>, <b@example.org@example.net`}}},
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

// plain is the plain mail for a post with the header lines fields, mailed by
// site ourside.example.com from news@ourside.example.com.
func plain(t *testing.T, fields string) (*mail.Message, string) {
	t.Helper()
	group := groups.Group{Name: "local.test", Moderated: true, Submission: groups.SubmissionPlain}
	post := fields + "\r\nThe body.\r\n"
	message, err := mail.ReadMessage(strings.NewReader(post))
	if err != nil {
		t.Fatal(err)
	}
	text := string(moderators.Mail(group, "news@ourside.example.com", "mod@example.net", "ourside.example.com",
		[]byte(post), textproto.MIMEHeader(message.Header), time.Now()))
	return readMail(t, text), text
}

// oneAddress is the only address of field in message.
func oneAddress(t *testing.T, message *mail.Message, field string) mail.Address {
	t.Helper()
	list, err := message.Header.AddressList(field)
	if err != nil || len(list) != 1 {
		t.Fatalf("%s %q: %v, %v", field, message.Header[field], list, err)
	}
	return *list[0]
}

// A plain mail comes from the site, with the poster's name, and carries the
// poster in Reply-To and X-Original-From (US-02, ADR 0002).
func TestPlainMailComesFromTheSite(t *testing.T) {
	t.Parallel()
	const rest = "Newsgroups: local.test\r\nSubject: Tea\r\nMessage-ID: <a@example.org>\r\n"
	for _, test := range []struct {
		name, fields  string
		from, replyTo mail.Address
		original      mail.Address
	}{
		{"a name", "From: Alice Example <alice@example.org>\r\n" + rest,
			mail.Address{Name: "Alice Example via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Name: "Alice Example", Address: "alice@example.org"}, mail.Address{Name: "Alice Example", Address: "alice@example.org"}},
		{"no name", "From: alice@example.org\r\n" + rest,
			mail.Address{Name: "alice@example.org via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Address: "alice@example.org"}, mail.Address{Address: "alice@example.org"}},
		{"the post's Reply-To", "From: Alice <alice@example.org>\r\nReply-To: Bob <bob@example.org>\r\n" + rest,
			mail.Address{Name: "Alice via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Name: "Bob", Address: "bob@example.org"}, mail.Address{Name: "Alice", Address: "alice@example.org"}},
		{"quotes", "From: \"A \\\"B\\\" C\" <abc@example.org>\r\n" + rest,
			mail.Address{Name: `A "B" C via ourside.example.com`, Address: "news@ourside.example.com"},
			mail.Address{Name: `A "B" C`, Address: "abc@example.org"}, mail.Address{Name: `A "B" C`, Address: "abc@example.org"}},
		{"beyond ASCII", "From: =?utf-8?q?J=C3=BCrgen?= <j@example.org>\r\n" + rest,
			mail.Address{Name: "Jürgen via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Name: "Jürgen", Address: "j@example.org"}, mail.Address{Name: "Jürgen", Address: "j@example.org"}},
		{"folded", "From: Alice\r\n <alice@example.org>\r\n" + rest,
			mail.Address{Name: "Alice via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Name: "Alice", Address: "alice@example.org"}, mail.Address{Name: "Alice", Address: "alice@example.org"}},
		{"the post's own X-Original-From", "From: Alice <alice@example.org>\r\nX-Original-From: Mallory <m@example.org>\r\n" + rest,
			mail.Address{Name: "Alice via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Name: "Alice", Address: "alice@example.org"}, mail.Address{Name: "Alice", Address: "alice@example.org"}},
		{"a long name without a blank", "From: " + strings.Repeat("y", 90) + " <y@example.org>\r\n" + rest,
			mail.Address{Name: strings.Repeat("y", 90) + " via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Name: strings.Repeat("y", 90), Address: "y@example.org"}, mail.Address{Name: strings.Repeat("y", 90), Address: "y@example.org"}},
		{"the site's own address", "From: News <news@ourside.example.com>\r\n" + rest,
			mail.Address{Name: "News via ourside.example.com", Address: "news@ourside.example.com"},
			mail.Address{Name: "News", Address: "news@ourside.example.com"}, mail.Address{Name: "News", Address: "news@ourside.example.com"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			message, text := plain(t, test.fields)
			if got := oneAddress(t, message, "From"); got != test.from {
				t.Errorf("From %v; want %v", got, test.from)
			}
			if got := oneAddress(t, message, "Reply-To"); got != test.replyTo {
				t.Errorf("Reply-To %v; want %v", got, test.replyTo)
			}
			if got := oneAddress(t, message, "X-Original-From"); got != test.original {
				t.Errorf("X-Original-From %v; want %v", got, test.original)
			}
			for _, name := range []string{"From", "Reply-To", "X-Original-From", "To"} {
				if len(message.Header[name]) != 1 {
					t.Errorf("%d %s fields in\n%s", len(message.Header[name]), name, text)
				}
			}
			if strings.Contains(text, "Mallory") {
				t.Errorf("the post's X-Original-From in\n%s", text)
			}
		})
	}
}

// Every other field of a plain mail, in its order, and the body are the
// post's; To is added only if the post has none.
func TestPlainMailKeepsTheRestOfThePost(t *testing.T) {
	t.Parallel()
	const rest = "Newsgroups: local.test\r\nSubject: A long subject,\r\n folded\r\nmessage-id: <a@example.org>\r\n"
	_, text := plain(t, "From: Alice <alice@example.org>\r\n"+rest)
	if want := rest + "\r\nThe body.\r\n"; !strings.HasSuffix(text, want) {
		t.Errorf("mail\n%q\ndoes not end in\n%q", text, want)
	}
	if !strings.HasPrefix(text, "To: mod@example.net\r\n") {
		t.Errorf("no To first in\n%s", text)
	}
	// The mail server may act on these, or a filter may take the mail for a forged one.
	_, text = plain(t, "bcc: x@example.org\r\nFrom: Alice <alice@example.org>\r\nSender: x@example.org\r\nReturn-Path: <x@example.org>\r\n"+
		"Authentication-Results: x.example.org;\r\n dkim=pass\r\nDKIM-Signature: d=x.example.org\r\nResent-To: x@example.org\r\nRESENT-FROM: x@example.org\r\n"+
		"Cc: y@example.org\r\n"+rest)
	if want := "Cc: y@example.org\r\n" + rest + "\r\nThe body.\r\n"; !strings.HasSuffix(text, want) || strings.Contains(text, "x@example.org") || strings.Contains(text, "x.example.org") {
		t.Errorf("mail\n%q\nhas lines that only mail needs, or does not end in\n%q", text, want)
	}
	message, text := plain(t, "To: list@example.org\r\nFrom: Alice <alice@example.org>\r\n"+rest)
	if message.Header.Get("To") != "list@example.org" || strings.Contains(text, "mod@example.net") {
		t.Errorf("To of the post changed:\n%s", text)
	}
}
