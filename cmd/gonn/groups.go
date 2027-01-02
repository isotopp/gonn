package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
)

const submissionUsage = "how posts are mailed to the moderator of a moderated group: wrapped or plain"

func groupCommand(site *string) *cobra.Command {
	group := &cobra.Command{Use: "group", Short: "Manage carried newsgroups"}
	var moderated bool
	var description, submission string
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Carry a newsgroup",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := control.Request{Action: "group.add", Args: []string{args[0], strconv.FormatBool(moderated)}}
			if cmd.Flags().Changed("description") {
				if err := checkDescriptionEncoding(args[0], description); err != nil {
					return err
				}
				req.Args = append(req.Args, description)
			}
			if cmd.Flags().Changed("submission") {
				if len(req.Args) == 2 {
					req.Args = append(req.Args, "")
				}
				req.Args = append(req.Args, submission)
			}
			return runControlCommand(cmd, *site, req)
		},
	}
	add.Flags().BoolVar(&moderated, "moderated", false, "mark the newsgroup as moderated")
	add.Flags().StringVar(&description, "description", "", "the description LIST NEWSGROUPS shows")
	add.Flags().StringVar(&submission, "submission", "wrapped", submissionUsage)
	var newSubmission string
	moderate := &cobra.Command{
		Use:   "moderate <name> <true|false>",
		Short: "Change the moderation state of a carried group",
		Long: `Change the moderation state of a carried group. A group that stays
moderated keeps its submission form unless --submission gives one; a group
that stops being moderated loses it.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("submission") {
				args = append(args, newSubmission)
			}
			return runControlCommand(cmd, *site, control.Request{Action: "group.moderate", Args: args})
		},
	}
	moderate.Flags().StringVar(&newSubmission, "submission", "", submissionUsage)
	describe := &cobra.Command{
		Use:   "describe <name> <text>",
		Short: "Set the description of a carried group; an empty text clears it",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkDescriptionEncoding(args[0], args[1]); err != nil {
				return err
			}
			return runControlCommand(cmd, *site, control.Request{Action: "group.describe", Args: args})
		},
	}
	var yes *bool
	apply := &cobra.Command{
		Use:   "apply",
		Short: "Apply add, remove, moderate and describe lines from stdin in one change",
		Long: `Apply catalogue changes read from stdin, one per line:

  add <name> [moderated|moderated:plain|moderated:wrapped|unmoderated] [<description>]
  remove <name>
  moderate <name> true|false
  moderate <name> true plain|wrapped
  describe <name> [<description>]

moderated:plain and true plain mail posts to the moderator as plain mail
instead of wrapped; moderate true alone keeps the form the group has.

A description is the rest of the line, # included, but it cannot start
with #; describe without one clears it. Elsewhere, blank lines and text
from # to the end of a line are ignored; a describe line takes no comment. Every line is checked first; if any fails, nothing changes and
each failing line is named. Otherwise groups.yaml is written once.

When the lines are typed on a terminal and remove a group, it asks first
on that terminal; --yes skips that. Lines from a pipe or a file never ask.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req, err := groupApplyRequest(cmd.InOrStdin())
			if err != nil {
				return err
			}
			if removed := admission.GroupsRemovedBy(req.Args[0]); len(removed) > 0 && !*yes {
				err := confirm(cmd, true, func() (string, error) {
					noun := "groups"
					if len(removed) == 1 {
						noun = "group"
					}
					return fmt.Sprintf("Apply these changes and remove %d %s: %s", len(removed), noun, strings.Join(removed, ", ")), nil
				})
				if err != nil {
					return err
				}
			}
			return runControlCommand(cmd, *site, req)
		},
	}
	yes = yesFlag(apply)
	group.AddCommand(
		add,
		apply,
		describe,
		withJSONOutput(&cobra.Command{
			Use:   "list",
			Short: "List carried groups, their moderation state and submission form",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[admission.GroupList](cmd, *site, control.Request{Action: "group.list"})
			},
		}),
		moderate,
		asks(&cobra.Command{
			Use:   "remove <name>",
			Short: "Stop carrying a newsgroup",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "group.remove", Args: args})
			},
		}, func(cmd *cobra.Command, args []string) (string, error) {
			resp, err := exchangeControl(cmd.Context(), *site, control.Request{Action: "group.remove.plan", Args: args})
			return resp.Output + "Stop carrying group " + args[0], err
		}),
		withJSONOutput(&cobra.Command{
			Use:   "show <name>",
			Short: "Show a carried group, where its articles are stored, its moderator address and the peers that get it",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runStructuredCommand[groupDetails](cmd, *site, control.Request{Action: "group.show", Args: args})
			},
		}),
		groupControlCommand(site),
		groupJunkCommand(site),
		groupUnknownCommand(site),
	)
	return group
}

func groupControlCommand(site *string) *cobra.Command {
	command := &cobra.Command{Use: "control", Short: "Review pending group control messages and applied checkgroups serials"}
	var limit int
	list := withJSONOutput(&cobra.Command{
		Use:   "list",
		Short: "Count and list pending group control messages, those for new groups last, and applied checkgroups serials",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req := control.Request{Action: "controlmsg.list"}
			if cmd.Flags().Changed("limit") {
				req.Args = []string{strconv.Itoa(limit)}
			}
			return runStructuredCommand[admission.ControlList](cmd, *site, req)
		},
	})
	list.Flags().IntVar(&limit, "limit", 0, "list at most this many, the first")
	show := withJSONOutput(&cobra.Command{
		Use:   "show <message-id>",
		Short: "Show a pending group control message, its text, and what approving it changes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStructuredCommand[admission.ControlDetails](cmd, *site, control.Request{Action: "controlmsg.show", Args: args})
		},
	})
	command.AddCommand(list, show, controlKeyCommand(site))
	var applied bool
	approve := &cobra.Command{
		Use:   "approve <message-id>",
		Short: "Apply a pending newgroup or rmgroup to the local catalogue",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			action := "controlmsg.approve"
			if applied {
				action = "controlmsg.applied"
			}
			return runControlCommand(cmd, *site, control.Request{Action: action, Args: args})
		},
	}
	approve.Flags().BoolVar(&applied, "applied", false, "record a checkgroups as applied, changing no group; its script does this")
	command.AddCommand(approve)
	command.AddCommand(&cobra.Command{
		Use:   "ignore <message-id>",
		Short: "Dismiss a pending proposal",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "controlmsg.ignore", Args: args})
		},
	})
	command.AddCommand(&cobra.Command{
		Use:   "checkgroups <message-id>",
		Short: "Print the shell script that applies a pending checkgroups",
		Long: `Print a POSIX shell script that brings the carried groups inside the scope
of a pending checkgroups in line with it, and changes nothing. The script
applies every change with one "group apply" command, fed by a
heredoc with one line per change, and then records the pending entry as
applied with "approve --applied".
Review and edit it, then run it with sh. GONN_SITE and GONN, when set,
replace the site directory and the gonn binary the script uses.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "controlmsg.checkgroups", Args: args})
		},
	})
	command.AddCommand(&cobra.Command{
		Use:   "forget <scope>...",
		Short: "Forget the applied checkgroups serial of a scope",
		Long: `Forget the serial of the last checkgroups applied for a scope, and when it
was signed, so that one with a smaller serial, or none, is listed again, and
a genuine one takes effect whenever it was signed. Use it after applying
a checkgroups with a wrong, too large serial, or when a hierarchy's
maintainer starts again at a smaller number. It changes no group.
Give the scope as "group control list" shows it on its "applied
checkgroups" line, without the serial and the time. Quote an excluded hierarchy, such
as '!de.alt', in the shell.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "controlmsg.forget", Args: args})
		},
	})
	return command
}

// groupApplyRequest reads a group apply batch and sends it whole, as one
// argument, so the daemon numbers the lines as the operator wrote them and
// checks them all before changing anything. A batch too large for one
// control request is refused here rather than cut off at the socket.
func groupApplyRequest(input io.Reader) (control.Request, error) {
	text, err := io.ReadAll(io.LimitReader(input, control.RequestSize+1))
	if err != nil {
		return control.Request{}, fmt.Errorf("read the change lines: %w", err)
	}
	if !utf8.Valid(text) {
		return control.Request{}, errors.New("the change lines are not UTF-8, which the control request needs; " +
			"write such a description to groups.yaml as !!binary and reload")
	}
	req := control.Request{Action: "group.apply", Args: []string{string(text)}}
	encoded, err := json.Marshal(req)
	if err != nil {
		return control.Request{}, err
	}
	if len(encoded) >= control.RequestSize {
		return control.Request{}, fmt.Errorf("change lines exceed the control request limit of %d MiB; split them into several batches", control.RequestSize>>20)
	}
	return req, nil
}

// checkDescriptionEncoding refuses a description that is not UTF-8. The
// control request is JSON, which would replace the other bytes; such a
// description is set in groups.yaml, as YAML binary.
func checkDescriptionEncoding(group, description string) error {
	if utf8.ValidString(description) {
		return nil
	}
	return fmt.Errorf("the description of group %s is not UTF-8, which the control request needs; "+
		"write it to groups.yaml as !!binary and reload", group)
}
