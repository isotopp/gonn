package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/sitefile"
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
			"input without it, save it and apply it at once. An empty input sets an empty\n" +
			"message.",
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
			data, err := io.ReadAll(io.LimitReader(input, reader.MaxMotdBytes+1))
			if err != nil {
				return err
			}
			// Checked here too: the request is JSON, which would replace
			// bytes that are not UTF-8 before the daemon saw them.
			if _, err := reader.ParseMotd(data); err != nil {
				return err
			}
			return runControlCommand(cmd, *site, control.Request{Action: "motd.set", Args: []string{string(data)}})
		},
	}
	set.Flags().StringVar(&file, "file", "", "read the message from this file instead of standard input")
	motd.AddCommand(
		withJSONOutput(&cobra.Command{
			Use:   "show",
			Short: "Print the message of the day",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[motdReply](cmd, *site, control.Request{Action: "motd.show"})
			},
		}),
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

// motdReply is the reply of motd.show.
type motdReply struct{ siteText }

func (r motdReply) Text() string {
	if !r.Set {
		return noMotd
	}
	return r.Content
}

func (s *daemon) showMotd(args []string) (motdReply, error) {
	if len(args) != 0 {
		return motdReply{}, errors.New("motd show takes no arguments")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return motdReply{siteText{s.motd.IsSet(), s.motd.Text(), s.checkMotdLoaded() != nil}}, nil
}

// motdAction requires the daemon's mutex. It runs motd.set and motd.clear,
// which save motd.txt and hand the NNTP sessions the new message.
func (s *daemon) motdAction(action string, args []string) (string, error) {
	switch action {
	case "motd.set":
		if len(args) != 1 {
			return "", errors.New("motd.set requires the message")
		}
		motd, err := reader.ParseMotd([]byte(args[0]))
		if err != nil {
			return "", refuseText(err)
		}
		if err := s.checkMotdLoaded(); err != nil {
			return "", err
		}
		if err := s.replaceNNRPFile(reader.MotdFile, motd.Text()); err != nil {
			return "", err
		}
		s.motd = motd
	case "motd.clear":
		if len(args) != 0 {
			return "", errors.New("motd clear takes no arguments")
		}
		if err := s.checkMotdLoaded(); err != nil {
			return "", err
		}
		if err := sitefile.RemoveFile(filepath.Join(s.nnrpDir(), reader.MotdFile)); err != nil {
			return "", err
		}
		s.motd = reader.Motd{}
	default:
		return "", fmt.Errorf("unknown control action %q", action)
	}
	s.readerCore.Publish(s.readerSettings())
	return "", nil
}

// checkMotdLoaded requires the daemon's mutex. It refuses to change a motd.txt
// with changes that are not loaded.
func (s *daemon) checkMotdLoaded() error {
	return sitefile.CheckLoaded(filepath.Join(s.nnrpDir(), reader.MotdFile), func() (bool, error) {
		file, err := reader.LoadMotd(s.nnrpDir())
		return file == s.motd, err
	})
}
