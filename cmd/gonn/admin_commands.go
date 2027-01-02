package main

import (
	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/control"
)

func adminCommand(site *string) *cobra.Command {
	admin := &cobra.Command{Use: "admin", Short: "Manage admin accounts, and see who changed the site"}
	admin.AddCommand(accountCommands(site, "admin.", []accountOperation{
		{name: "access", args: " <name> <full|read-only>", count: 2, short: "Give an admin full access, or only the statistics"},
		{name: "enable", args: " <name>", count: 1, short: "Enable admin login"},
		{name: "disable", args: " <name>", count: 1, short: "Disable admin login, and end all sessions"},
		{name: "remove", args: " <name>", count: 1, short: "Remove an admin account, and end all sessions",
			question: "Remove admin %s"},
	})...)
	admin.AddCommand(
		withJSONOutput(&cobra.Command{
			Use:   "list",
			Short: "List admin accounts and their access",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[admins.AccountList](cmd, *site, control.Request{Action: "admin.list"})
			},
		}),
		adminAddCommand(site),
		sendsPassword(site, &cobra.Command{Use: "rotate <name>", Short: "Replace an admin's password, and end all sessions"},
			"admin.rotate", onlyName),
		adminLogCommand(site),
	)
	return admin
}

func adminAddCommand(site *string) *cobra.Command {
	var readOnly bool
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Make an admin account",
		Long: `Make an account for the web admin interface. It has full access, unless you give
--read-only: then it sees the statistics and nothing else.`,
	}
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "let the account see only the statistics")
	return sendsPassword(site, cmd, "admin.add", func(name string) []string {
		access := admins.Full
		if readOnly {
			access = admins.ReadOnly
		}
		return []string{name, string(access)}
	})
}

// changeAdmins requires the daemon's mutex. It runs an admin account command,
// and the web admin interface has the result at once.
func (s *daemon) changeAdmins(action string, args []string) (string, error) {
	next, err := s.admins.Accounts().Change(s.site, action, args)
	if err != nil {
		return "", err
	}
	s.admins.Publish(next)
	return "", nil
}
