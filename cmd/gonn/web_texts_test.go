package main

import (
	"context"
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

// Each step at which a mail check can fail reaches the browser in the words of the
// command, and never with the password, which the test server repeats.
func TestTheWebSaysWhereTheMailCheckFailed(t *testing.T) {
	t.Parallel()
	const to = "operator@example.net"
	replies := func(stage submissiontest.Stage, text string) submissiontest.Options {
		return submissiontest.Options{Replies: map[submissiontest.Stage]string{stage: text}}
	}
	for _, c := range []struct {
		name    string
		options submissiontest.Options
		change  func(*submission.Settings, *submissiontest.Server)
		to      string
		want    string // Empty if it works.
	}{
		{name: "login only"},
		{name: "a message", to: to},
		{name: "off", change: func(s *submission.Settings, _ *submissiontest.Server) { s.Address = "" }, want: "mail is off: mail.server is not set"},
		{name: "prepare", to: "a@b.example,c@d.example", want: "prepare the mail: recipient: "},
		{name: "connect", change: func(s *submission.Settings, _ *submissiontest.Server) { s.Address = "127.0.0.1:1" }, want: "connect to the mail server: "},
		{name: "greeting", options: replies(submissiontest.Greeting, "554 5.3.2 no service"), want: "connect to the mail server: the server replied 554 5.3.2 no service"},
		{name: "out of time", options: submissiontest.Options{Hold: submissiontest.Greeting},
			change: func(s *submission.Settings, _ *submissiontest.Server) { s.Timeout = 50 * time.Millisecond }, want: "connect to the mail server: out of time"},
		{name: "no TLS", options: submissiontest.Options{NoSTARTTLS: true}, want: "start TLS with the mail server: the server does not offer STARTTLS"},
		{name: "another name", change: func(s *submission.Settings, server *submissiontest.Server) { s.Address = server.WrongNameAddress }, want: "start TLS with the mail server: "},
		{name: "login", change: func(s *submission.Settings, _ *submissiontest.Server) { s.Password = "an0ther-s3cret" }, want: "log in to the mail server: the server replied 535 5.7.8"},
		{name: "sender", to: to, options: replies(submissiontest.MAIL, "553 5.7.1 not your address"), want: "name the sender to the mail server: the server replied 553 5.7.1 not your address"},
		{name: "recipient", to: to, options: replies(submissiontest.RCPT, "550 5.1.1 no such user"), want: "name the recipient to the mail server: the server replied 550 5.1.1 no such user"},
		{name: "message", to: to, options: replies(submissiontest.Text, "554 5.7.1 spam"), want: "hand the message to the mail server: the server replied 554 5.7.1 spam"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			server := submissiontest.Start(t, c.options)
			roots := x509.NewCertPool()
			roots.AppendCertsFromPEM(submissiontest.CA())
			settings := submission.Settings{Address: server.Address, Username: submissiontest.Username, Password: submissiontest.Password,
				From: "news@site.example", Timeout: time.Minute, RootCAs: roots}
			if c.change != nil {
				c.change(&settings, server)
			}
			s := &daemon{journal: noJournal, mail: settings, submitter: submission.New()}
			req := control.Request{Action: "mail.check"}
			if c.to != "" {
				req.Args = []string{c.to}
			}
			resp, err := s.respondToWeb(t.Context(), "kris", req)
			if c.want == "" {
				if err != nil || !strings.HasPrefix(resp.Output, "logged in to "+server.Address) {
					t.Fatalf("%q, %v", resp.Output, err)
				}
				if sent := server.Messages(); len(sent) != len(req.Args) || len(sent) == 1 && sent[0].To != to {
					t.Errorf("sent %q", sent)
				}
				return
			}
			refusal, ok := err.(*control.Refusal)
			if !ok || !strings.HasPrefix(refusal.Words, c.want) || strings.Contains(refusal.Words, string(settings.Password)) {
				t.Errorf("%#v; want %q", err, c.want)
			}
		})
	}
}

// A check that ends with gonn has not failed.
func TestAMailCheckThatGonnEnds(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{Hold: submissiontest.Greeting})
	s := &daemon{journal: noJournal, mail: submission.Settings{Address: server.Address, From: "news@site.example"}, submitter: submission.New()}
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		<-server.Reached()
		cancel()
	}()
	_, err := s.respondToWeb(ctx, "kris", control.Request{Action: "mail.check"})
	if _, refused := err.(*control.Refusal); refused || !errors.Is(err, context.Canceled) {
		t.Errorf("%#v", err)
	}
}

// The line of a refusal is one of the text that was sent, and never one of the file,
// which somebody else can have broken meanwhile.
func TestTheLineOfARefusedText(t *testing.T) {
	t.Parallel()
	s := &daemon{site: t.TempDir()}
	s.cfg.Paths.NNRP = "nnrp"
	lineOf := func(run func(string, []string) (string, error), action string, args ...string) (int, error) {
		_, err := run(action, args)
		var refusal *control.Refusal
		if !errors.As(err, &refusal) {
			return 0, err
		}
		return refusal.Line, err
	}
	const broken = "# ours\nlocal.*:news@example.net\nno colon\n*:%s@example.net\n"
	for _, args := range [][]string{{"moderators.set", broken}, {"moderators.address", "local.a", broken}} {
		if line, err := lineOf(s.moderatorsAction, args[0], args[1:]...); line != 3 || err.Error() != "line 3 of the moderators list: want <patterns>:<address>" {
			t.Errorf("%s: line %d, %v", args[0], line, err)
		}
	}
	if line, err := lineOf(s.motdAction, "motd.set", "one\ntwo\x07\nthree\n"); line != 2 || err == nil {
		t.Errorf("a message: line %d, %v", line, err)
	}
	if _, err := s.moderatorsAction("moderators.set", []string{"local.*:news@example.net\n"}); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(s.nnrpDir(), moderators.File), []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	if list, err := s.showModerators(nil); err != nil || !list.Unloaded || !list.Set || list.Content != "local.*:news@example.net\n" {
		t.Errorf("with an edited file: %+v, %v", list, err)
	}
	if line, err := lineOf(s.moderatorsAction, "moderators.set", "*:a@example.net\n"); line != 0 || err == nil || !strings.Contains(err.Error(), "not loaded yet") {
		t.Errorf("over an edited file: line %d, %v", line, err)
	}
	if got, err := s.moderatorsAction("moderators.address", []string{"local.a", "local.*:b@example.net"}); got != "b@example.net\n" || err != nil {
		t.Errorf("an address by a text: %q, %v", got, err)
	}
}

// noJournal is for a test that does not look at the journal.
var noJournal = journalFunc(func(context.Context, metadata.JournalEntry) error { return nil })
