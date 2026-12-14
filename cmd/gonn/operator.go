package main

import (
	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"gonn/internal/control"
)

func operatorCommand(site *string) *cobra.Command {
	operator := &cobra.Command{Use: "operator", Short: "Manage site-wide settings"}
	config := &cobra.Command{Use: "config", Short: "Manage the running site's configuration"}
	config.AddCommand(
		&cobra.Command{
			Use:   "show",
			Short: "Show the running site's active settings as YAML",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "config.show"})
			},
		},
		&cobra.Command{
			Use:   "set <setting> <value>",
			Short: "Validate, save, and activate a site setting",
			Long: "Set path-identity, mail-complaints-to, or a dotted YAML key under articles, transit, reader, management, or tls.\n" +
				"Paths under paths require a restart and are edited in site.yaml.",
			Example: "  gonn operator config set transit.implicit-tls 127.0.0.1:2563",
			Args:    cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "config.set", Args: args})
			},
		},
	)
	operator.AddCommand(config, groupCommand(site), groupControlCommand(site), expiryCommand(site))
	return operator
}

func expiryCommand(site *string) *cobra.Command {
	return &cobra.Command{
		Use:   "expire",
		Short: "Clear expired articles, history, and delivery work",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "operator.expire"})
		},
	}
}

func (s *daemon) showConfig() (string, error) {
	data, err := yaml.Marshal(s.cfg)
	return string(data), err
}
