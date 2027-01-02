package readerapi

import (
	"bytes"
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/threads"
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
func readMenuRow(ctx context.Context, group reader.Group, entry articles.GroupArticle) (menuRow, error) {
	found, err := group.Read(ctx, entry)
	if err != nil {
		return menuRow{}, err
	}
	return newMenuRow(found), nil
}

func newMenuRow(found reader.Article) menuRow {
	header, body, _ := bytes.Cut(found.Raw, []byte("\r\n\r\n"))
	fields := articletext.Fields(header, "subject", "from", "date", "injection-date", "references", "in-reply-to")
	subject := articletext.DecodeField("Subject", fields["subject"])
	// Not the decoded field: there an encoded name could pass for an address.
	_, address := articletext.SplitAuthor(string(fields["from"]))
	return menuRow{
		MessageID:  found.MessageID,
		Subject:    clip(subject, maxMenuSubject),
		SubjectKey: strings.Clone(subjectKey(subject)),
		AuthorKey:  authorKey(clip(address, maxRuleAddress+1)),
		From:       clip(authorName(articletext.DecodeField("From", fields["from"])), maxMenuFrom),
		Date:       articletext.SentDate(string(fields["date"]), string(fields["injection-date"])),
		References: cloned(threads.References(string(fields["references"]), string(fields["in-reply-to"]))),
		Lines:      bytes.Count(body, []byte("\r\n")),
	}
}

// authorName returns the name of the first author in a decoded From field,
// or the address if there is no name. A name that looks like an address
// itself comes with the real one: it returns the whole field.
func authorName(from string) string {
	shown, mailbox := articletext.SplitAuthor(from)
	switch {
	case shown == "":
		return mailbox
	case strings.Contains(shown, "@"):
		return from
	}
	return shown
}

// clip returns at most limit characters of a text, the last one an ellipsis
// if some are missing.
func clip(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return strings.Clone(text)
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

// cloned copies each text of the list, which it changes.
func cloned(list []string) []string {
	for i, text := range list {
		list[i] = strings.Clone(text)
	}
	return list
}
