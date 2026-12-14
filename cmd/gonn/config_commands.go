package main

import (
	"strings"

	"gonn/internal/site"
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
			Use:     "set <setting> <value>",
			Short:   "Validate, save, and activate a site setting",
			Long:    configSetLong(),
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

// configSetLong is the help of config set: the keys that reload applies,
// by section, from the settings table.
func configSetLong() string {
	var help strings.Builder
	help.WriteString("Set one of these site.yaml keys, which take effect at once (a section and key\n" +
		"are written section.key, such as articles.max-bytes):\n\n")
	for _, section := range site.SettableSections() {
		help.WriteString("  ")
		if section.Name != "" {
			help.WriteString(section.Name + ": ")
		}
		help.WriteString(strings.Join(section.Keys, ", ") + "\n")
	}
	help.WriteString("\nThe other keys take effect at a restart and are edited in site.yaml. A serve\n" +
		"flag or variable for the key beats site.yaml; config set still saves the value.")
	return help.String()
}
