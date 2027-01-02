package spamdesk

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
)

const (
	// shownLines and shownBytes are how much of an article ShownArticle.Text has if it is
	// not Full.
	shownLines = 60
	shownBytes = 6000
	// maxShownText is how much of a text the terminal gets at all, in bytes.
	maxShownText = 1 << 20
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

// ShownArticle is the reply of gonn spam show.
type ShownArticle struct {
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
	// Full has Text print all of a long article.
	Full bool `json:"-"`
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

// Show returns what became of an article, its hits, and the article itself if it is here,
// for the terminal.
func (d *Desk) Show(ctx context.Context, id string) (ShownArticle, error) {
	shown, raw, err := d.lookUp(ctx, id)
	if raw != nil {
		shown.Article = contentOf(raw)
	}
	return shown, err
}

// lookUp returns what became of an article, without its content, and the article
// if it is here.
func (d *Desk) lookUp(ctx context.Context, id string) (shown ShownArticle, raw []byte, err error) {
	if !article.ValidMessageID(id) {
		return ShownArticle{}, nil, errors.New("expected a Message-ID, such as '<a1@example.net>'")
	}
	shown = ShownArticle{MessageID: id, Groups: []string{}, Hits: []spamHit{}}
	for _, hit := range d.hits.Latest(time.Now()) {
		if hit.MessageID == shown.MessageID {
			shown.Hits = append(shown.Hits, newSpamHit(hit))
		}
	}
	if len(shown.Hits) > 0 {
		shown.Result = shown.Hits[0].Result // That of the latest one.
	}
	raw, filed, err := d.admission.StoredArticle(ctx, shown.MessageID)
	shown.Unreadable = errors.Is(err, admission.ErrUnreadable)
	switch {
	case shown.Unreadable:
		shown.Groups = filed
	case err != nil:
		return ShownArticle{}, nil, err
	case raw != nil:
		shown.Groups = filed
	}
	catalogue := d.admission.Groups()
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
	shown.Known, err = d.articles.Known(ctx, shown.MessageID)
	return shown, raw, err
}

func contentOf(raw []byte) *articleContent {
	decoded := articletext.Decode(raw, "")
	text, whole := articletext.VisibleText(articletext.Text(raw, maxShownText), maxShownText)
	if textCut(decoded, whole) {
		text += "\n[cut after 1 MiB]\n"
	}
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

// textCut reports whether an article has more text than is shown. whole says whether all
// of its decoded text is.
func textCut(decoded articletext.Article, whole bool) bool {
	return !whole || slices.Contains(decoded.Cut, articletext.LimitText) || slices.Contains(decoded.Cut, articletext.LimitParts)
}

func visibleField(text string) string {
	shown, _ := articletext.VisibleLine(text, maxShownText)
	return shown
}

// Text says what became of the article, lists its hits, and ends with the article.
func (a ShownArticle) Text() string {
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
	if !a.Full {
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
func (a ShownArticle) fate() string {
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

// ViewedArticle is the reply of spam.view.
type ViewedArticle struct {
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

// View returns what became of an article, its hits, and the article itself
// if it is here, for the browser. Strangers wrote all of an article, and every text of one
// goes through articletext.VisibleText here. The browser gets it as JSON, and shows it as
// text.
func (d *Desk) View(ctx context.Context, id string) (ViewedArticle, error) {
	shown, raw, err := d.lookUp(ctx, id)
	if err != nil {
		return ViewedArticle{}, err
	}
	viewed := ViewedArticle{MessageID: shown.MessageID, Hits: shown.Hits, Unreadable: shown.Unreadable, Traits: []viewedTrait{}}
	if raw != nil {
		shown.Article = new(articleContent) // The words depend on whether there is one.
		viewed.Article = viewContent(raw)
		traits, err := d.admission.SpamTraits(raw, d.pathIdentity())
		if err != nil { // The article is shown all the same.
			slog.Warn("no rule can be suggested for an article", "message-id", shown.MessageID, "error", err)
		}
		for _, trait := range traits {
			text, _ := articletext.VisibleLine(trait.Text, maxTraitText)
			viewed.Traits = append(viewed.Traits, viewedTrait{trait.Kind, text, string(trait.Field), trait.Pattern})
		}
		viewed.RuleGroups = ruleGroups(raw, d.admission.Groups())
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
	content.addAttachments(decoded.Parts)
	var text strings.Builder
	for line := range articletext.Lines(decoded.Parts, nil) {
		if text.WriteString(line); text.Len() > maxViewedText {
			break // What is shown is at least as long.
		}
	}
	shown, whole := articletext.VisibleText(text.String(), maxViewedText)
	content.Text = shown
	content.TextCut = textCut(decoded, whole)
	return content
}

// addAttachments notes the attachments, also those of articles inside. Nothing of an
// attachment but its name is read.
func (c *viewedContent) addAttachments(parts []articletext.Part) {
	for _, part := range parts {
		switch part.Kind {
		case articletext.KindAttachment:
			name, _ := articletext.VisibleLine(part.Name, maxViewedName)
			mediaType, _ := articletext.VisibleLine(part.Type, maxViewedName)
			c.Attachments = append(c.Attachments, attachment{name, mediaType, part.Size})
		case articletext.KindArticle:
			c.addAttachments(part.Parts)
		}
	}
}
