package reader

import "context"

// Number returns the number of an article in the group, or false if Article
// would not find one. It does not read the article, so it does not notice a
// damaged one.
func (g Group) Number(ctx context.Context, messageID string) (int64, bool, error) {
	numbers, err := g.view.Numbers(ctx, messageID)
	for _, membership := range numbers {
		if membership.Group == g.Name {
			return membership.Number, true, nil
		}
	}
	return 0, false, err
}
