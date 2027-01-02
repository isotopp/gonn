package reader

import (
	"context"
	"slices"

	"github.com/isotopp/gonn/internal/articles"
)

// WalkCrossposts calls visit for the group's articles from number first to
// last that are in other visible groups too, in order, with those groups and
// its numbers there. An error from visit ends it.
//
// It reads no article, so it may also visit one that was overwritten. It
// asks the article store once for each article in the group, and holds
// nothing open between.
func (g Group) WalkCrossposts(ctx context.Context, first, last int64, visit func(others []articles.GroupMembership) error) error {
	return g.Walk(ctx, first, last, func(entry articles.GroupArticle) error {
		_, visible, err := g.view.locate(ctx, entry.MessageID)
		if err != nil {
			return err
		}
		others := slices.DeleteFunc(visible, func(m articles.GroupMembership) bool { return m.Group == g.Name })
		if len(others) == 0 {
			return nil
		}
		return visit(others)
	})
}
