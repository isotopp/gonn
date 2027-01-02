package admission

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
)

// TimeCarriedGroups brings the creation times in the metadata store in
// line with the catalogue at start: groups that stay keep their times,
// groups without one get now and the creator gonn, and groups no longer
// carried lose theirs. With a new metadata store, this times every carried
// group at that start. A group added to the file while the daemon was stopped
// is timed the same way, and a newgroup that waits for it is dropped as in
// dropCarried.
func TimeCarriedGroups(ctx context.Context, controls *metadata.Store, catalogue groups.Catalogue, now time.Time) error {
	names := groupNames(catalogue)
	if err := controls.DeleteYieldingNewgroups(ctx, names); err != nil {
		return err
	}
	return controls.ReconcileGroupCreations(ctx, names, metadata.CreatorGonn, now)
}

func groupNames(catalogue groups.Catalogue) []string {
	entries := catalogue.Entries()
	names := make([]string, len(entries))
	for i, group := range entries {
		names[i] = group.Name
	}
	return names
}

// maxSender is how many bytes of a Sender or From are kept. An address has at
// most 254, but the header field can be as long as the article.
const maxSender = 512

// controlSender is the creator a group control article names: its
// Sender, else its From, cut to maxSender.
func controlSender(parsed article.Parsed) string {
	sender := strings.TrimSpace(parsed.Headers.Get("Sender"))
	if sender == "" {
		sender = strings.TrimSpace(parsed.Headers.Get("From"))
	}
	if len(sender) <= maxSender {
		return sender
	}
	end := maxSender
	for end > maxSender-utf8.UTFMax && !utf8.RuneStart(sender[end]) {
		end--
	}
	return strings.TrimSpace(sender[:end])
}

// recordGroupChanges takes the groups added off the proposals (dropCarried),
// records their creation, at now and by creator, and forgets the groups
// removed. It runs after the group
// file is saved, which is the catalogue: a failed write is logged, and
// the next start times a group left without a row with the creator gonn
// and drops a stale row. A Service without a store records nothing. The
// caller holds groupsMu.
func (a *Service) recordGroupChanges(added, removed []string, creator string) {
	a.dropCarried(added)
	if len(added) == 0 && len(removed) == 0 || a.controls == nil {
		return
	}
	if !a.state.WritesStores() {
		slog.Warn("record group creation times", "error", a.state.Snapshot().Reason)
		return
	}
	err := a.controls.RecordGroupChanges(context.Background(), added, removed, creator, a.now())
	a.state.ControlWrite(err)
	if err != nil {
		slog.Warn("record group creation times", "error", err)
	}
}

// reconcileGroupCreations records the groups a reloaded catalogue adds
// with the creator operator, keeps the times of the groups that stay,
// and forgets the groups it drops. A failed write is logged, as in
// recordGroupChanges. The caller holds groupsMu.
func (a *Service) reconcileGroupCreations(catalogue groups.Catalogue) {
	if a.controls == nil {
		return
	}
	if !a.state.WritesStores() {
		slog.Warn("record group creation times", "error", a.state.Snapshot().Reason)
		return
	}
	err := a.controls.ReconcileGroupCreations(context.Background(), groupNames(catalogue),
		metadata.CreatorOperator, a.now())
	a.state.ControlWrite(err)
	if err != nil {
		slog.Warn("record group creation times", "error", err)
	}
}
