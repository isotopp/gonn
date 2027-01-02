package headerfollow

import (
	"bytes"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/threads"
)

// row makes the row of an article. ok is false if it has none: the article is gone or
// damaged, or the disk failed to read it, which is the error.
func (f *Follower) row(article articles.FiledArticle) (row headerfile.Row, ok bool, err error) {
	// Anybody can write an article. One that stopped gonn here would do so again
	// at each start.
	defer func() {
		if why := recover(); why != nil {
			f.log.Error("an article is left out of the header file", "message-id", article.MessageID, "panic", why)
			ok = false
		}
	}()
	raw, err := f.options.Read(article.Token)
	if err != nil || raw == nil {
		return headerfile.Row{}, false, err
	}
	return newRow(article, raw), true, nil
}

// newRow reads the header of an article as the menu of the web newsreader does.
func newRow(article articles.FiledArticle, raw []byte) headerfile.Row {
	header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	fields := articletext.Fields(header, "subject", "from", "date", "injection-date", "references", "in-reply-to")
	row := headerfile.Row{
		ID: article.HistoryID, Arrived: article.ArrivedAt, MessageID: article.MessageID,
		Posted:  articletext.SentDate(string(fields["date"]), string(fields["injection-date"])),
		Subject: articletext.DecodeField("Subject", fields["subject"]),
		Groups:  make([]headerfile.Group, 0, len(article.Memberships)),
	}
	row.Name, _ = articletext.SplitAuthor(articletext.DecodeField("From", fields["from"]))
	_, row.Address = articletext.SplitAuthor(string(fields["from"]))
	if above := threads.References(string(fields["references"]), string(fields["in-reply-to"])); len(above) > 0 {
		row.Parent = above[len(above)-1]
	}
	for _, group := range article.Memberships {
		row.Groups = append(row.Groups, headerfile.Group{Name: group.Group, Number: group.Number})
	}
	return row
}
