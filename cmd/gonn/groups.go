package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"gonn/internal/groups"
	"gonn/internal/sitefile"
)

const groupFile = "groups.yaml"

type groupFileContents struct {
	Groups  []groups.Group        `yaml:"groups"`
	Pending []groupControlMessage `yaml:"pending,omitempty"`
}

func readGroupCatalogue(site string) (groups.Catalogue, []groupControlMessage, error) {
	filename := sitefile.Path(site, groupFile)
	f, err := os.Open(filename)
	if errors.Is(err, os.ErrNotExist) {
		return groups.Catalogue{}, nil, nil
	}
	if err != nil {
		return groups.Catalogue{}, nil, err
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	var contents groupFileContents
	if err := decoder.Decode(&contents); err != nil {
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("expected one YAML document")
		}
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	catalogue, err := groups.NewCatalogue(contents.Groups)
	if err != nil {
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	if err := validateGroupControlMessages(contents.Pending); err != nil {
		return groups.Catalogue{}, nil, fmt.Errorf("%s: %w", filename, err)
	}
	return catalogue, contents.Pending, nil
}

func groupCommand(site *string) *cobra.Command {
	group := &cobra.Command{Use: "group", Short: "Manage carried newsgroups"}
	var moderated bool
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Carry a newsgroup",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, controlRequest{
				Action: "group.add",
				Args:   []string{args[0], strconv.FormatBool(moderated)},
			})
		},
	}
	add.Flags().BoolVar(&moderated, "moderated", false, "mark the newsgroup as moderated")
	group.AddCommand(
		add,
		&cobra.Command{
			Use:   "list",
			Short: "List carried groups and their moderation state",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "group.list"})
			},
		},
		&cobra.Command{
			Use:   "moderate <name> <true|false>",
			Short: "Change the moderation state of a carried group",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "group.moderate", Args: args})
			},
		},
		&cobra.Command{
			Use:   "remove <name>",
			Short: "Stop carrying a newsgroup",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "group.remove", Args: args})
			},
		},
	)
	return group
}

func (s *controlServer) listGroups() string {
	var output strings.Builder
	for _, group := range s.groups.Entries() {
		state := "unmoderated"
		if group.Moderated {
			state = "moderated"
		}
		fmt.Fprintf(&output, "%s\t%s\n", group.Name, state)
	}
	return output.String()
}

func (s *controlServer) setGroup(args []string, create bool) (string, error) {
	if len(args) != 2 {
		return "", errors.New("expected a group name and a moderation state")
	}
	name := args[0]
	_, found := s.groups.Lookup(name)
	if create && found {
		return "", fmt.Errorf("group %q is already carried", name)
	}
	if !create && !found {
		return "", fmt.Errorf("group %q is not carried", name)
	}
	moderated, err := strconv.ParseBool(args[1])
	if err != nil {
		return "", fmt.Errorf("moderation state must be a boolean: %w", err)
	}
	next, err := s.groups.WithGroup(groups.Group{Name: name, Moderated: moderated})
	if err != nil {
		return "", err
	}
	if err := s.saveGroups(next); err != nil {
		return "", err
	}
	return name + "\n", nil
}

func (s *controlServer) removeGroup(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("expected a group name")
	}
	name := args[0]
	if _, found := s.groups.Lookup(name); !found {
		return "", fmt.Errorf("group %q is not carried", name)
	}
	if err := s.saveGroups(s.groups.WithoutGroup(name)); err != nil {
		return "", err
	}
	return name + "\n", nil
}

func (s *controlServer) saveGroups(next groups.Catalogue) error {
	return s.saveGroupReview(next, s.groupControls)
}
