package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/control"
	siteconfig "gonn/internal/site"
	"gonn/internal/sitefile"
	"gonn/internal/spamfilter"
	"gonn/internal/spamstats"
)

func spamCommand(site *string) *cobra.Command {
	spam := &cobra.Command{Use: "spam", Short: "Manage the spam filter"}
	spam.AddCommand(
		spamModeCommand(site),
		spamRuleCommand(site),
		spamListCommand(site),
		spamShowCommand(site),
		spamTestCommand(site),
		withJSONOutput(&cobra.Command{
			Use:   "status",
			Short: "Show the mode, the limits and the latest hits of each check of the spam filter",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[spamStatus](cmd, *site, control.Request{Action: "spam.status"})
			},
		}),
	)
	return spam
}

func spamModeCommand(site *string) *cobra.Command {
	mode := &cobra.Command{
		Use:   "mode <check> <off|report|drop>",
		Short: "Switch a check of the spam filter off, or have it report or drop",
		Long: `Set the mode of a check, as gonn config set does with spam.<check>. It takes
effect at once. "gonn spam status" lists the checks.

report changes nothing for readers and peers. With drop, an article of a peer
that the check hits is not filed in its groups and not passed on, and its
Message-ID goes into history, so that no other peer sends it. The peer gets the
reply of an accepted article.

A copy of a dropped article is kept in the group spam. If that has no buffer,
drop makes one of ` + sitefile.FormatCapacity(siteconfig.SpamBufferBytes) + ` first, at once and without storage sync. New copies
overwrite the oldest ones when it is full. Accounts see the group only if their
pattern names it.`,
		Example: "  gonn spam mode crosspost drop",
		Args:    cobra.ExactArgs(2),
	}
	yes := yesFlag(mode)
	mode.RunE = func(cmd *cobra.Command, args []string) error {
		var names []string
		for _, check := range spamfilter.DefaultSettings().Checks() {
			if string(check.Check) == args[0] {
				request := control.Request{Action: "config.set", Args: []string{"spam." + args[0], args[1]}}
				if args[1] == string(spamfilter.Drop) {
					return runSpamDrop(cmd, *site, *yes, request)
				}
				return runControlCommand(cmd, *site, request)
			}
			names = append(names, string(check.Check))
		}
		return fmt.Errorf("%q is not a check; the checks are %s", args[0], strings.Join(names, ", "))
	}
	return mode
}

// saveSpamCounts writes the counts of the spam filter, the list of its hits and
// their number in each hour to the metadata database. A failure is logged once, until it works again; they stay
// in memory until then.
func (s *daemon) saveSpamCounts(ctx context.Context) {
	if !s.state.WritesStores() {
		return
	}
	now := time.Now()
	err := errors.Join(s.spam.Save(ctx, now), s.spamHits.Save(ctx, now), s.spamStats.Save(ctx, now))
	s.state.ControlWrite(err)
	if failed := err != nil; s.spamUnsaved.Swap(failed) != failed {
		if failed {
			slog.Warn("write the counts of the spam filter", "error", err)
		} else {
			slog.Info("the counts of the spam filter are written again")
		}
	}
}

// spamStatus is the reply of gonn spam status: the settings in use, and the latest
// hits.
type spamStatus struct {
	Checks          []checkStatus    `json:"checks"`
	RuleHits        spamstats.Recent `json:"rule_hits"`
	ExemptModerated bool             `json:"exempt_moderated"`
	BinaryGroups    string           `json:"binary_groups"`
}

type checkStatus struct {
	spamfilter.CheckSettings
	Hits spamstats.Recent `json:"hits"`
}

func (s *daemon) spamStatus(args []string) (spamStatus, error) {
	if len(args) != 0 {
		return spamStatus{}, errors.New("status takes no arguments")
	}
	settings := s.config().Spam
	recent := s.spamStats.Recent(time.Now())
	var checks []checkStatus
	for _, check := range settings.Checks() {
		checks = append(checks, checkStatus{check, recent[check.Check]})
	}
	return spamStatus{Checks: checks, RuleHits: recent[spamfilter.ByRule], ExemptModerated: settings.ExemptModerated, BinaryGroups: settings.BinaryGroups}, nil
}

// Text lists the checks in aligned columns, and then the groups that are left
// out.
func (s spamStatus) Text() string {
	var out strings.Builder
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CHECK\tMODE\tLAST DAY\tLAST WEEK\tLIMITS")
	for _, check := range s.Checks {
		limits := make([]string, len(check.Limits))
		for i, limit := range check.Limits {
			limits[i] = fmt.Sprintf("%s %d", limit.Setting, limit.Value)
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%s\n", check.Check, check.Mode, check.Hits.Day, check.Hits.Week, cmp.Or(strings.Join(limits, ", "), "none"))
	}
	_ = w.Flush()
	fmt.Fprintf(&out, "hits of your rules: %d in the last day, %d in the last week\n", s.RuleHits.Day, s.RuleHits.Week)
	moderated := "checked"
	if s.ExemptModerated {
		moderated = "exempt"
	}
	fmt.Fprintf(&out, "moderated groups: %s\n", moderated)
	binary := "those with binaries as a part of their name"
	if s.BinaryGroups != "" {
		binary += ", and " + s.BinaryGroups
	}
	fmt.Fprintf(&out, "groups that take binaries: %s\n", binary)
	return out.String()
}
