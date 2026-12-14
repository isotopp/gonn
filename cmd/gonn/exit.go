package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// The exit codes of gonn, the same for every command (docs/reference/cli.md).
const (
	exitOK          = 0
	exitFailed      = 1 // the operation failed or was refused
	exitUsage       = 2 // unknown command or flag, wrong arguments
	exitUnreachable = 3 // the running site cannot be reached
)

// usageError is a command line the command cannot run: an unknown command
// or flag, a bad flag value, or the wrong arguments. gonn exits 2 for it.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// usageErrorf returns a usage error. A command returns one for a command
// line it refuses before doing anything, such as a flag combination it
// does not support.
func usageErrorf(format string, args ...any) error {
	return usageError{fmt.Errorf(format, args...)}
}

// unreachableError is a running site the client cannot reach: no
// .control-address, no socket, or a refused or timed-out connection. gonn
// exits 3 for it. An error the daemon answers with is not one.
type unreachableError struct{ err error }

func (e unreachableError) Error() string { return e.err.Error() }
func (e unreachableError) Unwrap() error { return e.err }

// unreachable marks err, keeping its text, as a site that cannot be
// reached.
func unreachable(err error) error { return unreachableError{err} }

// exitCode maps an error from a command to the code gonn exits with.
func exitCode(err error) int {
	var usage usageError
	var unreached unreachableError
	switch {
	case err == nil:
		return exitOK
	case errors.As(err, &usage):
		return exitUsage
	case errors.As(err, &unreached):
		return exitUnreachable
	default:
		return exitFailed
	}
}

// run runs root with args, reports an error on stderr and returns the exit
// code.
func run(ctx context.Context, root *cobra.Command, args []string, stderr io.Writer) int {
	err := unknownCommand(root, args)
	if err == nil {
		root.SetArgs(args)
		err = root.ExecuteContext(ctx)
	}
	if err != nil {
		fmt.Fprintln(stderr, "gonn:", err)
	}
	return exitCode(err)
}

// unknownCommand returns a usage error when args name no command. cobra
// itself reports an unknown command only at the root; under a command that
// only holds others, such as group, it would print that command's help and
// succeed.
func unknownCommand(root *cobra.Command, args []string) error {
	// cobra adds the help command and flags as it executes; Find needs them.
	root.InitDefaultHelpCmd()
	cmd, rest, err := root.Find(args)
	if err != nil {
		return usageError{err}
	}
	if cmd.Runnable() {
		return nil
	}
	cmd.InitDefaultHelpFlag()
	if err := cmd.ParseFlags(rest); err != nil {
		return usageError{err}
	}
	if extra := cmd.Flags().Args(); len(extra) > 0 {
		return usageErrorf("unknown command %q for %q", extra[0], cmd.CommandPath())
	}
	return nil
}

// markUsageErrors makes cobra's own checks of the command line, of flags
// and arguments, return usage errors throughout the tree under root.
func markUsageErrors(root *cobra.Command) {
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Runnable() {
			args := c.Args
			if args == nil {
				args = cobra.ArbitraryArgs
			}
			// cobra checks required flags only after the persistent
			// pre-run hook and returns a plain error; checking them here
			// with the arguments makes them a usage error and runs them
			// before anything else.
			c.Args = func(cmd *cobra.Command, a []string) error {
				for _, check := range []func() error{
					func() error { return args(cmd, a) },
					cmd.ValidateRequiredFlags,
					cmd.ValidateFlagGroups,
				} {
					if err := check(); err != nil {
						return usageError{err}
					}
				}
				return nil
			}
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(root)
}
