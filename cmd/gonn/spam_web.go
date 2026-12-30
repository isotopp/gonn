package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"gonn/internal/articletext"
	"gonn/internal/groups"
	"gonn/internal/spamfilter"
	"gonn/internal/spamhits"
	"gonn/internal/spamstats"
)

// The hits and the articles for the browser. Strangers wrote all of an article, and
// every text of one goes through articletext.VisibleText here. The browser gets it as
// JSON, and shows it as text.

const (
	// hitRowsPerPage is how many rows a page of the list has. For each, gonn reads an
	// article.
	hitRowsPerPage = 50
	// maxHitChoices is how many names a filter offers, those with the latest hits.
	maxHitChoices = 500
	// maxHitGroups is how many groups of an article the list names.
	maxHitGroups = 5
	// maxViewedText and maxViewedHeader are how much of an article the browser gets, in
	// bytes.
	maxViewedText   = 256 << 10
	maxViewedHeader = 64 << 10
	// maxViewedName is the length of a name or type of an attachment, and maxTraitText
	// that of a text that a rule could look for.
	maxViewedName = 1000
	maxTraitText  = 8000
	// maxRuleGroups is how many groups are filled in for a rule that lets something
	// through.
	maxRuleGroups = 20
)

// spamHitPage is the reply of spam.find.
type spamHitPage struct {
	Rows []spamHitRow `json:"rows"`
	// Found is how many hits fit the filters, and Total how many rows they make, of
	// which Before are on the pages before this one.
	Found  int `json:"found"`
	Total  int `json:"total"`
	Before int `json:"before"`
	// Until is the latest hit that this list knows, and Next is where the next page
	// begins, or 0. Both go back with the question for it, so that hits that come
	// meanwhile move nothing.
	Until int64 `json:"until"`
	Next  int64 `json:"next"`
	// Choices are what the filters can be set to.
	Choices spamHitChoices `json:"choices"`
}

type spamHitChoices struct {
	Checks   []string `json:"checks"`
	Rules    []string `json:"rules"`
	Peers    []string `json:"peers"`
	Accounts []string `json:"accounts"`
}

// spamHitRow is a hit, or a flood with its latest hit.
type spamHitRow struct {
	viewedHit
	// Hits is how many are together in this row. All below are about them.
	Hits    int       `json:"hits"`
	First   time.Time `json:"first"`
	Dropped int       `json:"dropped"` // Or refused.
	Sources int       `json:"sources"` // Peers and accounts.
	// Earlier is how many like the first one are no longer in the list.
	Earlier int64 `json:"earlier"`
	// Opened has all of them, the latest first, if this row was asked for.
	Opened []viewedHit `json:"opened,omitempty"`
}

type viewedHit struct {
	ID int64 `json:"id"`
	spamHit
	// Sender, Subject and Groups are null if the article is gone or Unreadable. Groups
	// are the first ones that the article names, and GroupCount is the number of all.
	Sender     *string  `json:"sender"`
	Subject    *string  `json:"subject"`
	Groups     []string `json:"groups"`
	GroupCount int      `json:"group_count"`
	Unreadable bool     `json:"unreadable"`
}

// hitQuestion is what spam.find is asked for.
type hitQuestion struct {
	check, rule, peer, account, action string
	// until and next are those of the page before, and open is a hit in the row to open.
	until, next, open int64
}

func readHitQuestion(args []string) (q hitQuestion, err error) {
	texts := map[string]*string{"check": &q.check, "rule": &q.rule, "peer": &q.peer, "account": &q.account, "action": &q.action}
	numbers := map[string]*int64{"until": &q.until, "next": &q.next, "open": &q.open}
	for _, arg := range args {
		name, value, _ := strings.Cut(arg, "=")
		if text, found := texts[name]; found {
			*text = value
		} else if number, found := numbers[name]; found {
			if *number, err = strconv.ParseInt(value, 10, 64); err != nil || *number < 0 {
				return q, fmt.Errorf("%s must be 0 or more", name)
			}
		} else {
			return q, fmt.Errorf("find takes no %q", name)
		}
	}
	if q.check != "" {
		if err := checkSpamCheck(q.check); err != nil {
			return q, err
		}
	}
	if q.action != "" && q.action != string(spamfilter.Report) && q.action != string(spamfilter.Drop) {
		return q, fmt.Errorf("the action must be report or drop, not %q", q.action)
	}
	return q, nil
}

func (q hitQuestion) fits(hit spamhits.Hit) bool {
	for _, each := range [][2]string{{q.check, hit.Check}, {q.rule, hit.Rule}, {q.peer, hit.Peer}, {q.account, hit.Account}, {q.action, hit.Action}} {
		if each[0] != "" && each[0] != each[1] {
			return false
		}
	}
	return q.until == 0 || hit.ID <= q.until
}

// findSpamHits returns a page of the list of hits, with those of a flood in one row.
// Each argument is the name of a field of hitQuestion and its value.
func (s *daemon) findSpamHits(ctx context.Context, args []string) (spamHitPage, error) {
	question, err := readHitQuestion(args)
	if err != nil {
		return spamHitPage{}, err
	}
	hits := s.spamHits.Latest(time.Now())
	page, rows := pageOfHits(hits, question)
	articles := map[string]viewedHit{}
	for _, row := range rows {
		listed := spamHitRow{Hits: len(row), First: row[len(row)-1].At.UTC(), Earlier: row[len(row)-1].Earlier}
		sources := map[spamhits.Source]bool{}
		open := false
		for _, hit := range row {
			sources[spamhits.Source{Peer: hit.Peer, Account: hit.Account}] = true
			if hit.Result == spamhits.Dropped || hit.Result == spamhits.Refused {
				listed.Dropped++
			}
			open = open || hit.ID == question.open
		}
		listed.Sources = len(sources)
		if listed.viewedHit, err = s.viewHit(ctx, row[0], articles); err != nil {
			return spamHitPage{}, err
		}
		if open && len(row) > 1 {
			for _, hit := range row {
				one, err := s.viewHit(ctx, hit, articles)
				if err != nil {
					return spamHitPage{}, err
				}
				listed.Opened = append(listed.Opened, one)
			}
		}
		page.Rows = append(page.Rows, listed)
	}
	return page, nil
}

// pageOfHits returns the page that the question is for, still without its rows, and
// the hits of each row.
func pageOfHits(hits []spamhits.Hit, question hitQuestion) (page spamHitPage, rows [][]spamhits.Hit) {
	page = spamHitPage{Rows: []spamHitRow{}, Until: question.until, Choices: choicesOf(hits)}
	if page.Until == 0 && len(hits) > 0 {
		page.Until = hits[0].ID
	}
	var fitting []spamhits.Hit
	for _, hit := range hits {
		if question.fits(hit) {
			fitting = append(fitting, hit)
		}
	}
	rows = spamstats.Rows(fitting)
	page.Found, page.Total = len(fitting), len(rows)
	if question.next > 0 {
		page.Before = len(rows)
		if at := slices.IndexFunc(rows, func(row []spamhits.Hit) bool { return row[0].ID <= question.next }); at >= 0 {
			page.Before = at
		}
	}
	rows = rows[page.Before:]
	if len(rows) > hitRowsPerPage {
		page.Next = rows[hitRowsPerPage][0].ID
		rows = rows[:hitRowsPerPage]
	}
	return page, rows
}

// choicesOf returns the names in all hits.
func choicesOf(hits []spamhits.Hit) spamHitChoices {
	rules, peers, accounts := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, hit := range hits {
		for _, each := range []struct {
			names map[string]bool
			name  string
		}{{rules, hit.Rule}, {peers, hit.Peer}, {accounts, hit.Account}} {
			if each.name != "" && len(each.names) < maxHitChoices {
				each.names[each.name] = true
			}
		}
	}
	sorted := func(names map[string]bool) []string { return append([]string{}, slices.Sorted(maps.Keys(names))...) }
	return spamHitChoices{Checks: spamCheckNames(), Rules: sorted(rules), Peers: sorted(peers), Accounts: sorted(accounts)}
}

// viewHit returns a hit with what the list shows of its article. articles has those
// that were read already, by Message-ID.
func (s *daemon) viewHit(ctx context.Context, hit spamhits.Hit, articles map[string]viewedHit) (viewedHit, error) {
	viewed, read := articles[hit.MessageID]
	if !read {
		raw, _, err := s.storedArticle(ctx, hit.MessageID)
		viewed.Unreadable = errors.Is(err, errUnreadable)
		if err != nil && !viewed.Unreadable {
			return viewedHit{}, err
		}
		if raw != nil {
			viewed.describe(raw)
		}
		articles[hit.MessageID] = viewed
	}
	viewed.ID, viewed.spamHit = hit.ID, newSpamHit(hit)
	return viewed, nil
}

// describe enters what the list shows of an article.
func (v *viewedHit) describe(raw []byte) {
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	fields := articletext.Fields(header, "from", "subject", "newsgroups")
	line := func(name string, value []byte, size int) *string {
		shown, whole := articletext.VisibleLine(articletext.DecodeField(name, beginningOfField(value)), size)
		if !whole || len(value) > maxRawHitField {
			shown += "…"
		}
		return &shown
	}
	v.Sender, v.Subject = line("From", fields["from"], maxHitSender), line("Subject", fields["subject"], maxHitSubject)
	v.Groups = []string{}
	for _, name := range namedGroups(fields["newsgroups"]) {
		if v.GroupCount++; v.GroupCount <= maxHitGroups {
			v.Groups = append(v.Groups, *line("Newsgroups", []byte(name), maxHitSender))
		}
	}
}

// namedGroups returns the names in a Newsgroups field.
func namedGroups(field []byte) (names []string) {
	for name := range strings.SplitSeq(string(field), ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// viewedArticle is the reply of spam.view.
type viewedArticle struct {
	MessageID string `json:"message_id"`
	// Fate says what became of the article, in the words of gonn spam show.
	Fate string    `json:"fate"`
	Hits []spamHit `json:"hits"`
	// Article is null if it is not here, or Unreadable.
	Article    *viewedContent `json:"article"`
	Unreadable bool           `json:"unreadable"`
	// Traits are what a rule could go by to find articles like this one. RuleGroups are
	// the carried groups that it names, for a rule that lets something through, which
	// should be narrow. It is empty if there are too many.
	Traits     []viewedTrait `json:"traits"`
	RuleGroups string        `json:"rule_groups"`
}

// viewedContent is an article as text, in which nothing has an effect that cannot be
// seen.
type viewedContent struct {
	Headers []headerField `json:"headers"`
	// HeadersCut and TextCut say that there is more than this.
	HeadersCut  bool         `json:"headers_cut"`
	Text        string       `json:"text"`
	TextCut     bool         `json:"text_cut"`
	Attachments []attachment `json:"attachments"`
}

type viewedTrait struct {
	Kind spamfilter.TraitKind `json:"kind"`
	Text string               `json:"text"`
	// Field and Pattern are those of the rule.
	Field   string `json:"field"`
	Pattern string `json:"pattern"`
}

// viewSpamArticle returns what became of an article, its hits, and the article itself
// if it is here.
func (s *daemon) viewSpamArticle(ctx context.Context, args []string) (viewedArticle, error) {
	shown, raw, err := s.lookUpSpam(ctx, args)
	if err != nil {
		return viewedArticle{}, err
	}
	viewed := viewedArticle{MessageID: shown.MessageID, Hits: shown.Hits, Unreadable: shown.Unreadable, Traits: []viewedTrait{}}
	if raw != nil {
		shown.Article = new(articleContent) // The words depend on whether there is one.
		viewed.Article = viewContent(raw)
		traits, err := s.admission.SpamTraits(raw, s.config().PathIdentity)
		if err != nil { // The article is shown all the same.
			slog.Warn("no rule can be suggested for an article", "message-id", shown.MessageID, "error", err)
		}
		for _, trait := range traits {
			text, _ := articletext.VisibleLine(trait.Text, maxTraitText)
			viewed.Traits = append(viewed.Traits, viewedTrait{trait.Kind, text, string(trait.Field), trait.Pattern})
		}
		viewed.RuleGroups = ruleGroups(raw, s.admission.Groups())
	}
	viewed.Fate = shown.fate()
	return viewed, nil
}

// ruleGroups returns a pattern for the carried groups that an article names.
func ruleGroups(raw []byte, catalogue groups.Catalogue) string {
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	var carried []string
	for _, name := range namedGroups(articletext.Fields(header, "newsgroups")["newsgroups"]) {
		if _, found := catalogue.Lookup(name); found && !slices.Contains(carried, name) {
			carried = append(carried, name)
		}
	}
	if len(carried) > maxRuleGroups {
		return ""
	}
	return strings.Join(carried, ",")
}

func viewContent(raw []byte) *viewedContent {
	decoded := articletext.Decode(raw, "")
	content := &viewedContent{Headers: []headerField{}, Attachments: []attachment{}, HeadersCut: slices.Contains(decoded.Cut, articletext.LimitHeaders)}
	left := maxViewedHeader
	for _, header := range decoded.Headers {
		name, wholeName := articletext.VisibleLine(header.Name, left)
		value, wholeValue := articletext.VisibleLine(header.Value, left-len(name))
		left -= len(name) + len(value)
		content.Headers = append(content.Headers, headerField{name, value})
		if !wholeName || !wholeValue {
			content.HeadersCut = true
			break
		}
	}
	var text strings.Builder
	content.collect(&text, decoded.Parts)
	shown, whole := articletext.VisibleText(text.String(), maxViewedText)
	content.Text = shown
	content.TextCut = !whole || slices.Contains(decoded.Cut, articletext.LimitText) || slices.Contains(decoded.Cut, articletext.LimitParts)
	return content
}

// collect writes the text of the parts, also of articles inside, and notes the
// attachments. Nothing of an attachment but its name is read.
func (c *viewedContent) collect(text *strings.Builder, parts []articletext.Part) {
	for _, part := range parts {
		if written := text.String(); written != "" && !strings.HasSuffix(written, "\n") {
			text.WriteByte('\n')
		}
		switch part.Kind {
		case articletext.KindQuote:
			for line := range strings.Lines(part.Text) {
				text.WriteString(strings.Repeat(">", part.Level) + " " + line)
			}
		case articletext.KindSignature:
			text.WriteString("-- \n" + part.Text)
		case articletext.KindAttachment:
			name, _ := articletext.VisibleLine(part.Name, maxViewedName)
			mediaType, _ := articletext.VisibleLine(part.Type, maxViewedName)
			c.Attachments = append(c.Attachments, attachment{name, mediaType, part.Size})
		case articletext.KindArticle:
			for _, header := range part.Headers {
				text.WriteString(header.Name + ": " + header.Value + "\n")
			}
			text.WriteByte('\n')
			c.collect(text, part.Parts)
		default:
			text.WriteString(part.Text)
		}
	}
}
