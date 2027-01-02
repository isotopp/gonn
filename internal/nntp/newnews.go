package nntp

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/searchlimit"
)

// newnewsPage is how many rows of history NEWNEWS reads at a time. A page
// takes a few milliseconds, and is all that a running command keeps in
// memory.
const newnewsPage = 1000

// newnews answers NEWNEWS of RFC 3977 §7.4 with the Message-IDs of the
// articles that arrived at or after the date and time in the visible
// groups the wildmat selects, newest first. An article filed in several of
// them is one row of history, so it is listed once. Each page is read
// before any of it is written, so a slow client keeps no read transaction
// open. A list of more than one page takes turns with the long commands of others.
func (s *nntpSession) newnews(ctx context.Context, view *reader.View, _, args string) error {
	pattern, rest := nntpwire.SplitToken(strings.Trim(args, " \t"))
	wildmat, ok := parseReaderWildmat(pattern)
	if !ok || pattern == "" {
		return s.reply(501, "Invalid wildmat")
	}
	since, ok := parseSince(rest, s.service.admission.Now())
	if !ok {
		return s.reply(501, "Invalid date or time")
	}
	selected := func(group string) bool {
		if !wildmat.match(group) {
			return false
		}
		_, visible := view.Group(group)
		return visible
	}
	page, next, err := s.service.history.ArrivalsSince(ctx, since, 0, newnewsPage)
	if err != nil {
		return s.reply(403, "Article list temporarily unavailable")
	}
	var output bytes.Buffer
	collect := func() {
		active := s.service.storage.Active()
		for _, arrival := range page {
			if slices.ContainsFunc(arrival.Groups, selected) && !active.Overwritten(arrival.Token) {
				output.WriteString(arrival.MessageID + "\r\n")
			}
		}
	}
	collect()
	// list writes the Message-IDs of the first page, and of those after it. It
	// gives others the turn while it writes.
	list := func(ctx context.Context, turns *turns) error {
		// The command has a turn from the start, but the first page is read already.
		if err := turns.take(ctx); err != nil {
			return err
		}
		turns.give()
		if err := s.reply(230, "List of new articles follows"); err != nil {
			return err
		}
		block := s.block()
		for {
			if _, err := output.WriteTo(block); err != nil {
				return err
			}
			if next == 0 {
				return finishReaderBlock(block)
			}
			if err := turns.take(ctx); err != nil {
				return err
			}
			if page, next, err = s.service.history.ArrivalsSince(ctx, since, next, newnewsPage); err != nil {
				return err
			}
			collect()
			turns.give()
		}
	}
	if next == 0 {
		return list(ctx, nil)
	}
	err = s.inTurns(ctx, list)
	if errors.Is(err, searchlimit.ErrTooMany) {
		return s.tooManyLarge()
	}
	return err
}
