package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"gonn/internal/control"
)

// controlCommands returns the commands that talk to the running site, one
// per noun. The paths they replaced in the operator-interface epic stay
// for one release as hidden, warning copies (deprecatedAlias); a command
// added to a noun's constructor appears under its old path too.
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
	// group control is added here rather than in groupCommand, so the old
	// "operator group" alias does not grow a path that never existed. The same
	// goes for the keys and "operator controlmsg".
	group := groupCommand(site)
	groupControl := groupControlCommand(site)
	groupControl.AddCommand(controlKeyCommand(site))
	group.AddCommand(groupControl)
	return []*cobra.Command{
		stats, reload, configCommand(site), group, peerCommand(site), readerCommand(site), storageCommand(site),
		moderatorsCommand(site), motdCommand(site), mailCommand(site),
		operatorAlias(site),
		hidden(deprecatedAlias(renamed(readerCommand(site), "user"), "reader")),
	}
}

// operatorAlias is the old "operator" command, whose children all moved.
// It is hidden from --help; its own help still lists the old paths.
func operatorAlias(site *string) *cobra.Command {
	operator := &cobra.Command{
		Use:    "operator",
		Short:  "Deprecated: use group, config, and storage expire",
		Long:   "The operator commands moved and go in the next release:\noperator group is group, operator controlmsg is group control,\noperator expire is storage expire, and operator config is config.",
		Hidden: true,
	}
	operator.AddCommand(
		deprecatedAlias(configCommand(site), "config"),
		deprecatedAlias(groupCommand(site), "group"),
		deprecatedAlias(renamed(groupControlCommand(site), "controlmsg"), "group control"),
		deprecatedAlias(expiryCommand(site), "storage expire"),
	)
	return operator
}

// deprecatedAlias makes old, a fresh copy of the command tree that now sits
// at newPath, into its old path: every runnable command in it first
// prints one line to standard error naming its new path, then does the
// same as the new path.
func deprecatedAlias(old *cobra.Command, newPath string) *cobra.Command {
	var wrap func(*cobra.Command)
	wrap = func(c *cobra.Command) {
		if run := c.RunE; run != nil {
			c.RunE = func(cmd *cobra.Command, args []string) error {
				moved := cmd.Root().Name() + " " + newPath + strings.TrimPrefix(cmd.CommandPath(), old.CommandPath())
				fmt.Fprintf(cmd.ErrOrStderr(), "gonn: %s is deprecated and goes in the next release; use %s\n", cmd.CommandPath(), moved)
				return run(cmd, args)
			}
		}
		for _, child := range c.Commands() {
			wrap(child)
		}
	}
	wrap(old)
	return old
}

func hidden(cmd *cobra.Command) *cobra.Command {
	cmd.Hidden = true
	return cmd
}

// renamed gives cmd the name it had under its old path, keeping its
// argument usage.
func renamed(cmd *cobra.Command, name string) *cobra.Command {
	cmd.Use = name + strings.TrimPrefix(cmd.Use, cmd.Name())
	return cmd
}
