package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamdesk"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamrules"
)

func spamRuleCommand(site *string) *cobra.Command {
	rule := &cobra.Command{Use: "rule", Short: "Manage your own rules of the spam filter"}
	rule.AddCommand(
		spamRuleChangeCommand(site, &cobra.Command{
			Use:   "add <name>",
			Short: "Add a rule",
			Long: `Add a rule to spam-rules.yaml. It takes effect at once. Without --action it
only reports. With --action drop, it first makes a buffer if the group spam has
none, as gonn spam mode does.

The field is from, subject, body, url, host or path. The pattern is a regular
expression as Go has them. Case makes no difference unless the pattern has
(?-i), and ^ and $ stand for the beginning and the end of a line.

An accept rule beats all checks and all other rules.`,
			Example: `  gonn spam rule add casino --field subject --pattern 'casino|roulette'
  gonn spam rule add our-bot --field from --pattern 'bot@example\.net' --groups 'local.*' --action accept`,
		}, "spam.rule.add"),
		spamRuleChangeCommand(site, &cobra.Command{
			Use:   "set <name>",
			Short: "Change a rule",
			Long: `Change what the flags name, and keep the rest of the rule. It takes effect at
once. An empty value takes --groups, --comment or --until away. A rule that
finds other articles than before counts its hits from zero. With --action drop,
it first makes a buffer if the group spam has none, as gonn spam mode does.`,
			Example: "  gonn spam rule set casino --action drop",
		}, "spam.rule.set"),
		&cobra.Command{
			Use:   "remove <name>...",
			Short: "Remove rules",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "spam.rule.remove", Args: args})
			},
		},
		withJSONOutput(&cobra.Command{
			Use:   "list",
			Short: "List the rules, and how often and when each last hit",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runStructuredCommand[spamdesk.RuleList](cmd, *site, control.Request{Action: "spam.rule.list"})
			},
		}),
		spamRuleTryCommand(site),
	)
	return rule
}

// spamRuleChangeCommand completes a command that adds or changes a rule. It sends
// the name, and key=value for each flag that is there.
func spamRuleChangeCommand(site *string, change *cobra.Command, action string) *cobra.Command {
	flags := change.Flags()
	flags.String("field", "", "what the rule looks at: from, subject, body, url, host or path")
	flags.String("pattern", "", "regular expression to look for")
	flags.String("action", "", "what an article that fits gets: report, drop or accept")
	flags.String("groups", "", "group pattern: only articles that name at least one of these groups")
	flags.String("comment", "", "a note for yourself")
	flags.String("until", "", "last day of the rule, such as 2027-01-31")
	if action == "spam.rule.add" {
		_ = change.MarkFlagRequired("field")
		_ = change.MarkFlagRequired("pattern")
	}
	yes := yesFlag(change)
	change.Args = cobra.ExactArgs(1)
	change.RunE = func(cmd *cobra.Command, args []string) error {
		cmd.Flags().Visit(func(flag *pflag.Flag) {
			if slices.Contains(spamRuleKeys, flag.Name) {
				args = append(args, flag.Name+"="+flag.Value.String())
			}
		})
		request := control.Request{Action: action, Args: args}
		if cmd.Flag("action").Value.String() == string(spamrules.Drop) {
			return runSpamDrop(cmd, *site, *yes, request)
		}
		return runControlCommand(cmd, *site, request)
	}
	return change
}

// spamRuleKeys are the parts of a rule that a command can set.
var spamRuleKeys = []string{"field", "pattern", "action", "groups", "comment", "until"}

// changeSpamRule requires the daemon's mutex. args are the name of a rule and its
// changes, each as key=value.
func (s *daemon) changeSpamRule(args []string, add bool) (string, error) {
	if len(args) == 0 {
		return "", errors.New("expected the name of a rule")
	}
	edit := func(rule *spamrules.Rule) error {
		if !add && len(args) == 1 {
			return errors.New("nothing to change; name at least one flag")
		}
		for _, change := range args[1:] {
			key, value, _ := strings.Cut(change, "=")
			if !setRulePart(rule, key, value) {
				return fmt.Errorf("a rule has no %q", key)
			}
		}
		return nil
	}
	if add {
		return s.spamRules.Add(args[0], edit)
	}
	return s.spamRules.Set(args[0], edit)
}

// setRulePart sets one of spamRuleKeys, and reports whether there is one called key.
func setRulePart(rule *spamrules.Rule, key, value string) bool {
	switch key {
	case "field":
		rule.Field = spamrules.Field(value)
	case "pattern":
		rule.Pattern = value
	case "action":
		rule.Action = spamrules.Action(value)
	case "groups":
		rule.Groups = value
	case "comment":
		rule.Comment = value
	case "until":
		rule.Until = spamrules.Date(value)
	default:
		return false
	}
	return true
}

func (s *daemon) listSpamRules(args []string) (spamdesk.RuleList, error) {
	if len(args) != 0 {
		return spamdesk.RuleList{}, errors.New("list takes no arguments")
	}
	return s.spamRules.List(), nil
}

// checkSpamRule checks a rule. args are its parts as key=value, and id or article if it is
// to be tried on one: its Message-ID, or its text.
func (s *daemon) checkSpamRule(ctx context.Context, args []string) (spamdesk.RuleCheck, error) {
	var rule spamrules.Rule
	var on spamdesk.Sample
	for _, arg := range args {
		key, value, _ := strings.Cut(arg, "=")
		switch key {
		case "name":
			rule.Name = value
		case "id":
			on.MessageID = &value
		case "article":
			on.Text = &value
		default:
			if !setRulePart(&rule, key, value) {
				return spamdesk.RuleCheck{}, fmt.Errorf("a rule has no %q", key)
			}
		}
	}
	return s.desk.CheckRule(ctx, rule, on)
}

// spamRuleSaver keeps the hits of the rules in metadata.sqlite.
type spamRuleSaver struct {
	filter *spamfilter.Filter
	// store is nil if the hits could not be read. They are not saved then, so
	// that they do not replace what is stored.
	store *metadata.Store
	state *admissionstate.Tracker
	// saved is what the store has.
	saved  []metadata.SpamRuleHits
	failed bool
}

// restoreSpamRuleHits gives the rules in use the hits that are stored.
func restoreSpamRuleHits(ctx context.Context, filter *spamfilter.Filter, store *metadata.Store, state *admissionstate.Tracker) (*spamRuleSaver, error) {
	saved, err := store.SpamRuleHits(ctx)
	if err != nil {
		return &spamRuleSaver{}, err
	}
	filter.RestoreRuleHits(saved)
	return &spamRuleSaver{filter: filter, store: store, state: state, saved: saved}, nil
}

// save writes the hits if they have changed. The daemon calls it now and then, and
// when it stops, one call at a time. A failure is logged once, until it works again.
func (s *spamRuleSaver) save(ctx context.Context) {
	if s.store == nil || !s.state.WritesStores() {
		return
	}
	hits := s.filter.RuleHits()
	if slices.EqualFunc(hits, s.saved, func(a, b metadata.SpamRuleHits) bool {
		return a.Name == b.Name && a.Finds == b.Finds && a.Hits == b.Hits && a.Last.Equal(b.Last)
	}) {
		return
	}
	err := s.store.ReplaceSpamRuleHits(ctx, hits)
	s.state.ControlWrite(err)
	if err == nil {
		s.saved = hits
	}
	if failed := err != nil; failed != s.failed {
		s.failed = failed
		if failed {
			slog.Warn("write the hits of the spam rules", "error", err)
		} else {
			slog.Info("the hits of the spam rules are written again")
		}
	}
}
