package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"gonn/internal/articletext"
	"gonn/internal/control"
	"gonn/internal/groups"
	"gonn/internal/headerfollow"
	"gonn/internal/spamrules"
)

// A try of a rule can take minutes, so for the command it is many requests, each for a
// part of the articles, the latest first. The daemon keeps nothing in between: a client
// that is gone sends no more of them, and the hits show as they are found. The web has
// jobs for that, so there the whole try is one action (trySpamRuleWhole), made of the
// same parts.
const (
	// triedHits and triedDays are what gonn spam rule try takes if not told
	// otherwise. maxTriedDays is ten years.
	triedHits    = 50
	triedDays    = 7
	maxTriedDays = 3650
	// tryPart is how long the daemon works on one request, including its rests, and
	// tryHits how many hits a reply has at most.
	tryPart = 500 * time.Millisecond
	tryHits = 1000
	// tryPage is how many articles are looked up at a time.
	tryPage = 500
	// tryPiece is how long the daemon works before it gives way to filing, and
	// tryRest how many times as long it rests at most. A share of a tenth, as the
	// header file has, cost the fastest feed about a tenth too. That is far more
	// than the CPU time.
	tryPiece = 10 * time.Millisecond
	tryRest  = 50
	// tryLook is how long the daemon watches the filing before it begins a part. In
	// less time, a pause between two batches looks like an idle site.
	tryLook = 50 * time.Millisecond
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
		case days < 1 || days > maxTriedDays:
			return usageErrorf("--days must be 1 to %d", maxTriedDays)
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
	whole := spamRuleTry{Since: since.UTC(), Hits: []triedHit{}}
	before := int64(0)
	var stopped error
	for !whole.Complete && (limit == 0 || whole.Found < limit) {
		args := append([]string{"since=" + since.Format(time.RFC3339Nano), "before=" + strconv.FormatInt(before, 10)}, rule...)
		if limit > 0 {
			args = append(args, "limit="+strconv.Itoa(limit-whole.Found))
		}
		part, err := structuredReply[spamRuleTry](cmd, site, control.Request{Action: "spam.rule.try", Args: args})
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
		whole.add(part)
		before = part.Before
		// The rest of the try has the rule as it was at its beginning.
		rule = []string{"field=" + string(part.Rule.Field), "pattern=" + part.Rule.Pattern, "groups=" + part.Rule.Groups}
	}
	if err := printReply(cmd, whole); err != nil {
		return err
	}
	return stopped
}

func printTriedHits(cmd *cobra.Command, hits []triedHit, first bool) error {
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

// spamRuleTry is the reply to a part of a try, and in the end the whole try.
type spamRuleTry struct {
	// Rule has no name if the command described it.
	Rule  spamrules.Rule `json:"rule"`
	Since time.Time      `json:"since"`
	// Articles is how many articles gonn looked at. Exempt of them are left out by
	// the filter, and Unreadable could not be read.
	Articles   int `json:"articles"`
	Exempt     int `json:"exempt"`
	Unreadable int `json:"unreadable"`
	// BackTo is when the last of them arrived, or null without any. If Complete is
	// false, gonn did not look at the older ones.
	BackTo   *time.Time `json:"back_to"`
	Complete bool       `json:"complete"`
	Found    int        `json:"found"`
	Hits     []triedHit `json:"hits"`
	// Before is the history ID below which the next part goes on. The end of a try
	// has none.
	Before int64 `json:"before,omitempty"`
}

type triedHit struct {
	Time      time.Time `json:"time"`
	MessageID string    `json:"message_id"`
	// Groups are those in which the article is.
	Groups  []string `json:"groups"`
	Sender  string   `json:"sender"`
	Subject string   `json:"subject"`
}

// add adds the numbers of the next part.
func (t *spamRuleTry) add(part spamRuleTry) {
	if t.Rule.Field == "" { // The later parts lack the name.
		t.Rule = part.Rule
	}
	t.Complete = part.Complete
	t.Articles += part.Articles
	t.Exempt += part.Exempt
	t.Unreadable += part.Unreadable
	t.Found += part.Found
	if part.BackTo != nil {
		t.BackTo = part.BackTo
	}
}

// Text is the end of the text form: how many articles gonn looked at, and how far
// back it came.
func (t spamRuleTry) Text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "hits: %d; looked at %d articles that arrived since %s\n", t.Found, t.Articles, t.reached().Local().Format(time.DateTime))
	if t.Exempt > 0 {
		fmt.Fprintf(&out, "%d of them cannot be hit, since all carried groups that they name are moderated (spam.exempt-moderated)\n", t.Exempt)
	}
	if t.Unreadable > 0 {
		fmt.Fprintf(&out, "%d more could not be read\n", t.Unreadable)
	}
	if !t.Complete {
		fmt.Fprintf(&out, "stopped there; the try was to go back to %s\n", t.Since.Local().Format(time.DateTime))
	}
	return out.String()
}

// reached is how far back the try came.
func (t spamRuleTry) reached() time.Time {
	switch {
	case t.Complete:
		return t.Since
	case t.BackTo == nil:
		return time.Now()
	}
	return *t.BackTo
}

// trySpamRule does the whole try if the first argument is days, and else a part of one.
func (s *daemon) trySpamRule(ctx context.Context, args []string) (spamRuleTry, error) {
	if len(args) > 0 {
		if days, whole := strings.CutPrefix(args[0], "days="); whole {
			return s.trySpamRuleWhole(ctx, days, args[1:])
		}
	}
	return s.trySpamRulePart(ctx, args, nil)
}

// trySpamRuleWhole tries a rule on all articles of so many days. It reports each hit
// when it finds it, and after each part how many articles it looked at. The reply has
// no hits, since there can be any number. rule is as in trySpamRulePart.
func (s *daemon) trySpamRuleWhole(ctx context.Context, days string, rule []string) (spamRuleTry, error) {
	count, err := strconv.Atoi(days)
	if err != nil || count < 1 || count > maxTriedDays {
		return spamRuleTry{}, fmt.Errorf("the days must be 1 to %d", maxTriedDays)
	}
	report := control.ReporterOf(ctx)
	whole := spamRuleTry{Since: time.Now().AddDate(0, 0, -count).UTC()}
	since := "since=" + whole.Since.Format(time.RFC3339Nano)
	for !whole.Complete {
		args := append([]string{since, "before=" + strconv.FormatInt(whole.Before, 10)}, rule...)
		part, err := s.trySpamRulePart(ctx, args, func(hit triedHit) { report.Result(hit) })
		whole.add(part)
		report.Progress(int64(whole.Articles), 0)
		if err != nil {
			return spamRuleTry{}, err
		}
		whole.Before = part.Before
	}
	whole.Hits = []triedHit{}
	return whole, nil
}

// trySpamRulePart does a part of a try. args are key=value: the name of a rule or its
// parts, since, before, and the limit for the hits. found, unless it is nil, gets each
// hit at once. Then the reply has none, and there is no limit. With an error, the numbers are those up to there.
//
// It takes the daemon's mutex only to look up the rule, and no lock that filing
// needs. It reads one article after the other, and rests in between the more, the
// more is filed meanwhile.
func (s *daemon) trySpamRulePart(ctx context.Context, args []string, found func(triedHit)) (spamRuleTry, error) {
	try := spamRuleTry{Hits: []triedHit{}}
	limit := tryHits
	for _, arg := range args {
		key, value, _ := strings.Cut(arg, "=")
		var err error
		switch key {
		case "name":
			try.Rule, err = s.spamRule(value)
		case "field":
			try.Rule.Field = spamrules.Field(value)
		case "pattern":
			try.Rule.Pattern = value
		case "groups":
			try.Rule.Groups = value
		case "since":
			try.Since, err = time.Parse(time.RFC3339Nano, value)
		case "before":
			try.Before, err = strconv.ParseInt(value, 10, 64)
		case "limit":
			var asked int
			asked, err = strconv.Atoi(value)
			limit = min(limit, max(asked, 1))
		default:
			err = fmt.Errorf("try takes no %q", key)
		}
		if err != nil {
			return spamRuleTry{}, err
		}
	}
	rules, err := spamrules.Alone(try.Rule)
	if err != nil {
		return spamRuleTry{}, err
	}
	catalogue, identity := s.admission.Groups(), s.config().PathIdentity
	filed, err := s.articles.LastID(ctx)
	if err != nil {
		return spamRuleTry{}, err
	}
	began := time.Now()
	if err := pause(ctx, tryLook); err != nil {
		return spamRuleTry{}, err
	}
	piece, counted := time.Now(), began
	for {
		page, next, err := s.articles.ArrivalsSince(ctx, try.Since, try.Before, tryPage)
		if err != nil {
			return try, err
		}
		for _, arrival := range page {
			if err := ctx.Err(); err != nil {
				return try, err
			}
			try.Before = arrival.HistoryID
			// The operator knows of the copies in the own groups.
			if !inOwnGroup(catalogue, arrival.Groups) {
				raw, err := s.storage.ReadArticle(arrival.Token)
				if raw != nil || err != nil { // Else it is overwritten.
					arrived := arrival.ArrivedAt.UTC()
					try.BackTo = &arrived
					if try.look(s, rules, arrival.MessageID, arrival.Groups, raw, err, identity) && found != nil {
						found(try.Hits[0])
						try.Hits = try.Hits[:0]
					}
				}
			}
			if took := time.Since(piece); took >= tryPiece {
				last, err := s.articles.LastID(ctx)
				if err != nil {
					return try, err
				}
				rest := headerfollow.Rest(took, last-filed, time.Since(counted), tryRest)
				filed, counted = last, time.Now()
				if err := pause(ctx, rest); err != nil {
					return try, err
				}
				piece = time.Now()
			}
			if (found == nil && try.Found >= limit) || time.Since(began) >= tryPart {
				return try, nil
			}
		}
		if next == 0 {
			try.Complete, try.Before = true, 0
			return try, nil
		}
		try.Before = next
	}
}

func pause(ctx context.Context, length time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(length):
		return nil
	}
}

// look tries the rule on one article, which arrived at BackTo. failed is why it
// could not be read, or nil. The result says whether it is a hit.
func (t *spamRuleTry) look(s *daemon, rules spamrules.Rules, id string, filed []string, raw []byte, failed error, identity string) bool {
	var fits, exempt bool
	if failed == nil {
		fits, exempt, failed = s.admission.TrySpamRules(rules, raw, identity, *t.BackTo)
	}
	if failed != nil {
		t.Unreadable++
		return false
	}
	t.Articles++
	if exempt {
		t.Exempt++
	}
	if !fits {
		return false
	}
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	fields := articletext.Fields(header, "from", "subject")
	t.Found++
	t.Hits = append(t.Hits, triedHit{
		Time: *t.BackTo, MessageID: id, Groups: filed,
		Sender:  *hitField("From", fields["from"], maxHitSender),
		Subject: *hitField("Subject", fields["subject"], maxHitSubject),
	})
	return true
}

// spamRule returns a rule of the operator.
func (s *daemon) spamRule(name string) (spamrules.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	place, found := s.spamRules.Find(name)
	if !found {
		return spamrules.Rule{}, spamrules.NotFound(name)
	}
	return s.spamRules.At(place), nil
}

// inOwnGroup reports whether an article is only in junk or spam, as own groups.
func inOwnGroup(catalogue groups.Catalogue, filed []string) bool {
	if len(filed) != 1 || !groups.IsOwn(filed[0]) {
		return false
	}
	_, carried := catalogue.Lookup(filed[0])
	return !carried
}
