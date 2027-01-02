package readerapi

import (
	"context"
	"errors"
	"time"

	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/userdb"
)

// The limits of GET /later.
const (
	// maxLater is the most articles in an answer. Each is read from the
	// spool.
	maxLater = 500
	// maxLaterTried is how many marks are tried for them. Some articles may
	// be gone.
	maxLaterTried = 10_000
)

// laterList is the answer to GET /later.
type laterList struct {
	Articles []laterArticle `json:"articles"`
	// More says that the list was cut off.
	More bool `json:"more"`
}

// laterArticle is an article in the answer to GET /later. It shows the same
// as a menu does.
type laterArticle struct {
	Group   string    `json:"group"`
	Number  int64     `json:"number"`
	Subject string    `json:"subject"`
	From    string    `json:"from"`
	Date    time.Time `json:"date"`
	// Since is when it was marked.
	Since time.Time `json:"since"`
}

// getLater lists the articles kept for later in all visible groups, the last
// one marked first.
func (s *service) getLater(c *call, _ none) (laterList, error) {
	marked, err := c.DB.Later(c.Context())
	if err != nil {
		return laterList{}, err
	}
	// Reading the articles does not need the database.
	c.DB.Return()

	list, more, err := readLater(c.Context(), c.View, marked)
	if err != nil {
		return laterList{}, err
	}
	return laterList{list, more}, nil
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
		row := newMenuRow(article)
		list = append(list, laterArticle{mark.Group, mark.Number, row.Subject, row.From, row.Date, mark.Since.UTC()})
	}
	return list, false, nil
}
