package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"gonn/internal/control"
	"gonn/internal/nntp"
	"gonn/internal/sitefile"
)

// noMotd is what motd show prints when no message is set.
const noMotd = "no message of the day is set\n"

func motdCommand(site *string) *cobra.Command {
	motd := &cobra.Command{
		Use:   "motd",
		Short: "Manage the message of the day readers get from LIST MOTD",
		Long: "Manage the message of the day, which readers get from LIST MOTD. It is kept\n" +
			"in nnrp/motd.txt in the site directory (paths.nnrp): UTF-8 without control\n" +
			"characters other than TAB and line ends, at most 64 KiB.",
	}
	var file string
	set := &cobra.Command{
		Use:   "set",
		Short: "Replace the message of the day from a file or standard input",
		Long: "Replace the message of the day with the contents of --file, or of standard\n" +
			"input without it, save it to motd.txt and apply it at once. An empty input\n" +
			"sets an empty message.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			input := cmd.InOrStdin()
			if file != "" {
				opened, err := os.Open(file)
				if err != nil {
					return err
				}
				defer opened.Close()
				input = opened
			}
			data, err := io.ReadAll(io.LimitReader(input, nntp.MaxMotdBytes+1))
			if err != nil {
				return err
			}
			// Checked here too: the request is JSON, which would replace
			// bytes that are not UTF-8 before the daemon saw them.
			if _, err := nntp.ParseMotd(data); err != nil {
				return err
			}
			return runControlCommand(cmd, *site, control.Request{Action: "motd.set", Args: []string{string(data)}})
		},
	}
	set.Flags().StringVar(&file, "file", "", "read the message from this file instead of standard input")
	motd.AddCommand(
		&cobra.Command{
			Use:   "show",
			Short: "Print the message of the day",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "motd.show"})
			},
		},
		set,
		&cobra.Command{
			Use:   "clear",
			Short: "Remove the message of the day",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "motd.clear"})
			},
		},
	)
	return motd
}

// motdAction requires the daemon's mutex. It runs motd.show, motd.set and
// motd.clear; set and clear save motd.txt and hand the NNTP sessions the
// new message.
func (s *daemon) motdAction(action string, args []string) (string, error) {
	switch action {
	case "motd.show":
		if len(args) != 0 {
			return "", errors.New("motd show takes no arguments")
		}
		if !s.motd.IsSet() {
			return noMotd, nil
		}
		return s.motd.Text(), nil
	case "motd.set":
		if len(args) != 1 {
			return "", errors.New("motd.set requires the message")
		}
		motd, err := nntp.ParseMotd([]byte(args[0]))
		if err != nil {
			return "", err
		}
		if err := s.replaceNNRPFile(nntp.MotdFile, motd.Text()); err != nil {
			return "", err
		}
		s.motd = motd
	case "motd.clear":
		if len(args) != 0 {
			return "", errors.New("motd clear takes no arguments")
		}
		if err := sitefile.RemoveFile(filepath.Join(s.nnrpDir(), nntp.MotdFile)); err != nil {
			return "", err
		}
		s.motd = nntp.Motd{}
	default:
		return "", fmt.Errorf("unknown control action %q", action)
	}
	s.access.Publish(s.sessionSettings())
	return "", nil
}
