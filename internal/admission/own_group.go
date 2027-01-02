package admission

import (
	"context"
	"fmt"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/storage"
)

// NoRoomFor says why a site cannot have an own group (groups.IsOwn), or nil if it
// can. It does not look at the settings.
func NoRoomFor(group string, carried groups.Catalogue, active storage.Snapshot) error {
	if _, found := carried.Lookup(group); found {
		return fmt.Errorf("the site carries a group called %s", group)
	}
	return active.NoPlaceFor(group)
}

// fileOwn files an article of a peer in an own group alone, for which NoRoomFor
// has no objection. No storage rule applies. The article is not relayed, and a
// control message in it changes no group: so Finish does not get it.
func (a *Service) fileOwn(ctx context.Context, group string, transfer Transfer, parsed article.Parsed, raw []byte, active State) (Committed, error) {
	raw, parsed, err := article.RelayPath(raw, parsed, transfer.PathIdentity, transfer.Identities)
	if err != nil {
		return Committed{Result: counters.TransferRejected, unstored: true}, err
	}
	return a.Commit(ctx, active, Article{
		Source: transfer.Peer, Parsed: parsed, Raw: raw, Arrived: a.now(),
		Filed: []string{group}, Destination: group, own: group,
	})
}

// checkOwnNotAdded refuses a group file that adds a group with the name of an own
// group by hand. What strangers sent would then be in an ordinary group, for
// everybody to see.
func checkOwnNotAdded(current, next groups.Catalogue) error {
	for _, name := range []string{groups.Junk, groups.Spam} {
		_, had := current.Lookup(name)
		if _, has := next.Lookup(name); has && !had {
			return fmt.Errorf("groups.yaml: %w", checkAddable(name))
		}
	}
	return nil
}
