package main

import (
	"gonn/internal/sitefile"

	"github.com/spf13/cobra"
)

func configCommand(site *string) *cobra.Command {
	config := &cobra.Command{Use: "config", Short: "Manage the running site's configuration"}
	config.AddCommand(
		&cobra.Command{
			Use:   "show",
			Short: "Show the running site's active settings as YAML",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "config.show"})
			},
		},
		&cobra.Command{
			Use:   "set <setting> <value>",
			Short: "Validate, save, and activate a site setting",
			Long: "Set path-identity, mail-complaints-to, or a dotted YAML key under articles, transit, reader, management, or tls.\n" +
				"Paths under paths require a restart and are edited in site.yaml.",
			Example: "  gonn config set transit.implicit-tls 127.0.0.1:2563",
			Args:    cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "config.set", Args: args})
			},
		},
	)
	return config
}

func (s *daemon) showConfig() (string, error) {
	data, err := sitefile.MarshalYAML(s.cfg)
	return string(data), err
}
