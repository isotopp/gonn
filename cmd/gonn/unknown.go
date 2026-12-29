package main

import (
	"context"
	"errors"
	"slices"

	"github.com/spf13/cobra"

	"gonn/internal/admission"
	"gonn/internal/control"
)

func groupUnknownCommand(site *string) *cobra.Command {
	unknown := &cobra.Command{Use: "unknown", Short: "Review the groups that articles name and the site does not carry"}
	var all bool
	list := withJSONOutput(&cobra.Command{
		Use:   "list",
		Short: "List the unknown groups that gonn proposes, and what to do with each",
		Long: `List the groups that gonn proposes, by name, with the default decision and its
reason. A group is a proposal if a newgroup for it waits for review, or after 3
articles of 2 authors. Groups that the site carries, or that the junk list has,
are not shown. With --all, list the other groups that articles named too.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req := control.Request{Action: "group.unknown.list"}
			if all {
				req.Args = []string{"all"}
			}
			return runStructuredCommand[admission.UnknownGroups](cmd, *site, req)
		},
	})
	list.Flags().BoolVar(&all, "all", false, "list also groups that are no proposals yet")
	unknown.AddCommand(list)
	return unknown
}

func (s *daemon) listUnknown(ctx context.Context, args []string) (admission.UnknownGroups, error) {
	all := slices.Equal(args, []string{"all"})
	if len(args) != 0 && !all {
		return admission.UnknownGroups{}, errors.New("expected at most the word all")
	}
	return s.admission.ListUnknownGroups(ctx, all)
}
