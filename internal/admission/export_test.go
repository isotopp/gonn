package admission

import "context"

// CreateGroupsLikeWhile is CreateGroupsLike, and calls meanwhile each time that it
// has chosen the groups and before it creates them.
func (a *Service) CreateGroupsLikeWhile(ctx context.Context, args []string, meanwhile func()) (string, error) {
	return a.create(ctx, func(view unknownView) (choice, error) {
		chosen, err := view.chooseLike(args)
		meanwhile()
		return chosen, err
	})
}

// CreateUnknownGroupsWhile is the same for CreateUnknownGroups.
func (a *Service) CreateUnknownGroupsWhile(ctx context.Context, args []string, meanwhile func()) (string, error) {
	return a.create(ctx, func(view unknownView) (choice, error) {
		chosen, err := view.chooseNamed(args)
		meanwhile()
		return chosen, err
	})
}
