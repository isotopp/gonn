package nntp

import (
	"bufio"
	"context"
	"slices"
	"strings"

	"gonn/internal/nntpwire"
	"gonn/internal/reader"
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
// open.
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
	if err := s.reply(230, "List of new articles follows"); err != nil {
		return err
	}
	output := bufio.NewWriter(s.conn)
	for {
		active := s.service.storage.Active()
		for _, arrival := range page {
			if !slices.ContainsFunc(arrival.Groups, selected) || active.Overwritten(arrival.Token) {
				continue
			}
			if _, err := output.WriteString(arrival.MessageID + "\r\n"); err != nil {
				return err
			}
		}
		if next == 0 {
			return finishReaderBlock(output)
		}
		if page, next, err = s.service.history.ArrivalsSince(ctx, since, next, newnewsPage); err != nil {
			return err
		}
	}
}
