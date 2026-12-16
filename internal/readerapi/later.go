package readerapi

import (
	"bytes"
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"gonn/internal/articletext"
	"gonn/internal/reader"
	"gonn/internal/userdb"
)

// The limits of GET /later.
const (
	// maxLater is the most articles in an answer. Each is read from the
	// spool.
	maxLater = 500
	// maxLaterTried is how many marks are tried for them. Some articles may
	// be gone.
	maxLaterTried = 10_000
	// maxLaterText is the length of a subject or a name, in bytes.
	maxLaterText = 500
)

// laterArticle is an article in the answer to GET /later.
type laterArticle struct {
	Group  string `json:"group"`
	Number int64  `json:"number"`
	headline
	// Since is when it was marked.
	Since time.Time `json:"since"`
}

// headline is what a list shows of an article.
type headline struct {
	Subject string `json:"subject"`
	// From is the name of the author, or the address if there is no name.
	From string `json:"from"`
	// Date is nil if the article has no usable one.
	Date *time.Time `json:"date"`
	// Bidi is as in articletext.Part, for Subject and From.
	Bidi bool `json:"bidi,omitempty"`
}

// getLater lists the articles kept for later in all visible groups, the last
// one marked first.
func (s *service) getLater(c *call, _ none) (any, error) {
	marked, err := c.DB.Later(c.Context())
	if err != nil {
		return nil, err
	}
	// Reading the articles does not need the database.
	c.DB.Return()

	list, more, err := readLater(c.Context(), c.View, marked)
	if err != nil {
		return nil, err
	}
	return struct {
		Articles []laterArticle `json:"articles"`
		// More says that the list was cut off.
		More bool `json:"more"`
	}{list, more}, nil
}

// readLater reads the marked articles that are visible and not gone, within
// the limits, and says whether it left any untried.
func readLater(ctx context.Context, view *reader.View, marked []userdb.LaterArticle) (list []laterArticle, more bool, err error) {
	list = []laterArticle{}
	lows := make(map[string]int64)
	tried := 0
	for _, mark := range marked {
		group, ok := view.Group(mark.Group)
		if !ok {
			continue
		}
		low, known := lows[mark.Group]
		if !known {
			present, err := presentNumbers(ctx, group)
			if err != nil {
				return nil, false, err
			}
			low = present.Low
			lows[mark.Group] = low
		}
		if mark.Number < low {
			continue // It expired.
		}
		if len(list) == maxLater || tried == maxLaterTried {
			return list, true, nil
		}
		tried++
		article, err := group.Article(ctx, mark.Number)
		if errors.Is(err, reader.ErrNoArticle) {
			continue
		} else if err != nil {
			return nil, false, err
		}
		list = append(list, laterArticle{mark.Group, mark.Number, readHeadline(article.Raw), mark.Since.UTC()})
	}
	return list, false, nil
}

// readHeadline decodes what a list shows of an article.
func readHeadline(raw []byte) headline {
	if end := bytes.Index(raw, []byte("\r\n\r\n")); end >= 0 {
		raw = raw[:end+2]
	}
	var line headline
	seen := make(map[string]bool)
	for _, header := range articletext.Decode(raw, "").Headers {
		name := strings.ToLower(header.Name)
		if seen[name] {
			continue
		}
		seen[name] = true
		switch name {
		case "subject":
			line.Subject = shorten(header.Value)
			line.Bidi = line.Bidi || header.Bidi
		case "from":
			line.From = shorten(authorName(header.Value))
			line.Bidi = line.Bidi || header.Bidi
		case "date":
			date, err := mail.ParseDate(header.Value)
			// JSON has no years beyond these.
			if date = date.UTC(); err == nil && date.Year() >= 0 && date.Year() <= 9999 {
				line.Date = &date
			}
		}
	}
	return line
}

// authorName returns the name of the first author in a decoded From header,
// or the address if there is no name. A value that is no address stays as it
// is.
func authorName(from string) string {
	authors, err := mail.ParseAddressList(from)
	if err != nil {
		return from
	}
	if name := strings.TrimSpace(authors[0].Name); name != "" {
		return name
	}
	return authors[0].Address
}

// shorten cuts a text to maxLaterText, at the end of a character.
func shorten(text string) string {
	if len(text) <= maxLaterText {
		return text
	}
	end := maxLaterText
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}
