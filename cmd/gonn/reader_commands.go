package main

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/reader"
)

func readerCommand(site *string) *cobra.Command {
	user := &cobra.Command{Use: "reader", Short: "Manage reader accounts and group access"}
	user.AddCommand(accountCommands(site, "user.", []accountOperation{
		{name: "groups", args: " <username> <patterns>", count: 2, short: "Replace a reader's group patterns"},
		{name: "moderates", args: " <username> <patterns>", count: 2, short: "Replace the patterns of the moderated groups a reader may approve posts for"},
		{name: "enable", args: " <username>", count: 1, short: "Enable reader login"},
		{name: "disable", args: " <username>", count: 1, short: "Disable reader login"},
		{name: "remove", args: " <username>", count: 1, short: "Remove a reader account",
			question: "Remove reader %s and its post ownership (a new account of that name cannot cancel or supersede its posts), and its web reader data"},
	})...)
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
		readerAddCommand(site),
		sendsPassword(site, &cobra.Command{Use: "rotate <username>", Short: "Replace a reader's password"}, "user.rotate", onlyName),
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

func readerAddCommand(site *string) *cobra.Command {
	var patterns, moderates string
	cmd := &cobra.Command{Use: "add <username>", Short: "Provision a reader account"}
	cmd.Flags().StringVar(&patterns, "groups", "", "comma-separated group access patterns")
	cmd.Flags().StringVar(&moderates, "moderates", "", "comma-separated patterns of the moderated groups the reader may approve posts for")
	return sendsPassword(site, cmd, "user.add", func(name string) []string {
		if moderates == "" {
			return []string{name, patterns}
		}
		return []string{name, patterns, moderates}
	})
}
