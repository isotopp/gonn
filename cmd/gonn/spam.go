package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
	siteconfig "github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/spamstats"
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
	Floods          spamFloods       `json:"floods"`
	Rules           spamRuleTotals   `json:"rules"`
	// Peers has all peers that may send articles, those with the most hits first.
	Peers []peerSpam `json:"peers"`
	// WithoutCopies is null unless gonn drops articles and has no place for the copies.
	WithoutCopies *uncopiedDrop `json:"without_copies"`
}

// spamFloods are the floods that run now.
type spamFloods struct {
	Running int `json:"running"`
	// Largest has at most maxShownFloods of them.
	Largest []spamFlood `json:"largest"`
}

const maxShownFloods = 20

type spamFlood struct {
	Check spamfilter.Check `json:"check"`
	// Peer or Account sent the first article, and the other one is empty.
	Peer    string    `json:"peer"`
	Account string    `json:"account"`
	First   time.Time `json:"first"`
	Last    time.Time `json:"last"`
	// Dropped is how many of Articles did not get in, and DropsNow says that the
	// latest did not.
	Articles int  `json:"articles"`
	Dropped  int  `json:"dropped"`
	DropsNow bool `json:"drops_now"`
	Limit    int  `json:"limit"`
}

type spamRuleTotals struct {
	Total int `json:"total"`
	// Over counts those past their last day.
	Over int `json:"over"`
	// MostHits has the names of those that the history of metrics has.
	MostHits []string `json:"most_hits"`
}

// peerSpam has the hits on the articles of a peer since the start.
type peerSpam struct {
	Name     string `json:"name"`
	Reported int64  `json:"reported"`
	Dropped  int64  `json:"dropped"`
}

type checkStatus struct {
	spamfilter.CheckSettings
	Hits spamstats.Recent `json:"hits"`
}

func (s *daemon) spamStatus(args []string) (spamStatus, error) {
	if len(args) != 0 {
		return spamStatus{}, errors.New("status takes no arguments")
	}
	s.mu.Lock()
	settings, registry, rules, without := s.cfg.Spam, s.peers, s.spamRules.Rules(), s.dropsWithoutCopies()
	s.mu.Unlock()
	now := time.Now()
	recent := s.spamStats.Recent(now)
	var checks []checkStatus
	for _, check := range settings.Checks() {
		checks = append(checks, checkStatus{check, recent[check.Check]})
	}
	return spamStatus{
		Checks: checks, RuleHits: recent[spamfilter.ByRule], ExemptModerated: settings.ExemptModerated, BinaryGroups: settings.BinaryGroups,
		Floods: floodsOf(s.spamStats.Floods(now)),
		Rules:  spamRuleTotals{Total: rules.Len(), Over: rulesOver(rules, now), MostHits: s.spam.TopRules(management.SpamRulesKept)},
		Peers:  s.spamByPeer(registry), WithoutCopies: without,
	}, nil
}

func floodsOf(running []spamstats.Flood) spamFloods {
	list := spamFloods{Running: len(running), Largest: []spamFlood{}}
	for _, flood := range running[:min(len(running), maxShownFloods)] {
		list.Largest = append(list.Largest, spamFlood{
			Check: flood.Check, Peer: flood.Peer, Account: flood.Account, First: flood.First.UTC(), Last: flood.Last.UTC(),
			Articles: flood.Articles, Dropped: flood.Dropped, DropsNow: flood.DropsNow, Limit: flood.Limit,
		})
	}
	return list
}

func rulesOver(rules spamrules.Rules, now time.Time) (over int) {
	for i := range rules.Len() {
		if rules.Over(i, now) {
			over++
		}
	}
	return over
}

func (s *daemon) spamByPeer(registry peers.Registry) []peerSpam {
	var names []string
	for _, peer := range registry.Entries() {
		if peer.HasInbound() {
			names = append(names, peer.Name)
		}
	}
	list := []peerSpam{}
	for _, peer := range s.spamStats.Counts(names, nil).Peers {
		list = append(list, peerSpam(peer))
	}
	slices.SortFunc(list, func(a, b peerSpam) int {
		return cmp.Or(cmp.Compare(b.Reported+b.Dropped, a.Reported+a.Dropped), cmp.Compare(a.Name, b.Name))
	})
	return list
}

// Text lists the checks in aligned columns, and then the groups that are left
// out. What was dropped, floods, old rules and missing copies are there only if there are
// any.
func (s spamStatus) Text() string {
	var out strings.Builder
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CHECK\tMODE\tLAST DAY\tLAST WEEK\tLIMITS")
	for _, check := range s.Checks {
		limits := make([]string, len(check.Limits))
		for i, limit := range check.Limits {
			limits[i] = fmt.Sprintf("%s %d", limit.Setting, limit.Value)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", check.Check, check.Mode, hitsText(check.Hits.Day, check.Hits.DroppedDay), hitsText(check.Hits.Week, check.Hits.DroppedWeek), cmp.Or(strings.Join(limits, ", "), "none"))
	}
	_ = w.Flush()
	fmt.Fprintf(&out, "hits of your rules: %s in the last day, %s in the last week\n",
		hitsText(s.RuleHits.Day, s.RuleHits.DroppedDay), hitsText(s.RuleHits.Week, s.RuleHits.DroppedWeek))
	if s.Rules.Over > 0 {
		fmt.Fprintf(&out, "rules past their last day: %d\n", s.Rules.Over)
	}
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
	for _, flood := range s.Floods.Largest {
		from := "peer " + flood.Peer
		if flood.Account != "" {
			from = "account " + flood.Account
		}
		fmt.Fprintf(&out, "flood since %s: check %s, from %s, %d articles, %d dropped\n",
			flood.First.Local().Format(time.DateTime), flood.Check, from, flood.Articles, flood.Dropped)
	}
	if more := s.Floods.Running - len(s.Floods.Largest); more > 0 {
		fmt.Fprintf(&out, "%d more floods\n", more)
	}
	if s.WithoutCopies != nil {
		out.WriteString(s.WithoutCopies.warning())
	}
	return out.String()
}

// hitsText is a number of hits, with how many of them dropped the article.
func hitsText(hits, dropped int64) string {
	if dropped == 0 {
		return strconv.FormatInt(hits, 10)
	}
	return fmt.Sprintf("%d (%d dropped)", hits, dropped)
}
