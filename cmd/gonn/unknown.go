package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/proposals"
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
	unknown.AddCommand(list, unknownReviewCommand(site), unknownCreateCommand(site), unknownJunkCommand(site))
	return unknown
}

func (s *daemon) listUnknown(ctx context.Context, args []string) (admission.UnknownGroups, error) {
	all := slices.Equal(args, []string{"all"})
	if len(args) != 0 && !all {
		return admission.UnknownGroups{}, errors.New("expected at most the word all")
	}
	return s.admission.ListUnknownGroups(ctx, all)
}

func unknownCreateCommand(site *string) *cobra.Command {
	var like, moderated bool
	create := &cobra.Command{
		Use:   "create <group>...",
		Short: "Create unknown groups, as the newgroups that wait for them say",
		Long: `Create groups that articles or newgroups named, all or none. Each gets the
moderation and the description of the newgroup that waits for it, which is then
resolved. --moderated or --moderated=false says it for all of them instead. If no
newgroup waits and all articles of a group are approved, the group may be
moderated: the command asks on a terminal, and needs the flag otherwise.

With --like, create the group and all other proposals in its hierarchy, all or
none. The command shows them and asks once on a terminal. A group with nothing but
approved articles is then moderated. That is refused in a hierarchy with a key
that is on.

Create a group that gonn has not seen with "group add".`,
		Args: cobra.MinimumNArgs(1),
	}
	create.Flags().BoolVar(&like, "like", false, "create all proposals in the hierarchy of the group too")
	create.Flags().BoolVar(&moderated, "moderated", false, "whether the groups are moderated, whatever a newgroup says")
	yes := yesFlag(create)
	create.RunE = func(cmd *cobra.Command, args []string) error {
		stated := cmd.Flags().Changed("moderated")
		if like {
			if len(args) != 1 || stated {
				return usageErrorf("--like takes one group, and no --moderated")
			}
			shown := ""
			if !*yes {
				err := confirm(cmd, false, func() (string, error) {
					list, err := structuredReply[admission.UnknownGroups](cmd, *site, control.Request{Action: "group.unknown.like", Args: args})
					shown = admission.ChoiceOf(list.Groups)
					return likeQuestion(list), err
				})
				if err != nil {
					return err
				}
			}
			return runControlCommand(cmd, *site, control.Request{Action: "group.unknown.create-like", Args: []string{shown, args[0]}})
		}
		request := control.Request{Action: "group.unknown.create", Args: []string{""}}
		for _, name := range args {
			switch {
			case stated:
				name = withModeration(name, moderated)
			case !*yes:
				var err error
				if name, err = askModerated(cmd, *site, name); err != nil {
					return err
				}
			}
			request.Args = append(request.Args, name)
		}
		return runControlCommand(cmd, *site, request)
	}
	return create
}

// withModeration is a group for the action group.unknown.create.
func withModeration(name string, moderated bool) string {
	if moderated {
		return name + " moderated"
	}
	return name + " unmoderated"
}

// askModerated asks on a terminal whether a group is moderated, if it may be. Else
// it returns the name as it is.
func askModerated(cmd *cobra.Command, site, name string) (string, error) {
	tty, closeTTY, ok := openTerminal(cmd, false)
	if !ok {
		return name, nil
	}
	defer closeTTY()
	answer, err := structuredReply[admission.UnknownAnswer](cmd, site, control.Request{Action: "group.unknown.show", Args: []string{name}})
	if err != nil || answer.Group == nil || !answer.Group.MaybeModerated {
		return name, err
	}
	moderated, err := newDialog(cmd.Context(), tty).moderated(name)
	if errors.Is(err, errEnded) {
		return "", errNotConfirmed
	}
	return withModeration(name, moderated), err
}

// likeQuestion lists the groups that create --like is about, and ends with the
// question for confirm.
func likeQuestion(list admission.UnknownGroups) string {
	var out strings.Builder
	for _, group := range list.Groups {
		out.WriteString(group.Name)
		switch {
		case group.Moderated:
			out.WriteString(", moderated")
		case group.MaybeModerated:
			out.WriteString(", moderated, since all articles are approved")
		}
		if group.Similar != "" {
			fmt.Fprintf(&out, " (the site also carries %s)", group.Similar)
		}
		if group.Newgroup != nil && group.Newgroup.Description != "" {
			out.WriteString(": " + group.Newgroup.Description)
		}
		out.WriteByte('\n')
	}
	if len(list.Groups) == 1 {
		return out.String() + "Create this group"
	}
	return fmt.Sprintf("%sCreate these %d groups", out.String(), len(list.Groups))
}

func unknownJunkCommand(site *string) *cobra.Command {
	var hierarchy bool
	junk := &cobra.Command{
		Use:   "junk <group>...",
		Short: "Decide against unknown groups, and dismiss the newgroups that wait for them",
		Long: `Put groups on the junk list, or with --hierarchy the whole hierarchies that they
are in, and dismiss the newgroups that wait for these groups. "group junk remove"
takes that back. For other patterns, use "group junk add".`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runControlCommand(cmd, *site, junkRequest(hierarchy, args...))
		},
	}
	junk.Flags().BoolVar(&hierarchy, "hierarchy", false, "decide against all groups with the same first part of the name")
	return junk
}

func junkRequest(hierarchy bool, names ...string) control.Request {
	what := "group"
	if hierarchy {
		what = "hierarchy"
	}
	return control.Request{Action: "group.unknown.junk", Args: append([]string{what}, names...)}
}

// junkUnknown requires the daemon's mutex. It puts groups or their hierarchies on
// the junk list, all or none. A group that is carried meanwhile is only named.
func (s *daemon) junkUnknown(args []string) (string, error) {
	if len(args) < 2 || args[0] != "group" && args[0] != "hierarchy" {
		return "", errors.New("expected group or hierarchy, and at least one group")
	}
	carried := s.admission.Groups()
	var out strings.Builder
	var names, patterns []string
	for _, name := range args[1:] {
		if !groups.ValidName(name) {
			return "", fmt.Errorf("invalid newsgroup name %q; patterns go to gonn group junk add", name)
		}
		if groups.IsReserved(name) {
			return "", fmt.Errorf("%s is a group that gonn has by itself", name)
		}
		if _, found := carried.Lookup(name); found {
			fmt.Fprintf(&out, "%s: %v already\n", name, proposals.ErrCarried)
			continue
		}
		names = append(names, name)
		if args[0] == "group" {
			patterns = append(patterns, name)
			continue
		}
		// The pattern of a hierarchy does not have the group of the same name.
		first := proposals.Hierarchy(name)
		patterns = append(patterns, first+".*")
		if _, found := carried.Lookup(first); !found && !groups.IsReserved(first) {
			patterns = append(patterns, first)
		}
	}
	if len(names) == 0 {
		return out.String(), nil
	}
	next, added, err := s.junkList.Add(patterns)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if !next.Match(name) {
			return "", fmt.Errorf("the junk list has an exception for %s; nothing was added; name the group without --hierarchy", name)
		}
	}
	text, err := s.putOnJunkList(next, added)
	if err != nil {
		return "", err
	}
	return out.String() + text, nil
}
