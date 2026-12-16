package readerapi

import (
	"bytes"
	"context"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"gonn/internal/articles"
	"gonn/internal/articletext"
	"gonn/internal/reader"
	"gonn/internal/threads"
)

// The most characters a menu shows of a header field.
const (
	maxMenuSubject = 200
	maxMenuFrom    = 80
)

// menuRow is what a menu needs of an article, decoded. It depends on nothing
// but the article: it is the same for every reader, group and time. Its size
// is limited, whatever the article holds.
type menuRow struct {
	MessageID string
	Subject   string
	// From is the author's name, or the address of one without a name.
	From string
	// SubjectKey and AuthorKey are what rules compare.
	SubjectKey, AuthorKey string
	Date                  time.Time
	// References are those that threads.References returns.
	References []string
	Lines      int
}

// readMenuRow reads the row of an article that Walk gave. It returns
// reader.ErrNoArticle if the article has gone since.
//
// A cache of rows by Message-ID belongs here. Walk names only articles that
// are there at this moment, so a menu leaves out a cancelled one even if its
// row is still kept.
func readMenuRow(ctx context.Context, group reader.Group, entry articles.GroupArticle) (menuRow, error) {
	found, err := group.Read(ctx, entry)
	if err != nil {
		return menuRow{}, err
	}
	return newMenuRow(found), nil
}

func newMenuRow(found reader.Article) menuRow {
	header, body, _ := bytes.Cut(found.Raw, []byte("\r\n\r\n"))
	fields := menuFields(header)
	subject := decodeField("Subject", fields["subject"])
	// Not the decoded field: there an encoded name could pass for an address.
	_, address := splitAuthor(string(fields["from"]))
	return menuRow{
		MessageID:  found.MessageID,
		Subject:    clip(subject, maxMenuSubject),
		SubjectKey: subjectKey(subject),
		AuthorKey:  authorKey(clip(address, maxRuleAddress+1)),
		From:       clip(authorName(decodeField("From", fields["from"])), maxMenuFrom),
		Date:       menuDate(string(fields["date"]), string(fields["injection-date"])),
		References: threads.References(string(fields["references"]), string(fields["in-reply-to"])),
		Lines:      bytes.Count(body, []byte("\r\n")),
	}
}

// menuFields returns the unfolded values of the fields a menu needs, by
// their names in lower case. Of a repeated field the first one counts.
func menuFields(header []byte) map[string][]byte {
	fields := make(map[string][]byte, 6)
	current := ""
	for line := range bytes.SplitSeq(header, []byte("\r\n")) {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			if current != "" {
				fields[current] = append(fields[current], line...)
			}
			continue
		}
		current = ""
		name, value, _ := bytes.Cut(line, []byte(":"))
		if len(name) > len("injection-date") {
			continue
		}
		switch lower := strings.ToLower(string(name)); lower {
		case "subject", "from", "date", "injection-date", "references", "in-reply-to":
			if _, repeated := fields[lower]; !repeated {
				current = lower
				// A copy, since a continuation would be written behind it.
				fields[lower] = bytes.Clone(value)
			}
		}
	}
	return fields
}

// decodeField decodes an unfolded value as Decode does for an article. Each
// goes alone, so that one that is too long does not keep out the next.
func decodeField(name string, value []byte) string {
	decoded := articletext.Decode(append([]byte(name+": "), value...), "")
	if len(decoded.Headers) == 0 {
		return ""
	}
	return decoded.Headers[0].Value
}

// menuDate returns when an article was sent. gonn files none without a valid
// Date, or with one from the future, unless it has an Injection-Date: then
// only that was compared with the clock. So that one stands in for a Date
// more than a day later, as well as for one before 1970. It is close to the
// time of arrival, and it is in the article, so no other lookup is needed.
func menuDate(date, injectionDate string) time.Time {
	// The space after the colon has to go: with it, ParseDate takes no zone
	// in letters, such as GMT.
	sent, err := mail.ParseDate(strings.TrimSpace(date))
	usable := err == nil && sent.Unix() >= 0
	injected, err := mail.ParseDate(strings.TrimSpace(injectionDate))
	if err == nil && (!usable || sent.After(injected.Add(24*time.Hour))) {
		sent, usable = injected, injected.Unix() >= 0
	}
	// JSON has no years beyond 9999.
	if sent = sent.UTC(); !usable || sent.Year() > 9999 {
		return time.Unix(0, 0).UTC()
	}
	return sent
}

// authorName returns the name of the first author in a decoded From field,
// or the address if there is no name. A name that looks like an address
// itself comes with the real one: it returns the whole field.
func authorName(from string) string {
	shown, mailbox := splitAuthor(from)
	switch {
	case shown == "":
		return mailbox
	case strings.Contains(shown, "@"):
		return from
	}
	return shown
}

// splitAuthor returns the name and the address of the first author in a From
// field. Each is empty if it is missing.
func splitAuthor(from string) (shown, mailbox string) {
	var name, address, comment strings.Builder
	var quoted, escaped, inAddress, hasAddress bool
	comments := 0
	out := func() *strings.Builder {
		switch {
		case comments > 0:
			return &comment
		case inAddress:
			return &address
		}
		return &name
	}
scan:
	for _, r := range from {
		switch {
		case escaped:
			escaped = false
			out().WriteRune(r)
		case r == '\\' && (quoted || comments > 0):
			escaped = true
		case r == '"' && comments == 0:
			quoted = !quoted
		case quoted:
			out().WriteRune(r)
		case r == '(':
			if comments++; comments > 1 {
				comment.WriteRune(r)
			}
		case r == ')' && comments > 0:
			if comments--; comments > 0 {
				comment.WriteRune(r)
			}
		case comments > 0:
			comment.WriteRune(r)
		case r == '<':
			inAddress, hasAddress = true, true
		case r == '>':
			inAddress = false
		case r == ',':
			break scan
		default:
			out().WriteRune(r)
		}
	}
	shown, mailbox = strings.TrimSpace(name.String()), strings.TrimSpace(address.String())
	if !hasAddress {
		// What stands outside of the comments is the address.
		shown, mailbox = "", shown
	}
	if shown == "" {
		shown = strings.TrimSpace(comment.String())
	}
	return shown, mailbox
}

// clip returns at most limit characters of a text, the last one an ellipsis
// if some are missing.
func clip(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	count := 0
	for at := range text {
		if count++; count == limit {
			// The text is a new one, so that a row does not keep the rest.
			return text[:at] + "…"
		}
	}
	return text
}
