package submission_test

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

const (
	siteAddress = "news@site.example"
	moderator   = "local-test@moderators.example"
	shortText   = "Subject: test\r\n\r\nbody\r\n"
)

// settingsFor are valid settings for server. The time limit only guards
// against a hang; no test waits for it.
func settingsFor(server *submissiontest.Server) submission.Settings {
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(submissiontest.CA())
	return submission.Settings{
		Address: server.Address, Username: submissiontest.Username, Password: submissiontest.Password,
		From: siteAddress, Timeout: time.Minute, RootCAs: roots,
	}
}

// failure checks that err is a submission error at step and returns it. It
// also checks what holds for every error: one printable line without the
// password in any form.
func failure(t *testing.T, err error, step submission.Step) *submission.Error {
	t.Helper()
	var failed *submission.Error
	if !errors.As(err, &failed) {
		t.Fatalf("error = %v (%T); want a *submission.Error", err, err)
	}
	if failed.Step != step {
		t.Fatalf("error %q is at step %q; want %q", err, failed.Step, step)
	}
	for _, text := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", failed)} {
		checkNoPassword(t, text)
	}
	if strings.ContainsFunc(err.Error(), func(r rune) bool { return r < ' ' || r > '~' }) || len(err.Error()) > 400 {
		t.Errorf("error %q is not a short printable line", err)
	}
	return failed
}

func checkNoPassword(t *testing.T, text string) {
	t.Helper()
	blob := base64.StdEncoding.EncodeToString([]byte("\x00" + submissiontest.Username + "\x00" + submissiontest.Password))
	for _, secret := range []string{submissiontest.Password, blob} {
		if strings.Contains(text, secret) {
			t.Errorf("%q holds the password", text)
		}
	}
}

// checkNothingInTheClear checks that the server got only the commands that
// come before TLS outside of it, and no message.
func checkNothingInTheClear(t *testing.T, server *submissiontest.Server) {
	t.Helper()
	for _, command := range server.Commands() {
		verb, _, _ := strings.Cut(command.Line, " ")
		if !command.TLS && verb != "EHLO" && verb != "STARTTLS" && verb != "QUIT" {
			t.Errorf("command %q was sent without TLS", command.Line)
		}
	}
}

func checkNothingSent(t *testing.T, server *submissiontest.Server) {
	t.Helper()
	checkNothingInTheClear(t, server)
	if messages := server.Messages(); len(messages) != 0 {
		t.Errorf("the server took %d messages", len(messages))
	}
}

// A message arrives byte for byte, also with lines that start with dots
// (RFC 5321 section 4.5.2) and 8-bit bytes, for which the client names
// BODY=8BITMIME (RFC 6152) and, in the header, SMTPUTF8 (RFC 6531).
func TestSendDeliversTheTextUnchanged(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	for _, tc := range []struct{ name, text, parameters string }{
		{"dots", "Subject: dots\r\n\r\n.\r\n..\r\n.hidden\r\ntrailing  \r\n\r\n", ""},
		{"8-bit body", "Subject: 8bit\r\n\r\nGr\xfc\xdfe und Grüße\r\n", "BODY=8BITMIME"},
		{"UTF-8 header", "Subject: Grüße\r\n\r\nbody\r\n", "BODY=8BITMIME SMTPUTF8"},
		{"long line", "Subject: long\r\n\r\n" + strings.Repeat(".x", 5000) + "\r\n", ""},
	} {
		before := len(server.Messages())
		if err := submission.New().Send(t.Context(), settingsFor(server), moderator, []byte(tc.text)); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		messages := server.Messages()
		if len(messages) != before+1 {
			t.Fatalf("%s: the server has %d messages; want %d", tc.name, len(messages), before+1)
		}
		got := messages[before]
		if got.From != siteAddress || got.To != moderator || got.Parameters != tc.parameters || string(got.Text) != tc.text {
			t.Errorf("%s: the server got %+v with text %q; want text %q with parameters %q", tc.name, got, got.Text, tc.text, tc.parameters)
		}
	}
	checkNothingInTheClear(t, server)
	if commands := server.Commands(); commands[0].Line != "EHLO site.example" {
		t.Errorf("first command = %q; want EHLO with the domain of the site's address", commands[0].Line)
	}
}

// A check logs in and leaves without starting a message.
func TestCheckLogsInAndSendsNothing(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	if err := submission.New().Check(t.Context(), settingsFor(server)); err != nil {
		t.Fatal(err)
	}
	checkNothingSent(t, server)
	var verbs []string
	for _, command := range server.Commands() {
		verb, _, _ := strings.Cut(command.Line, " ")
		verbs = append(verbs, verb)
	}
	if got := strings.Join(verbs, " "); got != "EHLO STARTTLS EHLO AUTH QUIT" {
		t.Errorf("commands = %s", got)
	}
}

// Without TLS to a verified server neither the password nor the message
// goes out (RFC 4954 section 4, RFC 8314 section 3). The server is on
// 127.0.0.1, which net/smtp itself would trust without TLS.
func TestNothingIsSentWithoutVerifiedTLS(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		options submissiontest.Options
		change  func(*submission.Settings, *submissiontest.Server)
		want    string
	}{
		{"no STARTTLS", submissiontest.Options{NoSTARTTLS: true}, nil, "STARTTLS"},
		{"STARTTLS refused", submissiontest.Options{Replies: map[submissiontest.Stage]string{submissiontest.STARTTLS: "454 4.7.0 not now"}}, nil, "454 4.7.0 not now"},
		{"unknown authority", submissiontest.Options{}, func(s *submission.Settings, _ *submissiontest.Server) { s.RootCAs = x509.NewCertPool() }, "certificate"},
		{"wrong name", submissiontest.Options{}, func(s *submission.Settings, server *submissiontest.Server) { s.Address = server.WrongNameAddress }, "certificate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := submissiontest.Start(t, tc.options)
			settings := settingsFor(server)
			if tc.change != nil {
				tc.change(&settings, server)
			}
			err := submission.New().Send(t.Context(), settings, moderator, []byte(shortText))
			if failed := failure(t, err, submission.StepTLS); failed.MaybeSent || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, maybe sent %v; want %q and false", err, failed.MaybeSent, tc.want)
			}
			checkNothingSent(t, server)
		})
	}
}

// Each refusal names its step, with the server's reply as one printable
// line. A login refusal gives only the codes, since a server may repeat
// the password in its text.
func TestARefusalNamesItsStep(t *testing.T) {
	t.Parallel()
	reply := func(stage submissiontest.Stage, text string) submissiontest.Options {
		return submissiontest.Options{Replies: map[submissiontest.Stage]string{stage: text}}
	}
	for _, tc := range []struct {
		name     string
		options  submissiontest.Options
		password string
		step     submission.Step
		code     int
		want     string
	}{
		{"greeting", reply(submissiontest.Greeting, "554 5.3.2 no service"), "", submission.StepConnect, 554, "554 5.3.2 no service"},
		{"wrong password", submissiontest.Options{}, "another password", submission.StepLogin, 535, "the server replied 535 5.7.8"},
		{"no AUTH", submissiontest.Options{Extensions: []string{}}, "", submission.StepLogin, 0, "AUTH PLAIN"},
		{"only AUTH LOGIN", submissiontest.Options{Extensions: []string{"AUTH LOGIN XOAUTH2"}}, "", submission.StepLogin, 0, "LOGIN XOAUTH2"},
		{"sender", reply(submissiontest.MAIL, "553 5.7.1 not your address"), "", submission.StepSender, 553, "553 5.7.1 not your address"},
		{"recipient", reply(submissiontest.RCPT, "550-5.1.1 no such\n550 \x1b[31muser\tGr\xfc\xdfe"), "", submission.StepRecipient, 550, "550 5.1.1 no such ?[31muser Gr??e"},
		{"long reply", reply(submissiontest.RCPT, "550 "+strings.Repeat("x", 3000)), "", submission.StepRecipient, 550, "xxx..."},
		{"password in a later reply", reply(submissiontest.RCPT, "550 unknown "+submissiontest.Password), "", submission.StepRecipient, 550, "replied 550"},
		{"garbled reply", reply(submissiontest.RCPT, submissiontest.Password), "", submission.StepRecipient, 0, "not an SMTP reply"},
		{"DATA", reply(submissiontest.DATA, "451 4.3.0 later"), "", submission.StepMessage, 451, "451 4.3.0 later"},
		{"text", reply(submissiontest.Text, "554 5.7.1 spam"), "", submission.StepMessage, 554, "554 5.7.1 spam"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := submissiontest.Start(t, tc.options)
			settings := settingsFor(server)
			if tc.password != "" {
				settings.Password = submission.Password(tc.password)
			}
			err := submission.New().Send(t.Context(), settings, moderator, []byte(shortText))
			failed := failure(t, err, tc.step)
			if failed.Code != tc.code || failed.MaybeSent || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, code %d, maybe sent %v; want %q, %d and false", err, failed.Code, failed.MaybeSent, tc.want, tc.code)
			}
			if tc.password != "" && strings.Contains(err.Error(), tc.password) {
				t.Errorf("error %q holds the password the server repeated", err)
			}
			checkNothingSent(t, server)
		})
	}
}

// A message with 8-bit bytes is refused, with an error the caller can tell,
// when the server does not take them.
func TestAnEightBitMessageNeedsAnEightBitServer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text string
		extensions []string
		refused    bool
	}{
		{"8-bit body without 8BITMIME", "Subject: x\r\n\r\nGrüße\r\n", []string{"AUTH PLAIN"}, true},
		{"8-bit header without SMTPUTF8", "Subject: Grüße\r\n\r\nx\r\n", []string{"AUTH PLAIN", "8BITMIME"}, true},
		{"Latin-1 header", "Subject: Gr\xfc\xdfe\r\n\r\nx\r\n", nil, true},
		{"7-bit message", shortText, []string{"AUTH PLAIN"}, false},
		{"8-bit body without SMTPUTF8", "Subject: x\r\n\r\nGrüße\r\n", []string{"AUTH PLAIN", "8BITMIME"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := submissiontest.Start(t, submissiontest.Options{Extensions: tc.extensions})
			err := submission.New().Send(t.Context(), settingsFor(server), moderator, []byte(tc.text))
			if !tc.refused {
				if err != nil || len(server.Messages()) != 1 {
					t.Fatalf("Send = %v with %d messages taken; want it sent", err, len(server.Messages()))
				}
				return
			}
			if failed := failure(t, err, submission.StepMessage); !errors.Is(err, submission.ErrEightBit) || failed.MaybeSent {
				t.Errorf("error = %v; want ErrEightBit and nothing sent", err)
			}
			checkNothingSent(t, server)
		})
	}
}

// When the connection ends after the text, the server may have taken the
// message; before that it cannot have.
func TestABrokenConnectionTellsWhetherTheMessageMayBeTaken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		drop  submissiontest.Stage
		step  submission.Step
		maybe bool
	}{
		{submissiontest.Greeting, submission.StepConnect, false},
		{submissiontest.STARTTLS, submission.StepTLS, false},
		{submissiontest.AUTH, submission.StepLogin, false},
		{submissiontest.DATA, submission.StepMessage, false},
		{submissiontest.Text, submission.StepMessage, true},
	} {
		t.Run(string(tc.drop), func(t *testing.T) {
			t.Parallel()
			server := submissiontest.Start(t, submissiontest.Options{Drop: tc.drop})
			err := submission.New().Send(t.Context(), settingsFor(server), moderator, []byte(shortText))
			if failed := failure(t, err, tc.step); failed.MaybeSent != tc.maybe {
				t.Errorf("error = %v, maybe sent %v; want %v", err, failed.MaybeSent, tc.maybe)
			}
			if got := len(server.Messages()) == 1; got != tc.maybe {
				t.Errorf("the server took the message: %v; want %v", got, tc.maybe)
			}
		})
	}
	t.Run("QUIT", func(t *testing.T) {
		t.Parallel()
		server := submissiontest.Start(t, submissiontest.Options{Drop: submissiontest.QUIT})
		if err := submission.New().Send(t.Context(), settingsFor(server), moderator, []byte(shortText)); err != nil {
			t.Errorf("a message the server took was reported as failed: %v", err)
		}
	})
	t.Run("hang at QUIT", func(t *testing.T) {
		t.Parallel()
		server := submissiontest.Start(t, submissiontest.Options{Hold: submissiontest.QUIT})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			<-server.Reached()
			cancel()
		}()
		if err := submission.New().Send(ctx, settingsFor(server), moderator, []byte(shortText)); err != nil {
			t.Errorf("a message the server took was reported as failed: %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		t.Parallel()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		settings := submission.Settings{Address: listener.Addr().String(), Username: "u", Password: "p", From: siteAddress, Timeout: time.Minute}
		_ = listener.Close()
		failure(t, submission.New().Check(t.Context(), settings), submission.StepConnect)
	})
}

// Ending the context ends a submission at once, at any stage.
func TestCancellingEndsASubmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		hold  submissiontest.Stage
		step  submission.Step
		maybe bool
	}{
		{submissiontest.Greeting, submission.StepConnect, false},
		{submissiontest.STARTTLS, submission.StepTLS, false},
		{submissiontest.RCPT, submission.StepRecipient, false},
		{submissiontest.Text, submission.StepMessage, true},
	} {
		t.Run(string(tc.hold), func(t *testing.T) {
			t.Parallel()
			server := submissiontest.Start(t, submissiontest.Options{Hold: tc.hold})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() {
				<-server.Reached()
				cancel()
			}()
			err := submission.New().Send(ctx, settingsFor(server), moderator, []byte(shortText))
			if failed := failure(t, err, tc.step); !errors.Is(err, context.Canceled) || failed.MaybeSent != tc.maybe {
				t.Errorf("error = %v, maybe sent %v; want cancelled and %v", err, failed.MaybeSent, tc.maybe)
			}
		})
	}
}

// The time limit ends a submission to a server that hangs.
func TestTheTimeLimitEndsASubmission(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{Hold: submissiontest.Greeting})
	settings := settingsFor(server)
	settings.Timeout = 5 * time.Millisecond
	err := submission.New().Send(t.Context(), settings, moderator, []byte(shortText))
	if failure(t, err, submission.StepConnect); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "out of time") {
		t.Errorf("error = %v; want out of time", err)
	}
	checkNothingSent(t, server)
}

// Four submissions run at once. A fifth waits, within its own time limit,
// and goes on when a place is free.
func TestAtMostFourSubmissionsRunAtOnce(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{Hold: submissiontest.Greeting})
	submitter := submission.New()
	results := make(chan error, 5)
	send := func() { results <- submitter.Send(t.Context(), settingsFor(server), moderator, []byte(shortText)) }
	for range 4 {
		go send()
	}
	for range 4 {
		<-server.Reached()
	}
	impatient := settingsFor(server)
	impatient.Timeout = time.Millisecond
	err := submitter.Send(t.Context(), impatient, moderator, []byte(shortText))
	if failure(t, err, submission.StepWait); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("fifth submission = %v; want out of time", err)
	}
	go send()
	server.Release()
	for range 5 {
		if err := <-results; err != nil {
			t.Errorf("submission after the release: %v", err)
		}
	}
	if got := len(server.Messages()); got != 5 {
		t.Errorf("the server took %d messages; want 5", got)
	}
}

// What cannot be sent as it is, or could add a command, is refused before
// the connection.
func TestSendRefusesWhatItCannotSend(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	for name, tc := range map[string]struct {
		to, text string
		change   func(*submission.Settings)
	}{
		"recipient with a command":   {to: "a@b.example>\r\nRCPT TO:<c@d.example", text: shortText},
		"recipient with a parameter": {to: "a@b.example> NOTIFY=SUCCESS,<c@d.example", text: shortText},
		"two recipients":             {to: "a@b.example,c@d.example", text: shortText},
		"no recipient":               {text: shortText},
		"bad sender":                 {to: moderator, text: shortText, change: func(s *submission.Settings) { s.From = "a@b.example> X" }},
		"bare LF":                    {to: moderator, text: "Subject: x\r\n\r\na\n.\nb\r\n"},
		"bare CR":                    {to: moderator, text: "Subject: x\r\n\r\na\rb\r\n"},
		"NUL":                        {to: moderator, text: "Subject: x\r\n\r\na\x00b\r\n"},
		"no line end":                {to: moderator, text: "Subject: x\r\n\r\nbody"},
		"empty":                      {to: moderator},
	} {
		settings := settingsFor(server)
		if tc.change != nil {
			tc.change(&settings)
		}
		err := submission.New().Send(t.Context(), settings, tc.to, []byte(tc.text))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		failure(t, err, submission.StepPrepare)
	}
	if commands := server.Commands(); len(commands) != 0 {
		t.Errorf("the server got %v", commands)
	}
	if err := submission.New().Check(t.Context(), submission.Settings{}); !errors.Is(err, submission.ErrOff) {
		t.Errorf("Check without a server = %v; want ErrOff", err)
	}
}

func TestCheckAddress(t *testing.T) {
	t.Parallel()
	for _, valid := range []string{"news@site.example", "comp-lang-c++@moderators.isc.org", "a.b_c&d@localhost", "x@1and1.example"} {
		if err := submission.CheckAddress(valid); err != nil {
			t.Errorf("CheckAddress(%q) = %v", valid, err)
		}
	}
	for _, invalid := range []string{
		"", "news", "@site.example", "news@", "a b@site.example", "a..b@site.example", ".a@site.example", "a@b@c.example",
		"<a@site.example>", "News <a@site.example>", "a@site..example", "a@-site.example", "a@site_x.example", "grüße@site.example",
		"a@[127.0.0.1]", `"a b"@site.example`, "a@site.example\r\n", "a@site.example\x00",
		strings.Repeat("a", 65) + "@site.example", "a@" + strings.Repeat("b.", 130) + "example",
	} {
		if err := submission.CheckAddress(invalid); err == nil {
			t.Errorf("CheckAddress(%q) accepted", invalid)
		}
	}
}

func TestServerAddress(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"mail.example.net": "mail.example.net:587", "mail.example.net:2587": "mail.example.net:2587",
		"192.0.2.1": "192.0.2.1:587", "2001:db8::1": "[2001:db8::1]:587", "[2001:db8::1]": "[2001:db8::1]:587", "[2001:db8::1]:25": "[2001:db8::1]:25",
	} {
		if got, err := submission.ServerAddress(text); err != nil || got != want {
			t.Errorf("ServerAddress(%q) = %q, %v; want %q", text, got, err, want)
		}
	}
	for _, invalid := range []string{"", ":587", "mail.example.net:", "mail.example.net:smtp", "mail.example.net:0", "mail.example.net:70000", "mail example", "smtp://mail.example.net", "a@mail.example.net"} {
		if got, err := submission.ServerAddress(invalid); err == nil {
			t.Errorf("ServerAddress(%q) = %q; want it refused", invalid, got)
		}
	}
}

// Settings printed, logged or encoded do not show the password.
func TestSettingsDoNotShowThePassword(t *testing.T) {
	t.Parallel()
	settings := submission.Settings{Address: "mail.example.net:587", Username: "u", Password: submissiontest.Password}
	var log strings.Builder
	slog.New(slog.NewTextHandler(&log, nil)).Info("mail", "settings", settings, "password", settings.Password)
	slog.New(slog.NewJSONHandler(&log, nil)).Info("mail", "settings", settings, "password", settings.Password)
	encoded, _ := json.Marshal(settings.Password)
	for _, text := range []string{log.String(), string(encoded), fmt.Sprintf("%v %+v %#v %q", settings, settings, settings, settings.Password)} {
		checkNoPassword(t, text)
	}
}
