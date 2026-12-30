package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gonn/internal/article"
	"gonn/internal/articletext"
	"gonn/internal/control"
	"gonn/internal/groups"
	"gonn/internal/spamfilter"
	"gonn/internal/spamhits"
)

const (
	// listedHits is how many hits gonn spam list shows if not told otherwise.
	listedHits = 50
	// maxHitSender and maxHitSubject are their lengths in the list in bytes, and
	// maxRawHitField how much of the header field is decoded.
	maxHitSender   = 100
	maxHitSubject  = 200
	maxRawHitField = 1000
	// shownLines and shownBytes are how much of an article gonn spam show prints
	// without --full.
	shownLines = 60
	shownBytes = 6000
	// maxShownText is how much of a text gonn spam show has at all, in bytes.
	maxShownText = 1 << 20
	// maxTestedFile is the size of a file for gonn spam test in bytes. In base64 it
	// fits into a request (control.RequestSize).
	maxTestedFile = 4 << 20
)

func spamListCommand(site *string) *cobra.Command {
	list := withJSONOutput(&cobra.Command{
		Use:   "list",
		Short: "List what the checks and rules of the spam filter found, the latest first",
		Long: `List the hits of the last 30 days, at most 10,000, the latest first. An article
with several hits is there several times. The options leave out all other hits.

ACTION is what the check or rule says, and ARTICLE what became of the article.
The sender and the subject come from the article itself, so they are gone when it
is. Of a flood of the same thing, the list keeps the latest 100, and says how many
came before.`,
		Example: "  gonn spam list --check body --peer upstream",
		Args:    cobra.NoArgs,
	})
	flags := list.Flags()
	flags.String("check", "", "only hits of this check, or of all your rules with the word rule")
	flags.String("rule", "", "only hits of this rule")
	flags.String("peer", "", "only articles of this peer")
	flags.String("account", "", "only posts of this reader account")
	flags.Int("limit", listedHits, "list at most this many; 0 lists all")
	list.RunE = func(cmd *cobra.Command, _ []string) error {
		request := control.Request{Action: "spam.list"}
		flags.Visit(func(flag *pflag.Flag) {
			if slices.Contains([]string{"check", "rule", "peer", "account", "limit"}, flag.Name) {
				request.Args = append(request.Args, flag.Name+"="+flag.Value.String())
			}
		})
		return runStructuredCommand[spamHitList](cmd, *site, request)
	}
	return list
}

func spamShowCommand(site *string) *cobra.Command {
	var full bool
	show := withJSONOutput(&cobra.Command{
		Use:   "show <message-id>",
		Short: "Show an article, what the spam filter found in it, and what became of it",
		Long: `Show what became of an article, its hits, and the article itself if it is still
here, with its text decoded. A long article is cut unless --full is set. The JSON
form always has all of it, up to 1 MiB of text.`,
		Example: "  gonn spam show '<a1@example.net>'",
		Args:    cobra.ExactArgs(1),
	})
	show.Flags().BoolVar(&full, "full", false, "show the whole article")
	show.RunE = func(cmd *cobra.Command, args []string) error {
		shown, err := structuredReply[shownArticle](cmd, *site, control.Request{Action: "spam.show", Args: args})
		if err != nil {
			return err
		}
		shown.full = full
		return printReply(cmd, shown)
	}
	return show
}

func spamTestCommand(site *string) *cobra.Command {
	return withJSONOutput(&cobra.Command{
		Use:   "test <file|message-id>",
		Short: "Say what the spam filter would do with an article now",
		Long: `Say what the spam filter would do with an article if a peer sent it now. Nothing
is counted or changed. The article is in a file, in standard input if the name is
"-", or on the site if a Message-ID in angle brackets is given.

An article that the site has got is in the counts already, so the test counts one
more. The reasons to reject an article, which come before the filter, are not
looked at.`,
		Example: "  gonn spam test article.txt\n  gonn spam test '<a1@example.net>'",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			request := control.Request{Action: "spam.test", Args: []string{"id", args[0]}}
			if !article.ValidMessageID(args[0]) {
				raw, err := readArticleFile(cmd, args[0])
				if err != nil {
					return err
				}
				request.Args = []string{"article", base64.StdEncoding.EncodeToString(raw)}
			}
			return runStructuredCommand[spamTest](cmd, *site, request)
		},
	})
}

// readArticleFile reads an article from a file, or from standard input if name is
// "-". Its lines may end as in any text file.
func readArticleFile(cmd *cobra.Command, name string) ([]byte, error) {
	input := cmd.InOrStdin()
	if name != "-" {
		file, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		input = file
	}
	raw, err := io.ReadAll(io.LimitReader(input, maxTestedFile+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxTestedFile {
		return nil, errors.New("the article is larger than 4 MiB")
	}
	return withLineEnds(raw), nil
}

// withLineEnds returns an article with the line ends that it has in NNTP.
func withLineEnds(raw []byte) []byte {
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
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

// spamHitList is the reply of gonn spam list.
type spamHitList struct {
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

// listSpamHits lists the hits that fit args, each of which is the name of a flag
// and its value.
func (s *daemon) listSpamHits(ctx context.Context, args []string) (spamHitList, error) {
	limit := listedHits
	wanted := map[string]string{}
	for _, arg := range args {
		name, value, _ := strings.Cut(arg, "=")
		switch name {
		case "limit":
			var err error
			if limit, err = strconv.Atoi(value); err != nil || limit < 0 {
				return spamHitList{}, errors.New("--limit must be 0 or more")
			}
		case "check":
			if err := checkSpamCheck(value); err != nil {
				return spamHitList{}, err
			}
			wanted[name] = value
		case "rule", "peer", "account":
			if value == "" {
				return spamHitList{}, fmt.Errorf("--%s needs a name", name)
			}
			wanted[name] = value
		default:
			return spamHitList{}, fmt.Errorf("list takes no %q", name)
		}
	}
	fits := func(name, value string) bool {
		want, asked := wanted[name]
		return !asked || value == want
	}
	list := spamHitList{Hits: []listedHit{}}
	var last listedHit
	for _, hit := range s.spamHits.Latest(time.Now()) {
		if !fits("check", hit.Check) || !fits("rule", hit.Rule) || !fits("peer", hit.Peer) || !fits("account", hit.Account) {
			continue
		}
		list.Found++
		if limit > 0 && list.Found > limit {
			continue
		}
		listed := listedHit{spamHit: newSpamHit(hit)}
		if hit.MessageID == last.MessageID { // Several hits on one article.
			listed.Sender, listed.Subject, listed.Unreadable = last.Sender, last.Subject, last.Unreadable
		} else {
			raw, _, err := s.storedArticle(ctx, hit.MessageID)
			listed.Unreadable = errors.Is(err, errUnreadable)
			if err != nil && !listed.Unreadable {
				return spamHitList{}, err
			}
			if raw != nil {
				header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
				fields := articletext.Fields(header, "from", "subject")
				listed.Sender = hitField("From", fields["from"], maxHitSender)
				listed.Subject = hitField("Subject", fields["subject"], maxHitSubject)
			}
		}
		last = listed
		list.Hits = append(list.Hits, listed)
	}
	return list, nil
}

// checkSpamCheck refuses what is neither a check nor the word for all rules.
func checkSpamCheck(name string) error {
	names := spamCheckNames()
	if name != string(spamfilter.ByRule) && !slices.Contains(names, name) {
		return fmt.Errorf("%q is not a check; the checks are %s, and rule for your own rules", name, strings.Join(names, ", "))
	}
	return nil
}

func spamCheckNames() (names []string) {
	for _, check := range spamfilter.DefaultSettings().Checks() {
		names = append(names, string(check.Check))
	}
	return names
}

// hitField returns a header field that is safe to show, as articletext.Visible has it.
func hitField(name string, value []byte, size int) *string {
	text, _ := articletext.VisibleLine(articletext.DecodeField(name, beginningOfField(value)), size)
	text = strings.TrimSpace(text) // It may be cut after a blank.
	return &text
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

// errUnreadable is for one article that the disk does not give. The others may be
// all right.
var errUnreadable = errors.New("the article cannot be read")

// storedArticle returns an article and the groups that it is filed in, or nil if it
// is not here any more. With errUnreadable it returns the groups.
func (s *daemon) storedArticle(ctx context.Context, id string) (raw []byte, filed []string, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	found, err := s.articles.IndexedArticle(ctx, id)
	if err != nil || len(found.Memberships) == 0 {
		return nil, nil, err
	}
	for _, membership := range found.Memberships {
		filed = append(filed, membership.Group)
	}
	raw, err = s.storage.ReadArticle(found.Token)
	if err != nil {
		return nil, filed, fmt.Errorf("%w: %w", errUnreadable, err)
	}
	return raw, filed, nil
}

// Text lists the hits in aligned columns. A line below the oldest hit of a flood
// says how many came before.
func (l spamHitList) Text() string {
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

// shownArticle is the reply of gonn spam show.
type shownArticle struct {
	MessageID string `json:"message_id"`
	// Result is what became of the article, or empty if gonn cannot tell.
	Result string `json:"result"`
	// Known says that the Message-ID is in history.
	Known bool `json:"known"`
	// Groups are those in which the article is.
	Groups []string  `json:"groups"`
	Hits   []spamHit `json:"hits"`
	// Article is null if it is not here.
	Article *articleContent `json:"article"`
	// Unreadable says that the article is here, but cannot be read.
	Unreadable bool `json:"unreadable"`
	// full has Text print all of a long article.
	full bool
}

// articleContent is a decoded article, safe to print, as articletext.Visible has it.
type articleContent struct {
	Headers     []headerField `json:"headers"`
	Text        string        `json:"text"`
	Attachments []attachment  `json:"attachments"`
}

type headerField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type attachment struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int    `json:"size"`
}

func (s *daemon) showSpam(ctx context.Context, args []string) (shownArticle, error) {
	shown, raw, err := s.lookUpSpam(ctx, args)
	if raw != nil {
		shown.Article = contentOf(raw)
	}
	return shown, err
}

// lookUpSpam returns what became of an article, without its content, and the article
// if it is here.
func (s *daemon) lookUpSpam(ctx context.Context, args []string) (shown shownArticle, raw []byte, err error) {
	if len(args) != 1 || !article.ValidMessageID(args[0]) {
		return shownArticle{}, nil, errors.New("expected a Message-ID, such as '<a1@example.net>'")
	}
	shown = shownArticle{MessageID: args[0], Groups: []string{}, Hits: []spamHit{}}
	for _, hit := range s.spamHits.Latest(time.Now()) {
		if hit.MessageID == shown.MessageID {
			shown.Hits = append(shown.Hits, newSpamHit(hit))
		}
	}
	if len(shown.Hits) > 0 {
		shown.Result = shown.Hits[0].Result // That of the latest one.
	}
	raw, filed, err := s.storedArticle(ctx, shown.MessageID)
	shown.Unreadable = errors.Is(err, errUnreadable)
	switch {
	case shown.Unreadable:
		shown.Groups = filed
	case err != nil:
		return shownArticle{}, nil, err
	case raw != nil:
		shown.Groups = filed
	}
	catalogue := s.admission.Groups()
	isIn := func(own string) bool {
		_, carried := catalogue.Lookup(own)
		return !carried && slices.Contains(filed, own)
	}
	switch {
	case len(filed) == 0:
	case isIn(groups.Spam):
		shown.Result = spamhits.Dropped
	case isIn(groups.Junk):
		shown.Result = spamhits.Junk
	default:
		shown.Result = spamhits.Accepted
	}
	shown.Known, err = s.articles.Known(ctx, shown.MessageID)
	return shown, raw, err
}

func contentOf(raw []byte) *articleContent {
	decoded := articletext.Decode(raw, "")
	text, _ := articletext.VisibleText(articletext.Text(raw, maxShownText), maxShownText)
	content := &articleContent{Headers: []headerField{}, Text: text, Attachments: []attachment{}}
	for _, header := range decoded.Headers {
		content.Headers = append(content.Headers, headerField{visibleField(header.Name), visibleField(header.Value)})
	}
	for _, part := range decoded.Parts {
		if part.Kind == articletext.KindAttachment {
			content.Attachments = append(content.Attachments, attachment{visibleField(part.Name), visibleField(part.Type), part.Size})
		}
	}
	return content
}

func visibleField(text string) string {
	shown, _ := articletext.VisibleLine(text, maxShownText)
	return shown
}

// Text says what became of the article, lists its hits, and ends with the article.
func (a shownArticle) Text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s: %s\n", a.MessageID, a.fate())
	if len(a.Hits) == 0 {
		out.WriteString("the spam filter has no hits for it in its list\n")
	} else {
		w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "TIME\tCHECK\tCOUNT\tACTION\tARTICLE\tFROM")
		for _, hit := range a.Hits {
			fmt.Fprintln(w, hit.columns())
		}
		_ = w.Flush()
	}
	if a.Article == nil {
		return out.String()
	}
	out.WriteByte('\n')
	text := a.Article.text()
	shown := text
	if !a.full {
		shown = beginning(text)
	}
	out.WriteString(shown)
	if left := len(text) - len(shown); left > 0 {
		if !strings.HasSuffix(shown, "\n") {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "[%d more bytes; --full shows all]\n", left)
	}
	return out.String()
}

// fate says what became of the article.
func (a shownArticle) fate() string {
	here := a.Article != nil
	switch {
	case a.Unreadable:
		return a.Result + ", and is in " + strings.Join(a.Groups, ", ") + ", but cannot be read"
	case a.Result == spamhits.Dropped && here:
		return "dropped, with a copy in the group spam"
	case a.Result == spamhits.Dropped:
		return "dropped; there is no copy, or not any more"
	case here:
		return a.Result + ", and is in " + strings.Join(a.Groups, ", ")
	case a.Result == spamhits.Refused:
		return "refused when a reader posted it; no copy is kept"
	case a.Result == spamhits.Forwarded:
		return "forwarded to the moderator, and not here"
	case a.Result == spamhits.Rejected:
		return "rejected after the filter had seen it"
	case a.Result != "":
		return a.Result + ", but not here any more"
	case a.Known:
		return "gonn knows the Message-ID, but has no article: it was dropped, rejected or withdrawn, or is gone"
	}
	return "gonn does not know this Message-ID"
}

func (c articleContent) text() string {
	var out strings.Builder
	for _, header := range c.Headers {
		fmt.Fprintf(&out, "%s: %s\n", header.Name, header.Value)
	}
	out.WriteByte('\n')
	out.WriteString(c.Text)
	if c.Text != "" && !strings.HasSuffix(c.Text, "\n") {
		out.WriteByte('\n')
	}
	for _, a := range c.Attachments {
		fmt.Fprintf(&out, "[attachment %s, %s, %d bytes]\n", cmp.Or(a.Name, "without a name"), cmp.Or(a.Type, "no type"), a.Size)
	}
	return out.String()
}

// beginning returns as much of a text as is shown without --full.
func beginning(text string) string {
	end := 0
	for range shownLines {
		length := strings.IndexByte(text[end:], '\n')
		if length < 0 {
			end = len(text)
			break
		}
		end += length + 1
	}
	if end > shownBytes {
		for end = shownBytes; !utf8.RuneStart(text[end]); {
			end--
		}
	}
	return text[:end]
}

// spamTest is the reply of gonn spam test.
type spamTest struct {
	MessageID string `json:"message_id"`
	// Result is accepted or dropped.
	Result string `json:"result"`
	// AcceptedBy is the accept rule that the article fits, or empty.
	AcceptedBy string `json:"accepted_by"`
	// Exempt says that the filter leaves the article out.
	Exempt bool       `json:"exempt"`
	Hits   []foundHit `json:"hits"`
}

// testSpam looks at the article with a Message-ID, or at one in base64.
func (s *daemon) testSpam(ctx context.Context, args []string) (spamTest, error) {
	if len(args) != 2 || args[0] != "id" && args[0] != "article" {
		return spamTest{}, errors.New("expected id or article, and a value")
	}
	var raw []byte
	var err error
	if args[0] == "article" {
		raw, err = base64.StdEncoding.DecodeString(args[1])
	} else if raw, _, err = s.storedArticle(ctx, args[1]); err == nil && raw == nil {
		err = fmt.Errorf("the article %s is not here", args[1])
	}
	if err != nil {
		return spamTest{}, err
	}
	verdict, err := s.admission.LookForSpam(raw, s.config().PathIdentity)
	if err != nil {
		return spamTest{}, err
	}
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	id := articletext.Fields(header, "message-id")["message-id"]
	test := spamTest{
		MessageID: strings.TrimSpace(string(id)), Result: spamhits.Accepted,
		AcceptedBy: verdict.AcceptedBy, Exempt: verdict.Exempt, Hits: []foundHit{},
	}
	if verdict.Drop {
		test.Result = spamhits.Dropped
	}
	for _, hit := range verdict.Hits {
		test.Hits = append(test.Hits, foundHit{Check: string(hit.Check), Rule: hit.Rule, Count: hit.Count, Limit: hit.Limit, Action: string(hit.Action)})
	}
	return test, nil
}

// Text says what would become of the article, and lists the hits.
func (t spamTest) Text() string {
	switch {
	case t.Exempt:
		return "would pass: the filter leaves it out, since all carried groups that it names are moderated\n"
	case t.AcceptedBy != "":
		return "would pass: the rule " + t.AcceptedBy + " accepts it\n"
	case len(t.Hits) == 0:
		return "would pass: no check or rule hits\n"
	}
	var out strings.Builder
	if t.Result == spamhits.Dropped {
		out.WriteString("would be dropped\n")
	} else {
		out.WriteString("would pass, and be reported\n")
	}
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CHECK\tCOUNT\tACTION")
	for _, hit := range t.Hits {
		fmt.Fprintln(w, hit.columns())
	}
	_ = w.Flush()
	return out.String()
}
