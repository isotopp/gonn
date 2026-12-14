package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/admission"
	"gonn/internal/control"
)

func groupCommand(site *string) *cobra.Command {
	group := &cobra.Command{Use: "group", Short: "Manage carried newsgroups"}
	var moderated bool
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Carry a newsgroup",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{
				Action: "group.add",
				Args:   []string{args[0], strconv.FormatBool(moderated)},
			})
		},
	}
	add.Flags().BoolVar(&moderated, "moderated", false, "mark the newsgroup as moderated")
	var yes *bool
	apply := &cobra.Command{
		Use:   "apply",
		Short: "Apply add, remove and moderate lines from stdin in one change",
		Long: `Apply catalogue changes read from stdin, one per line:

  add <name> [moderated]
  remove <name>
  moderate <name> true|false

Blank lines and text from # to the end of a line are ignored. Every line is
checked first; if any fails, nothing changes and each failing line is named.
Otherwise groups.yaml is written once.

When the lines remove a group, it asks first on the controlling terminal,
since stdin holds the lines; --yes skips that, and without a controlling
terminal it goes ahead.`,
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
		withJSONOutput(&cobra.Command{
			Use:   "list",
			Short: "List carried groups and their moderation state",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[admission.GroupList](cmd, *site, control.Request{Action: "group.list"})
			},
		}),
		&cobra.Command{
			Use:   "moderate <name> <true|false>",
			Short: "Change the moderation state of a carried group",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "group.moderate", Args: args})
			},
		},
		asks(&cobra.Command{
			Use:   "remove <name>",
			Short: "Stop carrying a newsgroup",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "group.remove", Args: args})
			},
		}, says("Stop carrying group %s")),
	)
	return group
}

func groupControlCommand(site *string) *cobra.Command {
	command := &cobra.Command{Use: "control", Short: "Review pending group control messages"}
	var limit int
	list := &cobra.Command{
		Use:   "list",
		Short: "Count and list pending group control messages, oldest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req := control.Request{Action: "controlmsg.list"}
			if cmd.Flags().Changed("limit") {
				req.Args = []string{strconv.Itoa(limit)}
			}
			return runControlCommand(cmd, *site, req)
		},
	}
	list.Flags().IntVar(&limit, "limit", 0, "list at most this many, the oldest")
	command.AddCommand(list)
	for _, action := range []struct {
		name, usage, short string
	}{
		{"approve", "approve <message-id>", "Apply a pending proposal to the local catalogue"},
		{"ignore", "ignore <message-id>", "Dismiss a pending proposal"},
	} {
		command.AddCommand(&cobra.Command{
			Use:   action.usage,
			Short: action.short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "controlmsg." + action.name, Args: args})
			},
		})
	}
	command.AddCommand(&cobra.Command{
		Use:   "checkgroups <message-id>",
		Short: "Print the shell script that applies a pending checkgroups",
		Long: `Print a POSIX shell script that brings the carried groups inside the scope
of a pending checkgroups in line with it, and changes nothing. The script
applies every change with one "group apply" command, fed by a
heredoc with one line per change, and then ignores the pending entry.
Review and edit it, then run it with sh. GONN_SITE and GONN, when set,
replace the site directory and the gonn binary the script uses.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "controlmsg.checkgroups", Args: args})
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
