package reader

import (
	"context"
	"errors"
	"slices"

	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/headerfollow"
)

// ErrNoHeaderFile means that there is no complete header file now: it is
// switched off, is being made, or cannot be made.
var ErrNoHeaderFile = errors.New("there is no complete header file")

// Search searches the header file, as headerfile.File.Search does, for articles
// in the visible groups that query.Group accepts, and in all visible ones
// without it. A hit names only visible groups. It may be of an article that has
// gone, which Hit tells.
func (v *View) Search(ctx context.Context, query headerfile.Query) ([]headerfile.Hit, error) {
	wanted := query.Group
	query.Group = func(name []byte) bool {
		_, visible := v.Group(string(name))
		return visible && (wanted == nil || wanted(name))
	}
	return v.askHeaders(func(headers HeaderFile) ([]headerfile.Hit, error) { return headers.Search(ctx, query) })
}

// Thread returns the articles that headerfile.File.Thread finds, without those
// in no visible group. The limit counts these too. So some of the articles may
// be there only because of one that the account may not see: the caller has to
// check that each belongs to the thread by what the account sees.
func (v *View) Thread(ctx context.Context, messageIDs []string, limit int) ([]headerfile.Hit, error) {
	return v.askHeaders(func(headers HeaderFile) ([]headerfile.Hit, error) { return headers.Thread(ctx, messageIDs, limit) })
}

func (v *View) askHeaders(question func(HeaderFile) ([]headerfile.Hit, error)) ([]headerfile.Hit, error) {
	headers := v.service.headers
	if headers == nil || !headers.Complete() {
		return nil, ErrNoHeaderFile
	}
	hits, err := question(headers)
	// A rebuild may have begun meanwhile, and the answer come from a file that
	// lacks the newest articles.
	if errors.Is(err, headerfollow.ErrOff) || err == nil && !headers.Complete() {
		return nil, ErrNoHeaderFile
	}
	if err != nil {
		return nil, err
	}
	visible := hits[:0]
	for _, hit := range hits {
		hit.Groups = slices.DeleteFunc(hit.Groups, func(group headerfile.Group) bool {
			_, ok := v.Group(group.Name)
			return !ok
		})
		if len(hit.Groups) > 0 {
			visible = append(visible, hit)
		}
	}
	return visible, nil
}

// Hit reads the article of a hit that Search or Thread gave, or returns
// ErrNoArticle if it has gone. The article store names the article, and its
// Message-ID has to be the one that the file has the hash of.
func (v *View) Hit(ctx context.Context, hit headerfile.Hit) (Article, error) {
	for _, place := range hit.Groups {
		group, visible := v.Group(place.Name)
		if !visible {
			continue
		}
		found, err := group.Article(ctx, place.Number)
		if err != nil {
			return Article{}, err
		}
		if headerfile.HashOf(found.MessageID) != hit.Message {
			return Article{}, ErrNoArticle
		}
		return found, nil
	}
	return Article{}, ErrNoArticle
}
