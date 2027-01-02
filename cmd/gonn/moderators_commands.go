package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/sitefile"
)

const noModerators = "no moderators list is set"

func moderatorsCommand(site *string) *cobra.Command {
	command := &cobra.Command{
		Use:   "moderators",
		Short: "Manage the submission addresses of moderated groups",
		Long: `Manage the moderators list, which says to which address a post to a
moderated group goes. It is kept in nnrp/moderators in the site directory
(paths.nnrp), one line per entry; readers get it from LIST MODERATORS:

  <patterns>:<address>

The first line whose group patterns match the group counts. In the
address, %s stands for the group's name with dots changed to dashes, and
%% for a percent sign. Blank lines and lines that start with # are ignored.`,
	}
	command.AddCommand(
		withJSONOutput(&cobra.Command{
			Use:   "show",
			Short: "Print the moderators list",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[moderatorsReply](cmd, *site, control.Request{Action: "moderators.show"})
			},
		}),
		&cobra.Command{
			Use:   "set",
			Short: "Replace the moderators list from standard input",
			Long: "Replace the moderators list with standard input, save it and apply it at\n" +
				"once. A list with an invalid line is refused and changes nothing.",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), moderators.MaxBytes+1))
				if err != nil {
					return err
				}
				// Checked here too: the request is JSON, which would replace
				// bytes that are not UTF-8 before the daemon saw them.
				if _, err := moderators.Parse(data); err != nil {
					return err
				}
				return runControlCommand(cmd, *site, control.Request{Action: "moderators.set", Args: []string{string(data)}})
			},
		},
		&cobra.Command{
			Use:   "clear",
			Short: "Remove the moderators list",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "moderators.clear"})
			},
		},
		&cobra.Command{
			Use:   "address <group>",
			Short: "Print the address a post to a moderated group goes to",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "moderators.address", Args: args})
			},
		},
	)
	return command
}

// siteText is a text that an operator writes as a whole, as gonn uses it.
type siteText struct {
	// Set is false if there is none, which is not the same as an empty one.
	Set     bool   `json:"set"`
	Content string `json:"text"`
	// Unloaded is set if somebody has changed the file by hand and gonn has not read
	// that. Until a reload, no command saves the text.
	Unloaded bool `json:"unloaded"`
}

// moderatorsReply is the reply of moderators.show.
type moderatorsReply struct{ siteText }

func (r moderatorsReply) Text() string {
	if !r.Set {
		return noModerators + "\n"
	}
	return r.Content
}

func (s *daemon) showModerators(args []string) (moderatorsReply, error) {
	if len(args) != 0 {
		return moderatorsReply{}, errors.New("moderators show takes no arguments")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return moderatorsReply{siteText{s.moderators.IsSet(), s.moderators.Text(), s.checkModeratorsLoaded() != nil}}, nil
}

// moderatorsAction requires the daemon's mutex. It runs the moderators
// actions; set and clear save the file, and handle then publishes the
// session settings.
func (s *daemon) moderatorsAction(action string, args []string) (string, error) {
	switch action {
	case "moderators.address":
		// The second argument is a list to try instead of the one in use.
		if len(args) != 1 && len(args) != 2 {
			return "", errors.New("moderators address requires a group")
		}
		if !groups.ValidName(args[0]) {
			return "", fmt.Errorf("invalid group name %q", args[0])
		}
		list := s.moderators
		if len(args) == 2 {
			var err error
			if list, err = moderators.Parse([]byte(args[1])); err != nil {
				return "", refuseText(err)
			}
		}
		if !list.IsSet() {
			return "", errors.New(noModerators)
		}
		address, err := list.Address(args[0])
		if err != nil {
			return "", err
		}
		return address + "\n", nil
	case "moderators.set":
		if len(args) != 1 {
			return "", errors.New("moderators.set requires the list")
		}
		list, err := moderators.Parse([]byte(args[0]))
		if err != nil {
			return "", refuseText(err)
		}
		if err := s.checkModeratorsLoaded(); err != nil {
			return "", err
		}
		if err := s.replaceNNRPFile(moderators.File, list.Text()); err != nil {
			return "", err
		}
		s.moderators = list
		return "", nil
	case "moderators.clear":
		if len(args) != 0 {
			return "", errors.New("moderators clear takes no arguments")
		}
		if err := s.checkModeratorsLoaded(); err != nil {
			return "", err
		}
		if err := sitefile.RemoveFile(filepath.Join(s.nnrpDir(), moderators.File)); err != nil {
			return "", err
		}
		s.moderators = moderators.List{}
		return "", nil
	default:
		return "", fmt.Errorf("unknown control action %q", action)
	}
}

// checkModeratorsLoaded requires the daemon's mutex. It refuses to change a
// moderators list with changes that are not loaded.
func (s *daemon) checkModeratorsLoaded() error {
	return sitefile.CheckLoaded(filepath.Join(s.nnrpDir(), moderators.File), func() (bool, error) {
		file, err := moderators.Load(s.nnrpDir())
		return file.IsSet() == s.moderators.IsSet() && file.Text() == s.moderators.Text(), err
	})
}
