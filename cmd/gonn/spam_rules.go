package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gonn/internal/admissionstate"
	"gonn/internal/articletext"
	"gonn/internal/control"
	"gonn/internal/metadata"
	"gonn/internal/sitefile"
	"gonn/internal/spamfilter"
	"gonn/internal/spamrules"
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
				return runStructuredCommand[spamRuleList](cmd, *site, control.Request{Action: "spam.rule.list"})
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
	name := args[0]
	rule := spamrules.Rule{Name: name}
	place, found := s.spamRules.Find(name)
	switch {
	case add && found:
		return "", fmt.Errorf("there is a rule %q already; change it with gonn spam rule set", name)
	case !add && !found:
		return "", spamrules.NotFound(name)
	case !add && len(args) == 1:
		return "", errors.New("nothing to change; name at least one flag")
	case !add:
		rule = s.spamRules.At(place)
	}
	for _, change := range args[1:] {
		key, value, _ := strings.Cut(change, "=")
		if !setRulePart(&rule, key, value) {
			return "", fmt.Errorf("a rule has no %q", key)
		}
	}
	next, err := s.spamRules.Put(rule)
	if err != nil {
		return "", err
	}
	if err := s.saveSpamRules(next); err != nil {
		return "", err
	}
	verb := "changed"
	if add {
		verb = "added"
	}
	place, _ = next.Find(name)
	rule = next.At(place)
	out := fmt.Sprintf("%s rule %s: %s\n", verb, name, rule.Action)
	for _, note := range spamRuleNotes(rule, next.Over(place, time.Now()), next.OnEveryArticle(place)) {
		out += note + "\n"
	}
	return out, nil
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

// spamRuleNotes says what is allowed in a rule, but may not be meant.
func spamRuleNotes(rule spamrules.Rule, over, onEveryArticle bool) []string {
	notes := []string{}
	if over {
		notes = append(notes, fmt.Sprintf("its last day, %s, has passed, so it does nothing", rule.Until))
	}
	if onEveryArticle && (rule.Field == spamrules.Body || rule.Field == spamrules.URL) {
		notes = append(notes, "the pattern has no fixed text of three letters or more, so gonn tries it on every article, which takes time")
	}
	return notes
}

// removeSpamRules requires the daemon's mutex.
func (s *daemon) removeSpamRules(names []string) (string, error) {
	if len(names) == 0 {
		return "", errors.New("expected the name of a rule")
	}
	next, err := s.spamRules.Remove(names)
	if err != nil {
		return "", err
	}
	if err := s.saveSpamRules(next); err != nil {
		return "", err
	}
	var out strings.Builder
	for _, name := range names {
		fmt.Fprintf(&out, "removed rule %s\n", name)
	}
	return out.String(), nil
}

// saveSpamRules requires the daemon's mutex. It writes changed rules and puts them
// to use. A file that somebody changed since gonn read it is left alone.
func (s *daemon) saveSpamRules(next spamrules.Rules) error {
	if err := sitefile.CheckLoaded(sitefile.Path(s.site, spamrules.File), func() (bool, error) {
		file, err := spamrules.Load(s.site)
		return file.SameText(s.spamRules), err
	}); err != nil {
		return err
	}
	if err := next.Save(s.site); err != nil {
		return err
	}
	s.useSpamRules(next)
	return nil
}

// useSpamRules requires the daemon's mutex, or runs before the daemon serves.
func (s *daemon) useSpamRules(rules spamrules.Rules) {
	s.spamRules = rules
	s.spam.PublishRules(rules)
}

// spamRuleList is the reply of gonn spam rule list.
type spamRuleList struct {
	Rules []spamRule `json:"rules"`
	// ArticlesCut counts the articles since the start that were not tried
	// against all rules.
	ArticlesCut int64 `json:"articles_cut"`
}

type spamRule struct {
	spamrules.Rule
	// Over says that the last day has passed.
	Over bool  `json:"over"`
	Hits int64 `json:"hits"`
	// LastHit is null without a hit.
	LastHit *time.Time `json:"last_hit"`
}

func (s *daemon) listSpamRules(args []string) (spamRuleList, error) {
	if len(args) != 0 {
		return spamRuleList{}, errors.New("list takes no arguments")
	}
	s.mu.Lock()
	rules, counted := s.spamRules, s.spam.RuleHits()
	s.mu.Unlock()
	list := spamRuleList{Rules: make([]spamRule, rules.Len()), ArticlesCut: s.spam.RulesCut()}
	now := time.Now()
	for i := range list.Rules {
		list.Rules[i] = spamRule{Rule: rules.At(i), Over: rules.Over(i, now)}
	}
	for _, hits := range counted {
		if place, found := rules.Find(hits.Name); found {
			last := hits.Last.UTC()
			list.Rules[place].Hits, list.Rules[place].LastHit = hits.Hits, &last
		}
	}
	return list, nil
}

// Text lists the rules in aligned columns, in the order of the file.
func (l spamRuleList) Text() string {
	var out strings.Builder
	if len(l.Rules) == 0 {
		out.WriteString("there are no rules\n")
	} else {
		w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tACTION\tHITS\tLAST HIT\tUNTIL\tGROUPS\tFIELD\tPATTERN\tCOMMENT")
		for _, rule := range l.Rules {
			last, until := "never", cmp.Or(string(rule.Until), "-")
			if rule.LastHit != nil {
				last = rule.LastHit.Local().Format("2006-01-02 15:04")
			}
			if rule.Over {
				until += " (over)"
			}
			fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n", rule.Name, rule.Action, rule.Hits, last, until,
				articletext.SafeLine(cmp.Or(rule.Groups, "-"), spamrules.MaxPattern), rule.Field,
				articletext.SafeLine(rule.Pattern, spamrules.MaxPattern), articletext.SafeLine(rule.Comment, spamrules.MaxPattern))
		}
		_ = w.Flush()
	}
	if l.ArticlesCut > 0 {
		fmt.Fprintf(&out, "articles since the start that were not tried against all rules, to save time: %d\n", l.ArticlesCut)
	}
	return trimLines(out.String())
}

// trimLines takes the blanks from the ends of lines, which an empty last column
// leaves there.
func trimLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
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
