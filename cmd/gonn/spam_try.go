package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/spamdesk"
	"github.com/isotopp/gonn/internal/spamrules"
)

const (
	// triedHits and triedDays are what gonn spam rule try takes if not told
	// otherwise.
	triedHits = 50
	triedDays = 7
	// triedColumns are the hits in the text form. The widths are in characters.
	triedColumns = "%-19s  %-30.30s  %-50.50s  %-30.30s  %s\n"
)

func spamRuleTryCommand(site *string) *cobra.Command {
	var field, pattern, inGroups string
	var days, limit int
	try := withJSONOutput(&cobra.Command{
		Use:   "try [<name>]",
		Short: "List the stored articles that a rule would hit",
		Long: `List the stored articles that a rule would hit, the latest first, and say how many
articles gonn looked at. Nothing is counted or changed. Name one of your rules, or
describe one with --field and --pattern, and --groups if wanted.

It looks at the articles that arrived in the last 7 days, or in --days. Those in
the groups junk and spam are left out. The action and the last day of a rule make
no difference. It gives way to the feed, so it takes longer on a busy site. Ctrl-C
ends it.`,
		Example: `  gonn spam rule try --field subject --pattern 'casino|roulette'
  gonn spam rule try casino --days 30`,
		Args: cobra.MaximumNArgs(1),
	})
	flags := try.Flags()
	flags.StringVar(&field, "field", "", "what the rule looks at: from, subject, body, url, host or path")
	flags.StringVar(&pattern, "pattern", "", "regular expression to look for")
	flags.StringVar(&inGroups, "groups", "", "group pattern: only articles that name at least one of these groups")
	flags.IntVar(&days, "days", triedDays, "look at the articles that arrived in this many days")
	flags.IntVar(&limit, "limit", triedHits, "stop after this many hits; 0 looks at all articles")
	try.RunE = func(cmd *cobra.Command, args []string) error {
		described := flags.Changed("field") || flags.Changed("pattern") || flags.Changed("groups")
		switch {
		case len(args) == 1 && described:
			return usageErrorf("name a rule, or describe one with --field, --pattern and --groups, but not both")
		case len(args) == 0 && (field == "" || pattern == ""):
			return usageErrorf("name a rule, or describe one with --field and --pattern")
		case days < 1 || days > spamdesk.MaxTriedDays:
			return usageErrorf("--days must be 1 to %d", spamdesk.MaxTriedDays)
		case limit < 0:
			return usageErrorf("--limit must be 0 or more")
		}
		rule := []string{"field=" + field, "pattern=" + pattern, "groups=" + inGroups}
		if len(args) == 1 {
			rule = []string{"name=" + args[0]}
		}
		return runSpamRuleTry(cmd, *site, rule, time.Now().AddDate(0, 0, -days), limit)
	}
	return try
}

// runSpamRuleTry asks for one part after the other, and prints the hits of each at
// once in the text form. An interrupted try says how far it came, and fails.
func runSpamRuleTry(cmd *cobra.Command, site string, rule []string, since time.Time, limit int) error {
	text := selectedOutput(cmd) == outputText
	whole := spamdesk.Try{Since: since.UTC(), Hits: []spamdesk.TriedHit{}}
	before := int64(0)
	var stopped error
	for !whole.Complete && (limit == 0 || whole.Found < limit) {
		args := append([]string{"since=" + since.Format(time.RFC3339Nano), "before=" + strconv.FormatInt(before, 10)}, rule...)
		if limit > 0 {
			args = append(args, "limit="+strconv.Itoa(limit-whole.Found))
		}
		part, err := structuredReply[spamdesk.Try](cmd, site, control.Request{Action: "spam.rule.try", Args: args})
		if cmd.Context().Err() != nil {
			stopped = errors.New("interrupted")
			break
		}
		if err != nil {
			return err
		}
		if text {
			if err := printTriedHits(cmd, part.Hits, whole.Found == 0); err != nil {
				return err
			}
		} else {
			whole.Hits = append(whole.Hits, part.Hits...)
		}
		whole.Add(part)
		before = part.Before
		// The rest of the try has the rule as it was at its beginning.
		rule = []string{"field=" + string(part.Rule.Field), "pattern=" + part.Rule.Pattern, "groups=" + part.Rule.Groups}
	}
	if err := printReply(cmd, whole); err != nil {
		return err
	}
	return stopped
}

func printTriedHits(cmd *cobra.Command, hits []spamdesk.TriedHit, first bool) error {
	var out strings.Builder
	if first && len(hits) > 0 {
		fmt.Fprintf(&out, triedColumns, "TIME", "SENDER", "SUBJECT", "GROUPS", "MESSAGE-ID")
	}
	for _, hit := range hits {
		fmt.Fprintf(&out, triedColumns, hit.Time.Local().Format(time.DateTime), hit.Sender, hit.Subject, strings.Join(hit.Groups, ","), hit.MessageID)
	}
	_, err := fmt.Fprint(cmd.OutOrStdout(), out.String())
	return err
}

// trySpamRule does the whole try if the first argument is days, and else a part of one.
// The other arguments are key=value too: the name of a rule or its parts, and for a part
// since, before, and the limit for the hits.
func (s *daemon) trySpamRule(ctx context.Context, args []string) (spamdesk.Try, error) {
	days, whole := "", false
	if len(args) > 0 {
		if days, whole = strings.CutPrefix(args[0], "days="); whole {
			args = args[1:]
		}
	}
	var rule spamdesk.TriedRule
	var part spamdesk.Part
	for _, arg := range args {
		key, value, _ := strings.Cut(arg, "=")
		var err error
		switch key {
		case "name":
			if rule.Name = value; value == "" {
				err = spamrules.NotFound(value)
			}
		case "field":
			rule.Described.Field = spamrules.Field(value)
		case "pattern":
			rule.Described.Pattern = value
		case "groups":
			rule.Described.Groups = value
		case "since":
			part.Since, err = time.Parse(time.RFC3339Nano, value)
		case "before":
			part.Before, err = strconv.ParseInt(value, 10, 64)
		case "limit":
			part.Limit, err = strconv.Atoi(value)
			part.Limit = max(part.Limit, 1)
		default:
			err = fmt.Errorf("try takes no %q", key)
		}
		if err != nil {
			return spamdesk.Try{}, err
		}
	}
	if whole {
		count, _ := strconv.Atoi(days) // The desk refuses 0.
		return s.desk.TryAll(ctx, rule, count)
	}
	return s.desk.TryPart(ctx, rule, part)
}
