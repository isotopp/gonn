package main

import (
	"strconv"

	"github.com/spf13/cobra"
)

func groupCommand(site *string) *cobra.Command {
	group := &cobra.Command{Use: "group", Short: "Manage carried newsgroups"}
	var moderated bool
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Carry a newsgroup",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, controlRequest{
				Action: "group.add",
				Args:   []string{args[0], strconv.FormatBool(moderated)},
			})
		},
	}
	add.Flags().BoolVar(&moderated, "moderated", false, "mark the newsgroup as moderated")
	group.AddCommand(
		add,
		&cobra.Command{
			Use:   "list",
			Short: "List carried groups and their moderation state",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "group.list"})
			},
		},
		&cobra.Command{
			Use:   "moderate <name> <true|false>",
			Short: "Change the moderation state of a carried group",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "group.moderate", Args: args})
			},
		},
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Stop carrying a newsgroup",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "group.remove", Args: args})
			},
		},
	)
	return group
}

func groupControlCommand(site *string) *cobra.Command {
	command := &cobra.Command{Use: "controlmsg", Short: "Review pending group control messages"}
	for _, action := range []struct {
		name, usage, short string
		args               cobra.PositionalArgs
	}{
		{"list", "list", "List pending group control messages", cobra.NoArgs},
		{"approve", "approve <message-id>", "Apply a pending proposal to the local catalogue", cobra.ExactArgs(1)},
		{"ignore", "ignore <message-id>", "Dismiss a pending proposal", cobra.ExactArgs(1)},
	} {
		command.AddCommand(&cobra.Command{
			Use:   action.usage,
			Short: action.short,
			Args:  action.args,
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "controlmsg." + action.name, Args: args})
			},
		})
	}
	return command
}
