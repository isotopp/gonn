package main

import (
	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
)

func peerUserCommand(site *string) *cobra.Command {
	user := &cobra.Command{Use: "user", Short: "Manage dedicated subscription logins"}
	user.AddCommand(
		peerUserPasswordCommand(site, "add", "Provision a subscription-only login"),
		peerUserPasswordCommand(site, "rotate", "Replace the password for a subscription login"),
		&cobra.Command{
			Use:   "remove <peer> <username>",
			Short: "Revoke a subscription-only login",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "peer.user.remove", Args: args})
			},
		},
		&cobra.Command{
			Use:   "list <peer>",
			Short: "List dedicated subscription usernames",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "peer.user.list", Args: args})
			},
		},
	)
	return user
}

func peerUserPasswordCommand(site *string, action, description string) *cobra.Command {
	var passwordFile string
	command := &cobra.Command{
		Use:   action + " <peer> <username>",
		Short: description,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			secret, err := readPassword(cmd, passwordFile)
			if err != nil {
				return err
			}
			return runControlCommand(cmd, *site, control.Request{Action: "peer.user." + action, Args: append(args, secret)})
		},
	}
	command.Flags().StringVar(&passwordFile, "password-file", "", "read the password from a file, or use - for standard input")
	return command
}
