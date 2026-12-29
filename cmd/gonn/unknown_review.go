package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/admission"
	"gonn/internal/control"
	"gonn/internal/proposals"
)

// errEnded ends a dialog: q, the end of the input, or an interrupt.
var errEnded = errors.New("ended")

func unknownReviewCommand(site *string) *cobra.Command {
	return &cobra.Command{
		Use:   "review",
		Short: "Go through the proposed groups on a terminal, and decide on each",
		Long: `Show each group that gonn proposes, and ask what to do with it: create it, create
it with all other proposals in its hierarchy, put it or its hierarchy on the junk
list, or leave it for later. Return takes the default, which is in brackets. Each
answer takes effect at once. q, Ctrl-D and Ctrl-C end the review and keep what was
decided.

Without a terminal, use "group unknown list", "create" and "junk".`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			tty, closeTTY, ok := openTerminal(cmd, false)
			if !ok {
				return errors.New("the review needs a terminal; use gonn group unknown list, create and junk instead")
			}
			defer closeTTY()
			r := review{cmd: cmd, site: *site, dialog: newDialog(cmd.Context(), tty)}
			err := r.run()
			if errors.Is(err, errEnded) {
				return nil
			}
			return err
		},
	}
}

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

// review is one run of gonn group unknown review.
type review struct {
	dialog
	cmd  *cobra.Command
	site string
}

func (r *review) run() error {
	list, err := structuredReply[admission.UnknownGroups](r.cmd, r.site, control.Request{Action: "group.unknown.list"})
	if err != nil {
		return err
	}
	if len(list.Groups) == 0 {
		r.say("no proposals\n")
		return nil
	}
	for i, group := range list.Groups {
		for asked := false; !asked; {
			// What is true now counts: an earlier answer, a control message or
			// another operator may have settled it.
			answer, err := structuredReply[admission.UnknownAnswer](r.cmd, r.site, control.Request{Action: "group.unknown.show", Args: []string{group.Name}})
			if err != nil {
				return r.ended(err)
			}
			if answer.Group == nil {
				r.say("%s: nothing to decide any more, %s\n", group.Name, answer.Settled)
				break
			}
			r.say("\n%d of %d: %s", i+1, len(list.Groups), answer.Group.Text())
			if asked, err = r.decide(*answer.Group); err != nil {
				return err
			}
		}
	}
	return nil
}

// ended turns the error of a request that an interrupt stopped into errEnded.
func (r *review) ended(err error) error {
	if r.ctx.Err() != nil {
		return errEnded
	}
	return err
}

// decide asks about one group and does what the answer says. done is false if the
// group has to be shown again.
func (r *review) decide(group admission.UnknownGroup) (done bool, err error) {
	keys := "c create, "
	if !group.Key {
		keys += fmt.Sprintf("a create all like it, j junk, h junk all of %s, ", group.Hierarchy)
	} else {
		keys += "j junk, "
	}
	standard := map[proposals.Default]string{proposals.Create: "c", proposals.Junk: "j", proposals.JunkHierarchy: "h"}[group.Default]
	for {
		answer, err := r.ask(fmt.Sprintf("%sl later, q quit [%s]: ", keys, standard))
		if err != nil {
			return false, err
		}
		if answer == "" {
			answer = standard
		}
		switch {
		case answer == "c" || answer == "create":
			name := group.Name
			if group.MaybeModerated {
				moderated, err := r.moderated(name)
				if err != nil {
					return false, err
				}
				name = withModeration(name, moderated)
			}
			shown := admission.ChoiceOf([]admission.UnknownGroup{group})
			return r.do(control.Request{Action: "group.unknown.create", Args: []string{shown, name}})
		case answer == "a" && !group.Key:
			return r.createLike(group.Name)
		case answer == "j" || answer == "junk":
			return r.do(junkRequest(false, group.Name))
		case answer == "h" && !group.Key:
			return r.do(junkRequest(true, group.Name))
		case answer == "l" || answer == "later":
			return true, nil
		case answer == "q" || answer == "quit":
			return false, errEnded
		}
	}
}

func (r *review) createLike(name string) (done bool, err error) {
	list, err := structuredReply[admission.UnknownGroups](r.cmd, r.site, control.Request{Action: "group.unknown.like", Args: []string{name}})
	if err != nil {
		return r.refused(err)
	}
	answer, err := r.ask(likeQuestion(list) + "? [y/N] ")
	if err != nil || answer != "y" && answer != "yes" {
		return false, err
	}
	return r.do(control.Request{Action: "group.unknown.create-like", Args: []string{admission.ChoiceOf(list.Groups), name}})
}

// do sends a decision and shows what came of it.
func (r *review) do(request control.Request) (done bool, err error) {
	text, err := callControl(r.ctx, r.site, request)
	if err != nil {
		return r.refused(err)
	}
	r.say("%s", text)
	return true, nil
}

// refused shows why the daemon did nothing, and the group comes up again. A daemon
// that does not answer ends the review.
func (r *review) refused(err error) (done bool, _ error) {
	if _, gone := errors.AsType[unreachableError](err); gone || r.ctx.Err() != nil {
		return false, r.ended(err)
	}
	r.say("gonn: %v\n", err)
	return false, nil
}
