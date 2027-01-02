package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/submission"
)

func mailCommand(site *string) *cobra.Command {
	mail := &cobra.Command{Use: "mail", Short: "Check the mail server gonn submits to"}
	var to string
	check := &cobra.Command{
		Use:   "check",
		Short: "Log in to the mail server, and send a test message with --to",
		Long: "Connect to mail.server, start TLS, verify the certificate and log in, with the\n" +
			"running site's settings, and send nothing. With --to, also send a test message\n" +
			"to that address. If it fails, the error says at which step.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req := control.Request{Action: "mail.check"}
			if cmd.Flags().Changed("to") {
				if err := submission.CheckAddress(to); err != nil {
					return usageErrorf("--to: %w", err)
				}
				req.Args = []string{to}
			}
			return runControlCommand(cmd, *site, req)
		},
	}
	check.Flags().StringVar(&to, "to", "", "also send a test message to this address")
	mail.AddCommand(check)
	return mail
}

// mailSettings returns the mail settings in use.
func (s *daemon) mailSettings() submission.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mail
}

// checkMail runs mail.check. It holds no lock while it talks to the mail
// server, so a server that hangs holds up nothing else.
func (s *daemon) checkMail(ctx context.Context, args []string) (string, error) {
	if len(args) > 1 {
		return "", errors.New("mail.check takes at most one address")
	}
	settings := s.mailSettings()
	if !settings.Enabled() {
		return "", errors.New("mail is off: mail.server is not set")
	}
	result := fmt.Sprintf("logged in to %s as %s over verified TLS; ", settings.Address, settings.Username)
	if len(args) == 0 {
		if err := s.submitter.Check(ctx, settings); err != nil {
			return "", err
		}
		return result + "nothing was sent\n", nil
	}
	if err := s.submitter.Send(ctx, settings, args[0], testMail(settings.From, args[0], time.Now())); err != nil {
		return "", err
	}
	return result + "the server took a test message to " + args[0] + "\n", nil
}

// testMail is the message of mail check --to. Both addresses are plain
// ASCII (submission.CheckAddress), or Send refuses them.
func testMail(from, to string, now time.Time) []byte {
	_, domain, _ := strings.Cut(from, "@")
	return []byte("From: " + from + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: gonn mail check\r\n" +
		"Date: " + now.Format(time.RFC1123Z) + "\r\n" +
		"Message-ID: <" + rand.Text() + "@" + domain + ">\r\n" +
		"Auto-Submitted: auto-generated\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=us-ascii\r\n" +
		"\r\n" +
		"This is a test message from \"gonn mail check\". gonn can submit mail.\r\n")
}
