package spamdesk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamstats"
)

const (
	// maxHitSender and maxHitSubject are their lengths in the list in bytes, and
	// maxRawHitField how much of the header field is decoded.
	maxHitSender   = 100
	maxHitSubject  = 200
	maxRawHitField = 1000
	// hitRowsPerPage is how many rows a page of the list has. For each, gonn reads an
	// article.
	hitRowsPerPage = 50
	// maxHitChoices is how many names a filter offers, those with the latest hits.
	maxHitChoices = 500
	// maxHitGroups is how many groups of an article the list names.
	maxHitGroups = 5
)

// Question says which hits somebody asks for. A field that is empty leaves none out.
type Question struct {
	// Check is one of Checks, or spamfilter.ByRule for all of the operator's rules.
	Check   string
	Rule    string
	Peer    string
	Account string
	// Action is what the check or rule says.
	Action string
	// Until is the ID of the latest hit to look at, or 0.
	Until int64
}

func (q Question) fits(hit spamhits.Hit) bool {
	for _, each := range [][2]string{{q.Check, hit.Check}, {q.Rule, hit.Rule}, {q.Peer, hit.Peer}, {q.Account, hit.Account}, {q.Action, hit.Action}} {
		if each[0] != "" && each[0] != each[1] {
			return false
		}
	}
	return q.Until == 0 || hit.ID <= q.Until
}

// of returns the hits that fit, in their order.
func (q Question) of(hits []spamhits.Hit) (fitting []spamhits.Hit) {
	for _, hit := range hits {
		if q.fits(hit) {
			fitting = append(fitting, hit)
		}
	}
	return fitting
}

// Place is where in the list a page begins, and what is open there.
type Place struct {
	// Next is that of the page before, or 0 for the first page.
	Next int64
	// Open is the ID of a hit in the row to open, or 0.
	Open int64
}

// Checks returns the names of all checks.
func Checks() (names []string) {
	for _, check := range spamfilter.DefaultSettings().Checks() {
		names = append(names, string(check.Check))
	}
	return names
}

// spamHit is a hit in the replies.
type spamHit struct {
	Time      time.Time `json:"time"`
	MessageID string    `json:"message_id"`
	foundHit
	// Result is what became of the article.
	Result  string `json:"result"`
	Peer    string `json:"peer"`
	Account string `json:"account"`
	// Earlier is spamhits.Hit.Earlier.
	Earlier int64 `json:"earlier"`
}

// foundHit is what a check or a rule says.
type foundHit struct {
	Check string `json:"check"`
	Rule  string `json:"rule"`
	// Count and Limit are 0 if there is nothing to count.
	Count  int    `json:"count"`
	Limit  int    `json:"limit"`
	Action string `json:"action"`
}

func newSpamHit(hit spamhits.Hit) spamHit {
	return spamHit{
		Time: hit.At.UTC(), MessageID: hit.MessageID,
		foundHit: foundHit{Check: hit.Check, Rule: hit.Rule, Count: hit.Count, Limit: hit.Limit, Action: hit.Action},
		Result:   hit.Result, Peer: hit.Peer, Account: hit.Account, Earlier: hit.Earlier,
	}
}

// columns are the check or rule, the count and the action.
func (h foundHit) columns() string {
	check, count := h.Check, "-"
	if h.Rule != "" {
		check += " " + h.Rule
	}
	if h.Limit > 0 {
		count = fmt.Sprintf("%d > %d", h.Count, h.Limit)
	}
	return check + "\t" + count + "\t" + h.Action
}

func (h spamHit) columns() string {
	source := "peer " + h.Peer
	if h.Account != "" {
		source = "account " + h.Account
	}
	return h.Time.Local().Format(time.DateTime) + "\t" + h.foundHit.columns() + "\t" + h.Result + "\t" + source
}

// HitList is the reply of gonn spam list.
type HitList struct {
	Hits []listedHit `json:"hits"`
	// Found is how many hits there are, also those above the limit.
	Found int `json:"found"`
}

type listedHit struct {
	spamHit
	// Sender and Subject are null if the article is gone or Unreadable.
	Sender  *string `json:"sender"`
	Subject *string `json:"subject"`
	// Unreadable says that the article is here, but cannot be read.
	Unreadable bool `json:"unreadable"`
}

// List returns the hits that a question is for, the latest first, each by itself. limit is
// how many, or 0 for all.
func (d *Desk) List(ctx context.Context, question Question, limit int) (HitList, error) {
	hits := question.of(d.hits.Latest(time.Now()))
	list := HitList{Hits: []listedHit{}, Found: len(hits)}
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	lines := articleLines{}
	for _, hit := range hits {
		line, err := d.lineOf(ctx, hit.MessageID, lines)
		if err != nil {
			return HitList{}, err
		}
		listed := listedHit{spamHit: newSpamHit(hit), Unreadable: line.unreadable}
		if line.here {
			// They may be cut after a blank.
			sender, subject := strings.TrimSpace(line.sender.text), strings.TrimSpace(line.subject.text)
			listed.Sender, listed.Subject = &sender, &subject
		}
		list.Hits = append(list.Hits, listed)
	}
	return list, nil
}

// Text lists the hits in aligned columns. A line below the oldest hit of a flood
// says how many came before.
func (l HitList) Text() string {
	if l.Found == 0 {
		return "there are no hits\n"
	}
	var table, out strings.Builder
	w := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TIME\tCHECK\tCOUNT\tACTION\tARTICLE\tFROM\tMESSAGE-ID\tSENDER\tSUBJECT")
	for _, hit := range l.Hits {
		sender, subject := "(gone)", "(gone)"
		if hit.Sender != nil && hit.Subject != nil {
			sender, subject = *hit.Sender, *hit.Subject
		} else if hit.Unreadable {
			sender, subject = "(unreadable)", "(unreadable)"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", hit.columns(), hit.MessageID, sender, subject)
	}
	_ = w.Flush()
	header, rows, _ := strings.Cut(trimLines(table.String()), "\n")
	out.WriteString(header + "\n")
	for _, hit := range l.Hits {
		var row string
		row, rows, _ = strings.Cut(rows, "\n")
		out.WriteString(row + "\n")
		if hit.Earlier > 0 {
			fmt.Fprintf(&out, "  and %d earlier like this one, which are no longer in the list\n", hit.Earlier)
		}
	}
	if more := l.Found - len(l.Hits); more > 0 {
		fmt.Fprintf(&out, "%d more hits; --limit 0 lists all\n", more)
	}
	return out.String()
}

// HitPage is the reply of spam.find.
type HitPage struct {
	Rows []hitRow `json:"rows"`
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
	Choices hitChoices `json:"choices"`
}

type hitChoices struct {
	Checks   []string `json:"checks"`
	Rules    []string `json:"rules"`
	Peers    []string `json:"peers"`
	Accounts []string `json:"accounts"`
}

// hitRow is a hit, or a flood with its latest hit.
type hitRow struct {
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

// Find returns a page of the hits that a question is for, with those of a flood in one row.
func (d *Desk) Find(ctx context.Context, question Question, place Place) (HitPage, error) {
	page, rows := pageOfHits(d.hits.Latest(time.Now()), question, place.Next)
	lines := articleLines{}
	view := func(hit spamhits.Hit) (viewedHit, error) {
		viewed := viewedHit{ID: hit.ID, spamHit: newSpamHit(hit)}
		line, err := d.lineOf(ctx, hit.MessageID, lines)
		viewed.describe(line)
		return viewed, err
	}
	for _, row := range rows {
		listed := hitRow{Hits: len(row), First: row[len(row)-1].At.UTC(), Earlier: row[len(row)-1].Earlier}
		sources := map[spamhits.Source]bool{}
		open := false
		for _, hit := range row {
			sources[spamhits.Source{Peer: hit.Peer, Account: hit.Account}] = true
			if hit.Result == spamhits.Dropped || hit.Result == spamhits.Refused {
				listed.Dropped++
			}
			open = open || hit.ID == place.Open
		}
		listed.Sources = len(sources)
		var err error
		if listed.viewedHit, err = view(row[0]); err != nil {
			return HitPage{}, err
		}
		if open && len(row) > 1 {
			for _, hit := range row {
				one, err := view(hit)
				if err != nil {
					return HitPage{}, err
				}
				listed.Opened = append(listed.Opened, one)
			}
		}
		page.Rows = append(page.Rows, listed)
	}
	return page, nil
}

// pageOfHits returns the page that the question is for, still without its rows, and
// the hits of each row. next is that of Place.
func pageOfHits(hits []spamhits.Hit, question Question, next int64) (page HitPage, rows [][]spamhits.Hit) {
	page = HitPage{Rows: []hitRow{}, Until: question.Until, Choices: choicesOf(hits)}
	if page.Until == 0 && len(hits) > 0 {
		page.Until = hits[0].ID
	}
	fitting := question.of(hits)
	rows = spamstats.Rows(fitting)
	page.Found, page.Total = len(fitting), len(rows)
	if next > 0 {
		page.Before = len(rows)
		if at := slices.IndexFunc(rows, func(row []spamhits.Hit) bool { return row[0].ID <= next }); at >= 0 {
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
func choicesOf(hits []spamhits.Hit) hitChoices {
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
	return hitChoices{Checks: Checks(), Rules: sorted(rules), Peers: sorted(peers), Accounts: sorted(accounts)}
}

// articleLine is what the lists show of an article. It is empty but for unreadable if the
// article is gone or cannot be read.
type articleLine struct {
	here, unreadable bool
	sender, subject  shownField
	// groups are the first ones that the article names, and groupCount is the number of all.
	groups     []shownField
	groupCount int
}

// shownField is a header field as articletext.Visible has it.
type shownField struct {
	text string
	cut  bool // There is more.
}

func (f shownField) marked() string {
	if f.cut {
		return f.text + "…"
	}
	return f.text
}

// articleLines has those that were read already, by Message-ID.
type articleLines map[string]articleLine

// lineOf returns what the lists show of the article with a Message-ID.
func (d *Desk) lineOf(ctx context.Context, id string, lines articleLines) (articleLine, error) {
	line, read := lines[id]
	if read {
		return line, nil
	}
	raw, _, err := d.admission.StoredArticle(ctx, id)
	switch {
	case errors.Is(err, admission.ErrUnreadable):
		line.unreadable = true
	case err != nil:
		return line, err
	case raw != nil:
		line = readLine(raw)
	}
	lines[id] = line
	return line, nil
}

func readLine(raw []byte) articleLine {
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	fields := articletext.Fields(header, "from", "subject", "newsgroups")
	line := articleLine{here: true, sender: showField("From", fields["from"], maxHitSender), subject: showField("Subject", fields["subject"], maxHitSubject)}
	for _, name := range namedGroups(fields["newsgroups"]) {
		if line.groupCount++; line.groupCount <= maxHitGroups {
			line.groups = append(line.groups, showField("Newsgroups", []byte(name), maxHitSender))
		}
	}
	return line
}

func showField(name string, value []byte, size int) shownField {
	text, whole := articletext.VisibleLine(articletext.DecodeField(name, beginningOfField(value)), size)
	return shownField{text, !whole || len(value) > maxRawHitField}
}

// describe enters what the browser shows of an article.
func (v *viewedHit) describe(line articleLine) {
	v.Unreadable = line.unreadable
	if !line.here {
		return
	}
	sender, subject := line.sender.marked(), line.subject.marked()
	v.Sender, v.Subject, v.Groups, v.GroupCount = &sender, &subject, []string{}, line.groupCount
	for _, group := range line.groups {
		v.Groups = append(v.Groups, group.marked())
	}
}

// senderAndSubject returns the two as the list has them.
func senderAndSubject(raw []byte) (sender, subject string) {
	line := readLine(raw)
	return strings.TrimSpace(line.sender.text), strings.TrimSpace(line.subject.text)
}

// beginningOfField returns as much of a header field as is decoded. It does not end
// within a character, or the field would no longer count as UTF-8.
func beginningOfField(value []byte) []byte {
	end := min(len(value), maxRawHitField)
	for i := 0; i < utf8.UTFMax && end > 0 && end < len(value) && !utf8.RuneStart(value[end]); i++ {
		end--
	}
	return value[:end]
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

// trimLines takes the blanks from the ends of lines, which an empty last column
// leaves there.
func trimLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}
