package admission

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/groups"
	"gonn/internal/junklist"
	"gonn/internal/storage"
)

var (
	errNoCarriedGroup = errors.New("article has no carried newsgroup")
	errJunkOff        = errors.New("articles.junk is false")
	errJunkCarried    = errors.New("the site carries a group called junk")
)

// JunkOff says why articles for unknown groups are rejected, or nil if they are
// filed in groups.Junk.
func (s State) JunkOff() error {
	if !s.Articles.Junk {
		return errJunkOff
	}
	return NoRoomForJunk(s.Groups, s.Storage)
}

// NoRoomForJunk says why a site cannot have the group groups.Junk, whether or not
// articles.junk is true, or nil if it can.
func NoRoomForJunk(carried groups.Catalogue, active storage.Snapshot) error {
	if _, found := carried.Lookup(groups.Junk); found {
		return errJunkCarried
	}
	return active.JunkOff()
}

// PublishJunkList replaces the junk list, and takes the groups that it has out of
// the counts. It returns the number of these. An article that is being decided on
// can still count for such a group.
func (a *Service) PublishJunkList(list junklist.List) (removed int) {
	a.settingsMu.Lock()
	a.junkList = list
	a.settingsMu.Unlock()
	if a.unknown == nil {
		return 0
	}
	return a.unknown.RemoveMatching(list.Match)
}

// currentJunkList is the junk list as it is now. It takes the settings lock.
func (a *Service) currentJunkList() junklist.List {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.junkList
}

// decidedAgainst reports whether the junk list has a group that a message would
// create. It never has a carried one.
func decidedAgainst(list junklist.List, catalogue groups.Catalogue, command, group string) bool {
	if command != "newgroup" || !list.Match(group) {
		return false
	}
	_, carried := catalogue.Lookup(group)
	return !carried
}

// unlisted returns the groups of an article without a carried one that the junk
// list does not have. Without any, the operator decided against the article: it is
// rejected and does not count. A newgroup for a group of the list has none.
func (a *Service) unlisted(parsed article.Parsed, active State) []string {
	if message, ok := groupControlFromArticle(parsed); ok && decidedAgainst(active.JunkList, active.Groups, message.Command, message.Group) {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(parsed.Newsgroups), active.JunkList.Match)
}

// fileUnknown decides on an article of a peer that names no carried group and is
// no genuine control message. It is filed in groups.Junk alone if that is on,
// and else rejected. Every such article comes here once it has passed all other
// checks, and only one that is deferred comes again.
//
// An article in junk is not relayed, and a control message in it changes no
// group: so Finish does not get it. No storage rule applies.
//
// Nobody asked for these articles, so trouble with their buffer is no reason to
// defer them, which ends a streaming connection. They are rejected then.
//
// The article counts for unlisted, which are the groups that the junk list does
// not have, in junk or rejected. It does not come again, since history has it in
// both cases.
//
// newgroup is the message in the article that checkUncarried has for the review
// list, or nil. One for a carried group is not listed: it has to name a carried
// group in Newsgroups to say anything about it.
func (a *Service) fileUnknown(ctx context.Context, transfer Transfer, parsed article.Parsed, raw []byte, active State, unlisted []string, newgroup *checkedControl) decision {
	decided := a.fileJunk(ctx, transfer, parsed, raw, active)
	if !decided.final && decided.disposition != counters.TransferJunked {
		return decided
	}
	if newgroup != nil {
		if _, carried := active.Groups.Lookup(newgroup.control.Scope); !carried {
			a.takeGroupControl(context.WithoutCancel(ctx), *newgroup)
		}
	}
	if a.unknown != nil {
		parsed.Newsgroups = unlisted
		a.unknown.Count(parsed, transfer.Peer)
	}
	return decided
}

// fileJunk files an article for fileUnknown, or rejects it.
func (a *Service) fileJunk(ctx context.Context, transfer Transfer, parsed article.Parsed, raw []byte, active State) decision {
	reject := rejected(errNoCarriedGroup)
	if active.JunkOff() != nil {
		return reject
	}
	raw, parsed, err := article.RelayPath(raw, parsed, transfer.PathIdentity, transfer.Identities)
	if err != nil {
		return reject
	}
	committed, err := a.Commit(ctx, active, Article{
		Source: transfer.Peer, Parsed: parsed, Raw: raw, Arrived: a.now(),
		Filed: []string{groups.Junk}, Destination: groups.Junk, junk: true,
	})
	if committed.unstored && ctx.Err() == nil {
		a.warnJunk(parsed.MessageID, err)
		return reject
	}
	return decision{disposition: committed.Result, err: err}
}

// SaveUnknownGroups writes the counts of the unknown groups to the metadata
// database. The daemon calls it now and then, and when it stops. A failure is
// logged once, until it works again; the counts stay in memory until then.
func (a *Service) SaveUnknownGroups(ctx context.Context) {
	if a.unknown == nil || !a.state.WritesStores() {
		return
	}
	err := a.unknown.Save(ctx)
	a.state.ControlWrite(err)
	if failed := err != nil; a.unknownFailed.Swap(failed) != failed {
		if failed {
			slog.Warn("write the counts of unknown groups", "error", err)
		} else {
			slog.Info("the counts of unknown groups are written again")
		}
	}
}

// warnJunk logs, at most once a minute, that the junk buffer did not take an article.
func (a *Service) warnJunk(id string, err error) {
	if a.junkWarned.due(a.now()) {
		slog.Warn("article for unknown groups rejected, the junk buffer did not take it", "message-id", id, "error", err)
	}
}
