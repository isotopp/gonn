package tests

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

// gonn mail check on a running daemon (T-05 of the moderated-groups epic,
// US-03): the settings are made one by one, the check logs in and sends
// nothing, --to sends a test message, reload reads a changed password
// again, and the password is in no output or log line.
func TestMailCheck(t *testing.T) {
	t.Parallel()
	mail := submissiontest.Start(t, submissiontest.Options{})
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	secret, ca := filepath.Join(siteDir, "mail.password"), filepath.Join(siteDir, "mail-ca.pem")
	writeFile(t, secret, submissiontest.Password+"\n")
	chmod(t, secret, 0600)
	writeFile(t, ca, string(submissiontest.CA()))

	var log bytes.Buffer
	process, stopped := startLoggedControlTestProcess(t, binary, siteDir, &log)
	defer func() {
		_ = process.Signal(syscall.SIGTERM)
		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("stop gonn: %v", err)
			}
		case <-time.After(daemonGuard()):
			_ = process.Kill()
			<-stopped
			t.Error("daemon did not stop")
		}
		if strings.Contains(log.String(), submissiontest.Password) {
			t.Errorf("the log holds the password:\n%s", log.String())
		}
	}()
	command := func(wantSuccess bool, args ...string) string {
		t.Helper()
		output := controlTestCommand(t, binary, siteDir, wantSuccess, args...)
		if strings.Contains(output, submissiontest.Password) {
			t.Errorf("gonn %v prints the password: %s", args, output)
		}
		return output
	}
	expect := func(output, want string) {
		t.Helper()
		if !strings.Contains(output, want) {
			t.Fatalf("output %q; want %q", output, want)
		}
	}

	expect(command(false, "mail", "check"), "mail is off: mail.server is not set")
	expect(command(false, "config", "set", "mail.server", mail.Address), "mail.username is required when mail.server is set")
	command(true, "config", "set", "mail.username", submissiontest.Username)
	command(true, "config", "set", "mail.password-file", "mail.password")
	command(true, "config", "set", "mail.from", "news@site.example")
	command(true, "config", "set", "mail.ca-file", "mail-ca.pem")
	command(true, "config", "set", "mail.server", mail.Address)

	expect(command(true, "mail", "check"), "logged in to "+mail.Address+" as submitter over verified TLS; nothing was sent\n")
	if got := mail.Messages(); len(got) != 0 {
		t.Fatalf("mail check sent %d messages", len(got))
	}
	expect(command(true, "mail", "check", "--to", "operator@example.net"), "the server took a test message to operator@example.net\n")
	got := mail.Messages()
	if len(got) != 1 || got[0].From != "news@site.example" || got[0].To != "operator@example.net" ||
		!bytes.Contains(got[0].Text, []byte("\r\nTo: operator@example.net\r\n")) {
		t.Fatalf("messages after mail check --to = %q", got)
	}
	expect(command(false, "mail", "check", "--to", "a@b.example,c@d.example"), "is not a plain mail address")

	// A changed password applies on reload; a file others may read fails it.
	writeFile(t, secret, "another password\n")
	command(true, "mail", "check")
	command(true, "reload")
	expect(command(false, "mail", "check"), "log in to the mail server: the server replied 535 5.7.8")
	if err := os.Chmod(secret, 0640); err != nil {
		t.Fatal(err)
	}
	expect(command(false, "reload"), "the file of mail.password-file must be a private regular file")
}
