package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/proposals"
)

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
			return r.junkHierarchy(group, standard == "h")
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
	if yes, err := r.yes(likeQuestion(list)); err != nil || !yes {
		return false, err
	}
	return r.do(control.Request{Action: "group.unknown.create-like", Args: []string{admission.ChoiceOf(list.Groups), name}})
}

// junkHierarchy puts the hierarchy of a group on the junk list. If gonn did not
// propose that, it asks first: one wrong key would decide against all of alt.*.
func (r *review) junkHierarchy(group admission.UnknownGroup, proposed bool) (done bool, err error) {
	if !proposed {
		list, err := structuredReply[admission.UnknownGroups](r.cmd, r.site, control.Request{Action: "group.unknown.list"})
		if err != nil {
			return r.refused(err)
		}
		covered := 0
		for _, other := range list.Groups {
			if other.Hierarchy == group.Hierarchy && !other.Key {
				covered++
			}
		}
		yes, err := r.yes(fmt.Sprintf("That is %d of the %d proposals, and every new group in %s that comes later.\nJunk all of %[3]s",
			covered, len(list.Groups), group.Hierarchy))
		if err != nil || !yes {
			return false, err
		}
	}
	return r.do(junkRequest(true, group.Name))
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
