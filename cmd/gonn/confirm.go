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

	"gonn/internal/control"
	"gonn/internal/management"
	"gonn/internal/storage"
)

// errNotConfirmed is the refusal of a confirmation prompt. It is a plain
// error, so gonn exits 1.
var errNotConfirmed = errors.New("not confirmed; nothing changed")

// A terminalOpener returns the terminal a confirmation is asked on, a
// function that closes it, and false when there is none, in which case the
// command goes ahead without asking. There is one only when standard input
// is a terminal, so a command fed from a pipe or a file never asks (US-08).
// With controlling false it is standard input itself; with controlling
// true, for a command whose standard input is its data, it is the
// controlling terminal, as the lines typed on standard input end there.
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
	stdin, isFile := cmd.InOrStdin().(*os.File)
	if !isFile || !term.IsTerminal(int(stdin.Fd())) {
		return nil, nil, false
	}
	if controlling {
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return nil, nil, false
		}
		return tty, func() { _ = tty.Close() }, true
	}
	return struct {
		io.Reader
		io.Writer
	}{stdin, cmd.ErrOrStderr()}, func() {}, true
}

// canAsk reports whether confirm would ask.
func canAsk(cmd *cobra.Command) bool {
	_, closeTTY, ok := openTerminal(cmd, false)
	if ok {
		closeTTY()
	}
	return ok
}

// confirm asks the question question returns on a terminal, and returns
// errNotConfirmed unless the answer is y or yes. Without a terminal it
// returns nil at once, without calling question, so scripts neither block
// nor send the read-only queries a question may need. An empty question needs
// no answer.
func confirm(cmd *cobra.Command, controlling bool, question func() (string, error)) error {
	tty, closeTTY, ok := openTerminal(cmd, controlling)
	if !ok {
		return nil
	}
	defer closeTTY()
	text, err := question()
	if err != nil || text == "" {
		return err
	}
	if yes, err := newDialog(cmd.Context(), tty).yes(text); err != nil || !yes {
		return errNotConfirmed // Without an answer too.
	}
	return nil
}

// errEnded ends a dialog: q, the end of the input, or an interrupt.
var errEnded = errors.New("ended")

// dialog asks questions on a terminal. An error to write shows with the next
// answer, which does not come either.
type dialog struct {
	ctx context.Context
	tty io.ReadWriter
}

func newDialog(ctx context.Context, tty io.ReadWriter) dialog { return dialog{ctx, tty} }

func (d dialog) say(format string, args ...any) { fmt.Fprintf(d.tty, format, args...) }

// ask returns the answer to a question in lower case, or errEnded. The end of the
// input is no answer, whatever was typed before it. The terminal does not
// stop reading for an interrupt, so that is left behind: the command ends then.
func (d dialog) ask(question string) (string, error) {
	d.say("%s", question)
	type read struct {
		line string
		err  error
	}
	done := make(chan read, 1)
	go func() {
		line, err := readLine(d.tty)
		done <- read{line, err}
	}()
	select {
	case <-d.ctx.Done():
	case got := <-done:
		if got.err == nil && d.ctx.Err() == nil {
			return strings.ToLower(strings.TrimSpace(got.line)), nil
		}
	}
	d.say("\n")
	return "", errEnded
}

// readLine reads up to the end of a line, a byte at a time, so that nothing is
// taken from the next answer. Of a line that is too long it returns the start.
func readLine(r io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return string(line), nil
			}
			if len(line) < 256 {
				line = append(line, b[0])
			}
		}
		if err != nil {
			return "", err
		}
	}
}

// yes asks a question that is no without an answer.
func (d dialog) yes(question string) (bool, error) {
	answer, err := d.ask(question + "? [y/N] ")
	return answer == "y" || answer == "yes", err
}

// moderated asks whether a group is moderated. There is no default.
func (d dialog) moderated(name string) (bool, error) {
	for {
		answer, err := d.ask(fmt.Sprintf("All articles of %s are approved. Is it moderated? [y/n] ", name))
		if err != nil {
			return false, err
		}
		switch answer {
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		case "q", "quit":
			return false, errEnded
		}
	}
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
func peerWork(cmd *cobra.Command, site, peer string) (waiting, inTransfer int64, err error) {
	status, err := structuredReply[management.PeerStatus](cmd, site, control.Request{Action: "peer.status", Args: []string{peer}})
	return status.OutboundQueueWaiting, status.OutboundInFlight, err
}

// bufferContents asks the daemon, read-only, for the write state and the
// count of retained articles of a buffer, as buffer list shows them. found
// is false for a buffer the list does not show.
func bufferContents(cmd *cobra.Command, site, name string) (state string, articles int, found bool, err error) {
	list, err := structuredReply[storage.BufferList](cmd, site, control.Request{Action: "storage.buffer.list"})
	if err != nil {
		return "", 0, false, err
	}
	for _, buffer := range list.Buffers {
		if buffer.Name == name {
			return buffer.WriteState(), buffer.RetainedArticles, true, nil
		}
	}
	return "", 0, false, nil
}
