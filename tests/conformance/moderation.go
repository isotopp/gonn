//go:build conformance

package conformance

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

// moderatedGroup is the moderated group both sites carry. INN's moderators
// file sends its posts to the address below.
const (
	moderatedGroup   = "local.moderated"
	moderatorAddress = "local-moderated@localhost"
)

// runMail is the mail server of the run. gonn submits to it, so no mail
// leaves the machine, as the test INN's stand-in mailer sees to there.
var runMail *submissiontest.Server

// runCleanups undo what the run set up at gonn, the last one first.
var runCleanups []func()

// runTB lets the test mail server live until the run ends instead of one
// test.
type runTB struct{ testing.TB }

func (runTB) Helper()             {}
func (runTB) Cleanup(undo func()) { runCleanups = append(runCleanups, undo) }
func (runTB) Fatal(args ...any)   { panic(fmt.Sprint(args...)) }

// forwardModerated makes the running gonn ready to forward posts to
// moderated groups: it gives it the run's mail server and the moderators
// list that INN publishes.
func (s *Setup) forwardModerated() error {
	inn, err := DialSTARTTLS(innReaderAddress, s.INNTLS, ioTimeout)
	if err != nil {
		return err
	}
	defer inn.Close()
	if err := inn.Login(compareUser, s.CompareINNPassword); err != nil {
		return err
	}
	response, err := inn.Command("LIST MODERATORS")
	if err != nil || response.Code != 215 {
		return fmt.Errorf("LIST MODERATORS at INN: %v %v", response, err)
	}
	list, err := inn.ReadLines()
	if err != nil {
		return err
	}

	runMail = submissiontest.Start(runTB{}, submissiontest.Options{})
	password, ca := filepath.Join(s.Dir, "site", "conformance-mail.password"), filepath.Join(s.Dir, "site", "conformance-mail.pem")
	if err := errors.Join(os.WriteFile(password, []byte(submissiontest.Password+"\n"), 0600), os.WriteFile(ca, submissiontest.CA(), 0600)); err != nil {
		return err
	}
	runCleanups = append(runCleanups, func() {
		if err := errors.Join(s.gonn("", "config", "set", "mail.server", ""), s.gonn("", "moderators", "clear")); err != nil {
			fmt.Fprintf(os.Stderr, "conformance: undo the mail setup: %v\n", err)
		}
	})
	for _, setting := range [][2]string{
		{"mail.username", submissiontest.Username}, {"mail.password-file", password},
		{"mail.ca-file", ca}, {"mail.from", "news@gonn-conformance.test"}, {"mail.server", runMail.Address},
	} {
		if err := s.gonn("", "config", "set", setting[0], setting[1]); err != nil {
			return err
		}
	}
	return s.gonn(strings.Join(list, "\n")+"\n", "moderators", "set")
}

// gonn runs a command of the conformance gonn.
func (s *Setup) gonn(input string, args ...string) error {
	command := exec.Command(filepath.Join(s.Dir, "bin", "gonn"), append([]string{"--site", filepath.Join(s.Dir, "site")}, args...)...)
	command.Stdin = strings.NewReader(input)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("gonn %s: %w: %s", strings.Join(args, " "), err, output)
	}
	return nil
}
