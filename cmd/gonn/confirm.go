package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// errNotConfirmed is the refusal of a confirmation prompt. It is a plain
// error, so gonn exits 1.
var errNotConfirmed = errors.New("not confirmed; nothing changed")

// A terminalOpener returns the terminal a confirmation is asked on, a
// function that closes it, and false when there is none, in which case the
// command goes ahead without asking. With controlling false it is standard
// input when that is a terminal; with controlling true, for a command
// whose standard input is its data, it is the controlling terminal.
type terminalOpener func(cmd *cobra.Command, controlling bool) (io.ReadWriter, func(), bool)

type terminalKey struct{}

// withTerminal makes the commands run with ctx ask on the terminals open
// returns, in place of the real ones.
func withTerminal(ctx context.Context, open terminalOpener) context.Context {
	return context.WithValue(ctx, terminalKey{}, open)
}

func openTerminal(cmd *cobra.Command, controlling bool) (io.ReadWriter, func(), bool) {
	if open, ok := cmd.Context().Value(terminalKey{}).(terminalOpener); ok {
		return open(cmd, controlling)
	}
	if controlling {
		// Opens only for a process with a controlling terminal; under
		// cron, systemd or setsid there is none.
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return nil, nil, false
		}
		return tty, func() { _ = tty.Close() }, true
	}
	stdin, isFile := cmd.InOrStdin().(*os.File)
	if !isFile || !term.IsTerminal(int(stdin.Fd())) {
		return nil, nil, false
	}
	return struct {
		io.Reader
		io.Writer
	}{stdin, cmd.ErrOrStderr()}, func() {}, true
}

// confirm asks the question question returns on a terminal, and returns
// errNotConfirmed unless the answer is y or yes. Without a terminal it
// returns nil at once, without calling question, so scripts neither block
// nor send the read-only queries a question may need.
func confirm(cmd *cobra.Command, controlling bool, question func() (string, error)) error {
	tty, closeTTY, ok := openTerminal(cmd, controlling)
	if !ok {
		return nil
	}
	defer closeTTY()
	text, err := question()
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tty, "%s? [y/N] ", text); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(readAnswer(tty))) {
	case "y", "yes":
		return nil
	default:
		return errNotConfirmed
	}
}

// readAnswer reads one line a byte at a time, so it takes nothing from
// standard input past the answer.
func readAnswer(r io.Reader) string {
	var line []byte
	b := make([]byte, 1)
	for len(line) < 256 {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			line = append(line, b[0])
		}
		if err != nil {
			break
		}
	}
	return string(line)
}

// asks makes cmd ask before it runs, on a terminal, and gives it --yes to
// skip the question. question says what goes; it may ask the daemon a
// read-only query.
func asks(cmd *cobra.Command, question func(cmd *cobra.Command, args []string) (string, error)) *cobra.Command {
	yes := yesFlag(cmd)
	run := cmd.RunE
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if !*yes {
			if err := confirm(c, false, func() (string, error) { return question(c, args) }); err != nil {
				return err
			}
		}
		return run(c, args)
	}
	return cmd
}

func yesFlag(cmd *cobra.Command) *bool {
	return cmd.Flags().Bool("yes", false, "do not ask for confirmation on a terminal")
}

// says is a question that needs nothing from the daemon.
func says(format string) func(*cobra.Command, []string) (string, error) {
	return func(_ *cobra.Command, args []string) (string, error) {
		return fmt.Sprintf(format, args[0]), nil
	}
}

// peerWork asks the daemon, read-only, for the numbers peer status shows:
// the articles waiting for the peer and those in transfer.
func peerWork(cmd *cobra.Command, site, peer string) (waiting, inTransfer string, err error) {
	status, err := callControl(cmd.Context(), site, controlRequest{Action: "peer.status", Args: []string{peer}})
	if err != nil {
		return "", "", err
	}
	waiting, inTransfer = "?", "?"
	for line := range strings.Lines(status) {
		if value, found := strings.CutPrefix(strings.TrimSpace(line), "outbound queue: "); found {
			waiting = strings.TrimSuffix(value, " waiting")
		}
		if value, found := strings.CutPrefix(strings.TrimSpace(line), "outbound in flight: "); found {
			inTransfer = value
		}
	}
	return waiting, inTransfer, nil
}

// bufferContents asks the daemon, read-only, for the write state and the
// retained articles of a buffer, as buffer list shows them. found is false
// for a buffer the list does not show.
func bufferContents(cmd *cobra.Command, site, name string) (state, articles string, found bool, err error) {
	list, err := callControl(cmd.Context(), site, controlRequest{Action: "storage.buffer.list"})
	if err != nil {
		return "", "", false, err
	}
	for line := range strings.Lines(list) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(fields) == 5 && fields[1] == name {
			return fields[3], fields[4], true, nil
		}
	}
	return "", "", false, nil
}
