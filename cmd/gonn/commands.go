package main

import (
	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
)

// controlCommands returns the commands that talk to the running site, one
// per noun.
func controlCommands(site *string) []*cobra.Command {
	stats := withJSONOutput(&cobra.Command{
		Use:   "stats",
		Short: "Show the running site's status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStructuredCommand[statsReply](cmd, *site, control.Request{Action: "stats"})
		},
	})
	reload := &cobra.Command{
		Use:   "reload",
		Short: "Load valid settings from the site's configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "reload"})
		},
	}
	return []*cobra.Command{
		stats, reload, configCommand(site), groupCommand(site), peerCommand(site), readerCommand(site), storageCommand(site),
		searchCommand(site), spamCommand(site), moderatorsCommand(site), motdCommand(site), mailCommand(site), adminCommand(site),
	}
}
