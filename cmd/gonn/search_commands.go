package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/headerfollow"
	"github.com/isotopp/gonn/internal/management"
)

func searchCommand(site *string) *cobra.Command {
	search := &cobra.Command{Use: "search", Short: "Manage the header file that searches read"}
	enabled := func(value string) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, _ []string) error {
			return runControlCommand(cmd, *site, control.Request{Action: "config.set", Args: []string{"search.enabled", value}})
		}
	}
	status := control.Request{Action: "search.status"}
	search.AddCommand(
		withJSONOutput(&cobra.Command{
			Use:   "status",
			Short: "Show the header file's state, size and lag, and the searches",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[management.SearchStatus](cmd, *site, status)
			},
		}),
		&cobra.Command{
			Use:   "enable",
			Short: "Switch search on and make the header file",
			Long: "Set search.enabled to true, as gonn config set does. gonn then makes the\n" +
				"header file from the stored articles, beside its other work.\n" +
				"gonn search status shows how far it is.",
			Args: cobra.NoArgs,
			RunE: enabled("true"),
		},
		asks(&cobra.Command{
			Use:   "disable",
			Short: "Switch search off and delete the header file",
			Long: "Set search.enabled to false, as gonn config set does. gonn then deletes the\n" +
				"header file. The articles stay, and gonn search enable makes the file again.",
			Args: cobra.NoArgs,
			RunE: enabled("false"),
		}, func(cmd *cobra.Command, _ []string) (string, error) {
			file, err := structuredReply[management.SearchStatus](cmd, *site, status)
			return fmt.Sprintf("Switch search off and delete the header file with its %d rows", file.Rows), err
		}),
		&cobra.Command{
			Use:   "rebuild",
			Short: "Make the header file again",
			Long: "Make a new header file from the stored articles, beside other work. Searches\n" +
				"use the old one until the new one is complete and takes its place. The\n" +
				"command returns at once; gonn search status shows how far the new file is.\n" +
				"It fails if the disk has no room for both files.\n\n" +
				"gonn makes a damaged file again by itself, but at most once a day.",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "search.rebuild"})
			},
		},
	)
	return search
}

func (s *daemon) searchStatus(ctx context.Context) management.SearchStatus {
	return management.SearchStatusOf(s.headers.Stats(ctx))
}

func (s *daemon) rebuildHeaders() (string, error) {
	if err := s.headers.Rebuild(); errors.Is(err, headerfollow.ErrOff) {
		return "", errors.New("search is off, so there is no header file; gonn search enable makes one")
	} else if errors.Is(err, headerfollow.ErrNoRoom) {
		return "", fmt.Errorf("%w; gonn search disable deletes the old file, and gonn search enable then makes a new one", err)
	} else if err != nil {
		return "", err
	}
	return "gonn makes the header file again; gonn search status shows how far it is\n", nil
}
