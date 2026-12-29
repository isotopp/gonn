package admission

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"gonn/internal/article"
	"gonn/internal/groups"
)

var (
	errNoCarriedGroup = errors.New("article has no carried newsgroup")
	errJunkOff        = errors.New("articles.junk is false")
	errJunkCarried    = errors.New("the site carries a group called junk")
)

// junkWarnInterval is how often a junk buffer that takes no articles is logged.
const junkWarnInterval = time.Minute

// JunkOff says why articles for unknown groups are rejected, or nil if they are
// filed in groups.Junk.
func (s State) JunkOff() error {
	if !s.Articles.Junk {
		return errJunkOff
	}
	if _, carried := s.Groups.Lookup(groups.Junk); carried {
		return errJunkCarried
	}
	return s.Storage.JunkOff()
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
func (a *Service) fileUnknown(ctx context.Context, transfer Transfer, parsed article.Parsed, raw []byte, active State) decision {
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

// warnJunk logs now and then that the junk buffer did not take an article.
func (a *Service) warnJunk(id string, err error) {
	now := a.now()
	a.mu.Lock()
	quiet := !a.junkWarned.IsZero() && now.Sub(a.junkWarned) < junkWarnInterval
	if !quiet {
		a.junkWarned = now
	}
	a.mu.Unlock()
	if !quiet {
		slog.Warn("article for unknown groups rejected, the junk buffer did not take it", "message-id", id, "error", err)
	}
}
