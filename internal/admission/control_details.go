package admission

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gonn/internal/articletext"
	"gonn/internal/checkgroups"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/spool"
)

// The article of a control message comes from a stranger, so what is shown of it has
// limits: of the header and the text in bytes, and of each line in characters.
const (
	maxShownHeader = 64 << 10
	maxShownText   = 512 << 10
	maxShownLine   = 1000
)

// ControlEffect is what approving a newgroup or rmgroup does to its group now.
type ControlEffect struct {
	// Kind is add, change or remove, none if the catalogue is as the message wants
	// it, or refused.
	Kind string `json:"kind"`
	// Before is the group as the site carries it, and After as it would be. One is
	// missing for a group that is not carried.
	Before *ListedGroup `json:"before,omitempty"`
	After  *ListedGroup `json:"after,omitempty"`
	// Refused is why approving fails.
	Refused string `json:"refused,omitempty"`
}

// effectOf returns what approving the message does, or nil for a checkgroups,
// which its script applies. It copies no catalogue, since a list has many.
func effectOf(catalogue groups.Catalogue, control metadata.PendingControl) *ControlEffect {
	if control.Checkgroups != nil {
		return nil
	}
	if err := checkApprovable(control); err != nil {
		return &ControlEffect{Kind: "refused", Refused: err.Error()}
	}
	effect := &ControlEffect{Kind: "none"}
	current, carried := catalogue.Lookup(control.Scope)
	if carried {
		before := listedGroup(current)
		effect.Before = &before
	}
	if control.Kind == "rmgroup" {
		if carried {
			effect.Kind = "remove"
		}
		return effect
	}
	after := listedGroup(proposedGroup(current, control))
	effect.After = &after
	switch {
	case !carried:
		effect.Kind = "add"
	case after != *effect.Before:
		effect.Kind = "change"
	}
	return effect
}

// text says the same in one line.
func (e ControlEffect) text(scope string) string {
	switch e.Kind {
	case "add":
		return "adds " + e.After.text()
	case "change":
		return "changes " + e.Before.text() + " to " + e.After.text()
	case "remove":
		return "removes " + e.Before.text()
	case "refused":
		return "is refused: " + e.Refused
	default:
		return "changes nothing: " + scope + " is as the message wants it"
	}
}

func (g ListedGroup) text() string {
	state := "unmoderated"
	if g.Moderated {
		state = fmt.Sprintf("moderated (%s)", g.Submission)
	}
	text := g.Name + ", " + state
	if g.Description != "" {
		text += ", " + articletext.SafeLine(g.Description, groups.MaxDescriptionBytes)
	}
	return text
}

// A stranger can write as many hierarchies into a scope as gonn reads, and as many
// digits into a serial as fit. Of these the list has only the first.
const (
	maxListedHierarchies = 20
	// maxListedNames is how many bytes of names there are at which no other one follows.
	maxListedNames  = 1000
	maxListedDigits = 100
)

// listControl is the entry of a pending control. carried returns the
// hierarchies of the catalogue, which only a checkgroups needs. If it is cut, it is that
// of the list, which has not all of a long scope, and else it has all.
func listControl(catalogue groups.Catalogue, carried func() checkgroups.CarriedSet, control metadata.PendingControl, cut bool) ListedControl {
	listed := ListedControl{
		MessageID: control.MessageID, Command: control.Kind, Scope: control.Scope,
		Moderated: control.Moderated, Description: control.Description,
		Sender: articletext.SafeLine(articletext.DecodeField("From", []byte(control.Sender)), maxSender),
		Posted: secondOf(control.Posted), Received: secondOf(control.Received), Signed: secondOf(control.Signed),
		Signature: listedSignature(control.Signature), Effect: effectOf(catalogue, control),
	}
	if cg := control.Checkgroups; cg != nil {
		listed.Serial = cg.Serial
		fresh := carried().NewIn(control.Scope)
		if !cut {
			listed.NewHierarchies = slices.Collect(fresh)
			return listed
		}
		if len(cg.Serial) > maxListedDigits {
			listed.Serial = cg.Serial[:maxListedDigits] + "…"
		}
		listed.NewHierarchies, listed.NewCount = firstNames(fresh)
		if first, count := firstNames(checkgroups.IncludedFirst(control.Scope)); count > 0 {
			listed.Scope, listed.ScopeCount = strings.Join(first, " "), count
		}
	}
	return listed
}

// firstNames returns the first names of a list, and the number of all if it leaves some
// out or shortens one. It returns 0 if it has them all.
func firstNames(names iter.Seq[string]) (first []string, count int) {
	size, cut := 0, false
	for name := range names {
		if count++; cut || len(first) == maxListedHierarchies || size >= maxListedNames {
			cut = true
			continue
		}
		if len(name) > groups.MaxNameBytes {
			name, cut = name[:groups.MaxNameBytes]+"…", true
		}
		first, size = append(first, name), size+len(name)
	}
	if !cut {
		count = 0
	}
	return first, count
}

// secondOf is a time for JSON, or nil for the zero time.
func secondOf(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	at = at.UTC().Truncate(time.Second)
	return &at
}

// FoundControl is the reply of controlmsg.find: a pending control as the list has
// it, or null if there is none.
type FoundControl struct {
	Message *ListedControl `json:"message"`
}

// FindControl looks up the pending control that args name.
func (a *Service) FindControl(ctx context.Context, args []string) (FoundControl, error) {
	control, found, err := a.namedControl(ctx, args)
	if err != nil || !found {
		return FoundControl{}, err
	}
	listed := a.listOne(a.Groups(), control, true)
	return FoundControl{&listed}, nil
}

func (a *Service) namedControl(ctx context.Context, args []string) (metadata.PendingControl, bool, error) {
	if len(args) != 1 {
		return metadata.PendingControl{}, false, errors.New("expected one pending control Message-ID")
	}
	return a.controls.PendingControl(ctx, args[0])
}

func (a *Service) listOne(catalogue groups.Catalogue, control metadata.PendingControl, cut bool) ListedControl {
	return listControl(catalogue, func() checkgroups.CarriedSet { return checkgroups.NewCarriedSet(catalogue) }, control, cut)
}

// ControlDetails is the reply of group control show. Its Message has the whole scope.
type ControlDetails struct {
	Message ListedControl `json:"message"`
	// Checkgroups is there for a checkgroups only.
	Checkgroups *CheckgroupsSummary `json:"checkgroups,omitempty"`
	// Article is null if it cannot be shown, and ArticleError says why.
	Article      *ControlArticle `json:"article"`
	ArticleError string          `json:"article_error,omitempty"`
}

// CheckgroupsSummary counts what a checkgroups lists, and the changes of its script.
type CheckgroupsSummary struct {
	Listed int `json:"listed"`
	// Skipped is the number of lines that gonn did not use.
	Skipped int `json:"skipped"`
	checkgroups.Counts
}

// ControlArticle is the article of a control message, decoded, as text. Characters
// that have an effect but cannot be seen are written as [U+202E], in both.
type ControlArticle struct {
	Headers []articletext.Header `json:"headers"`
	// Text has lines with a line feed between them.
	Text string `json:"text"`
	// Cut says that something was left out because it is too long.
	Cut bool `json:"cut"`
}

// ShowControl returns all that is known of the pending control that args name, with
// its article.
func (a *Service) ShowControl(ctx context.Context, args []string) (ControlDetails, error) {
	control, found, err := a.namedControl(ctx, args)
	if err != nil {
		return ControlDetails{}, err
	}
	if !found {
		return ControlDetails{}, fmt.Errorf("no pending group control message %q", args[0])
	}
	catalogue := a.Groups()
	details := ControlDetails{Message: a.listOne(catalogue, control, false)}
	if cg := control.Checkgroups; cg != nil {
		scope, err := checkgroups.ParseScope(control.Scope)
		if err != nil {
			return ControlDetails{}, err
		}
		comparison := checkgroups.Compare(catalogue, scope, cg.Groups)
		details.Checkgroups = &CheckgroupsSummary{len(cg.Groups), cg.Skipped, checkgroups.CountsOf(comparison.Changes)}
	}
	raw, err := a.storedArticle(ctx, control.MessageID)
	switch {
	case err != nil:
		slog.Warn("the article of a pending control message cannot be read", "message-id", control.MessageID, "error", err)
		details.ArticleError = "the article cannot be read; the log has the reason"
	case raw == nil:
		details.ArticleError = "gonn does not have the article: it was not kept because it names no carried group, or it was overwritten since"
	default:
		shown := showArticle(raw)
		details.Article = &shown
	}
	return details, nil
}

// storedArticle returns the article with a Message-ID, or nil if it is not here.
func (a *Service) storedArticle(ctx context.Context, id string) ([]byte, error) {
	token, err := a.history.Token(ctx, id)
	if errors.Is(err, spool.ErrUnavailable) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a.storage.ReadArticle(token)
}

// showArticle decodes the article of a control message.
func showArticle(raw []byte) ControlArticle {
	decoded := articletext.Decode(raw, "")
	shown := ControlArticle{Headers: []articletext.Header{}, Cut: len(decoded.Cut) > 0}
	left := maxShownHeader
	for _, header := range decoded.Headers {
		name, _ := visibleLine(header.Name)
		value, cut := visibleLine(header.Value)
		if left -= len(name) + len(value); left < 0 {
			shown.Cut = true
			break
		}
		shown.Cut = shown.Cut || cut
		shown.Headers = append(shown.Headers, articletext.Header{Name: name, Value: value})
	}
	var text strings.Builder
	writeParts(&text, raw, decoded.Parts)
	var body strings.Builder
	for line := range strings.Lines(text.String()) {
		line, cut := visibleLine(strings.TrimSuffix(line, "\n"))
		if body.Len()+len(line) >= maxShownText {
			shown.Cut = true
			break
		}
		shown.Cut = shown.Cut || cut
		body.WriteString(line + "\n")
	}
	shown.Text = strings.TrimRight(body.String(), "\n")
	return shown
}

// writeParts writes the parts of an article as one text. The lists of groups, which
// are attachments for other readers, are shown, since they are what the message is
// about.
func writeParts(text *strings.Builder, raw []byte, parts []articletext.Part) {
	for _, part := range parts {
		if text.Len() > 0 && !strings.HasSuffix(text.String()[text.Len()-1:], "\n") {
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
			if part.Type == "application/news-groupinfo" || part.Type == "application/news-checkgroups" {
				if _, content, ok := articletext.Attachment(raw, "", part.Number); ok {
					plain := append([]byte("Content-Type: text/plain\r\n\r\n"), content...)
					writeParts(text, plain, articletext.Decode(plain, "").Parts)
					continue
				}
			}
			fmt.Fprintf(text, "[attachment %q, %s, %d bytes]\n", part.Name, part.Type, part.Size)
		case articletext.KindArticle:
			for _, header := range part.Headers {
				text.WriteString(header.Name + ": " + header.Value + "\n")
			}
			text.WriteByte('\n')
			writeParts(text, raw, part.Parts)
		default:
			text.WriteString(part.Text)
		}
	}
}

// visibleLine returns a line with at most maxShownLine characters, in which nothing
// has an effect that cannot be seen: control characters, those that change the
// direction of writing, and other invisible ones are written as their numbers. It
// says whether the line was longer.
func visibleLine(line string) (string, bool) {
	var shown strings.Builder
	count := 0
	for at, character := range articletext.Visible(line) {
		if count++; count > maxShownLine {
			fmt.Fprintf(&shown, " [%d more characters]", utf8.RuneCountInString(line[at:]))
			return shown.String(), true
		}
		shown.WriteString(character)
	}
	return shown.String(), false
}

// Text shows the facts, one in a line, then the header and the text of the article.
func (d ControlDetails) Text() string {
	var output strings.Builder
	fact := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&output, "%s: %s\n", name, value)
		}
	}
	at := func(at *time.Time) string {
		if at == nil {
			return ""
		}
		return at.Format(time.RFC3339)
	}
	m := d.Message
	command := m.Command + " " + m.Scope
	if m.Moderated {
		command += " moderated"
	}
	if m.Serial != "" {
		command += " #" + m.Serial
	}
	fact("message", m.MessageID)
	fact("command", command)
	fact("signature", m.Signature.String())
	fact("signed", at(m.Signed))
	fact("sender", m.Sender)
	fact("date", at(m.Posted))
	fact("received", at(m.Received))
	if m.Effect != nil {
		fact("approving it", m.Effect.text(m.Scope))
	}
	if c := d.Checkgroups; c != nil {
		fact("lists", fmt.Sprintf("%d groups, %d lines skipped", c.Listed, c.Skipped))
		fact("new to this site", strings.Join(m.NewHierarchies, " "))
		fact("its script", fmt.Sprintf("%d to add, %d to remove, %d to re-moderate, %d to describe", c.Add, c.Remove, c.Moderate, c.Describe))
	}
	if d.Article == nil {
		fact("article", d.ArticleError)
		return output.String()
	}
	output.WriteByte('\n')
	for _, header := range d.Article.Headers {
		fmt.Fprintf(&output, "%s: %s\n", header.Name, header.Value)
	}
	output.WriteString("\n" + d.Article.Text + "\n")
	if d.Article.Cut {
		output.WriteString("[too long; not all is shown]\n")
	}
	return output.String()
}
