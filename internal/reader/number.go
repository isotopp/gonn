package reader

import "context"

// Number returns the number of an article in the group, or false if Article
// would not find one. It does not read the article, so it does not notice a
// damaged one.
func (g Group) Number(ctx context.Context, messageID string) (int64, bool, error) {
	indexed, err := g.view.service.articles.IndexedArticle(ctx, messageID)
	if err != nil {
		return 0, false, err
	}
	for _, membership := range indexed.Memberships {
		if membership.Group == g.Name {
			return membership.Number, !g.view.service.storage.Active().Overwritten(indexed.Token), nil
		}
	}
	return 0, false, nil
}
