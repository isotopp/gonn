package main

import (
	"strconv"

	"github.com/spf13/cobra"

	"gonn/internal/control"
	"gonn/internal/reader"
)

func readerCommand(site *string) *cobra.Command {
	user := &cobra.Command{Use: "reader", Short: "Manage reader accounts and group access"}
	for _, operation := range []struct {
		name  string
		args  string
		count int
		short string
	}{
		{"groups", " <username> <patterns>", 2, "Replace a reader's group patterns"},
		{"moderates", " <username> <patterns>", 2, "Replace the patterns of the moderated groups a reader may approve posts for"},
		{"enable", " <username>", 1, "Enable reader login"},
		{"disable", " <username>", 1, "Disable reader login"},
		{"remove", " <username>", 1, "Remove a reader account"},
	} {
		command := &cobra.Command{
			Use:   operation.name + operation.args,
			Short: operation.short,
			Args:  cobra.ExactArgs(operation.count),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "user." + operation.name, Args: args})
			},
		}
		if operation.name == "remove" {
			asks(command, says("Remove reader %s and its post ownership (a new account of that name cannot cancel or supersede its posts), and its web reader data"))
		}
		user.AddCommand(command)
	}
	user.AddCommand(
		withJSONOutput(&cobra.Command{
			Use:   "list",
			Short: "List reader accounts and their group patterns",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[reader.AccountList](cmd, *site, control.Request{Action: "user.list"})
			},
		}),
		readerLimitCommand(site),
		readerPasswordCommand(site, "add", "Provision a reader account"),
		readerPasswordCommand(site, "rotate", "Replace a reader's password"),
	)
	return user
}

func readerLimitCommand(site *string) *cobra.Command {
	var posts, moderated uint
	var reset bool
	cmd := &cobra.Command{
		Use:   "limit <username>",
		Short: "Set how many posts a reader may make in an hour",
		Long: `Set how many posts a reader may make in an hour, in all sessions together.
0 is no limit. A limit that is not given stays as it is; --reset goes back to
reader.posts-per-hour and reader.moderated-posts-per-hour of the site.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			all, forwarded := "", ""
			if cmd.Flags().Changed("posts") {
				all = strconv.FormatUint(uint64(posts), 10)
			}
			if cmd.Flags().Changed("moderated-posts") {
				forwarded = strconv.FormatUint(uint64(moderated), 10)
			}
			if reset {
				all, forwarded = reader.SiteLimit, reader.SiteLimit
			}
			return runControlCommand(cmd, *site, control.Request{Action: "user.limit", Args: append(args, all, forwarded)})
		},
	}
	cmd.Flags().UintVar(&posts, "posts", 0, "most posts in an hour, or 0 for no limit")
	cmd.Flags().UintVar(&moderated, "moderated-posts", 0, "most posts forwarded to moderators in an hour, or 0 for no limit")
	cmd.Flags().BoolVar(&reset, "reset", false, "use the site's limits")
	cmd.MarkFlagsOneRequired("posts", "moderated-posts", "reset")
	cmd.MarkFlagsMutuallyExclusive("posts", "reset")
	cmd.MarkFlagsMutuallyExclusive("moderated-posts", "reset")
	return cmd
}

func readerPasswordCommand(site *string, action, description string) *cobra.Command {
	var passwordFile, patterns, moderates string
	cmd := &cobra.Command{
		Use:   action + " <username>",
		Short: description,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			secret, err := readPassword(cmd, passwordFile)
			if err != nil {
				return err
			}
			if action == "add" {
				args = append(args, patterns)
				if moderates != "" {
					args = append(args, moderates)
				}
			}
			return runControlCommand(cmd, *site, control.Request{Action: "user." + action, Args: append(args, secret)})
		},
	}
	cmd.Flags().StringVar(&passwordFile, "password-file", "", "read the password from a file, or use - for standard input")
	if action == "add" {
		cmd.Flags().StringVar(&patterns, "groups", "", "comma-separated group access patterns")
		cmd.Flags().StringVar(&moderates, "moderates", "", "comma-separated patterns of the moderated groups the reader may approve posts for")
	}
	return cmd
}
