package main

import (
	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
)

// What the commands for reader accounts and for admin accounts have in common.

// accountOperation is a command that sends its arguments as they are. It is
// called name, and takes count arguments, which args shows. If question is set,
// the command asks it first, with the name of the account.
type accountOperation struct {
	name     string
	args     string
	count    int
	short    string
	question string
}

// accountCommands makes a command of each operation. Its control action is
// prefix with the name of the operation.
func accountCommands(site *string, prefix string, operations []accountOperation) []*cobra.Command {
	var commands []*cobra.Command
	for _, operation := range operations {
		command := &cobra.Command{
			Use:   operation.name + operation.args,
			Short: operation.short,
			Args:  cobra.ExactArgs(operation.count),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: prefix + operation.name, Args: args})
			},
		}
		if operation.question != "" {
			asks(command, says(operation.question))
		}
		commands = append(commands, command)
	}
	return commands
}

// sendsPassword makes cmd, which takes the name of an account, read a password
// from the terminal or from --password-file, and send action with what arguments
// returns and then the password.
func sendsPassword(site *string, cmd *cobra.Command, action string, arguments func(name string) []string) *cobra.Command {
	var passwordFile string
	cmd.Args = cobra.ExactArgs(1)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		secret, err := readPassword(cmd, passwordFile)
		if err != nil {
			return err
		}
		return runControlCommand(cmd, *site, control.Request{Action: action, Args: append(arguments(args[0]), secret)})
	}
	cmd.Flags().StringVar(&passwordFile, "password-file", "", "read the password from a file, or use - for standard input")
	return cmd
}

// onlyName is for sendsPassword, for a command that sends nothing else.
func onlyName(name string) []string { return []string{name} }
