package nntp

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/reader"
)

// newgroups answers NEWGROUPS of RFC 3977 §7.3 with the visible groups
// created at or after the date and time, in LIST ACTIVE format. A group
// without a creation time is left out, as §7.3.2 allows. The date is
// read against admission's clock, which creation times are taken from:
// its zone is the server's local zone, and its year sets the century.
func (s *nntpSession) newgroups(ctx context.Context, view *reader.View, _, args string) error {
	since, ok := parseSince(args, s.service.admission.Now())
	if !ok {
		return s.reply(501, "Invalid date or time")
	}
	creations, err := s.service.controls.GroupCreations(ctx)
	if err != nil {
		return s.reply(403, "Group list temporarily unavailable")
	}
	created := make(map[string]time.Time, len(creations))
	for _, creation := range creations {
		created[creation.Name] = creation.Created
	}
	if err := s.reply(231, "List of new newsgroups follows"); err != nil {
		return err
	}
	return s.writeActive(ctx, view, func(name string) bool {
		at, found := created[name]
		return found && !at.Before(since)
	})
}

// parseSince parses the "date time [GMT]" of NEWGROUPS and NEWNEWS (RFC
// 3977 §7.3.2, §7.4.2): a date of 6 or 8 digits, a time of 6 digits, in
// UTC with GMT and in the zone of now without it. A two-digit year is in
// the century of now if it is not after now's year in that zone, else in
// the century before.
func parseSince(args string, now time.Time) (time.Time, bool) {
	date, rest := nntpwire.SplitToken(strings.Trim(args, " \t"))
	clock, rest := nntpwire.SplitToken(strings.Trim(rest, " \t"))
	zone, rest := nntpwire.SplitToken(strings.Trim(rest, " \t"))
	location := now.Location()
	switch {
	case strings.Trim(rest, " \t") != "":
		return time.Time{}, false
	case strings.EqualFold(zone, "GMT"):
		location = time.UTC
	case zone != "":
		return time.Time{}, false
	}
	if len(date) != 6 && len(date) != 8 || len(clock) != 6 || !allDigits(date) || !allDigits(clock) {
		return time.Time{}, false
	}
	year, _ := strconv.Atoi(date[:len(date)-4])
	if len(date) == 6 {
		current := now.In(location).Year()
		if year += current / 100 * 100; year > current {
			year -= 100
		}
	}
	month, _ := strconv.Atoi(date[len(date)-4 : len(date)-2])
	day, _ := strconv.Atoi(date[len(date)-2:])
	hour, _ := strconv.Atoi(clock[:2])
	minute, _ := strconv.Atoi(clock[2:4])
	second, _ := strconv.Atoi(clock[4:])
	daysInMonth := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	// Seconds may be 60, for a leap second: the time is then the first
	// of the next minute.
	if month < 1 || month > 12 || day < 1 || day > daysInMonth || hour > 23 || minute > 59 || second > 60 {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, location), true
}

func allDigits(value string) bool {
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

// listActiveTimes answers LIST ACTIVE.TIMES of RFC 3977 §7.6.4: name,
// creation time in seconds since 1970, and creator of the visible groups
// that match the wildmat.
func (s *nntpSession) listActiveTimes(ctx context.Context, view *reader.View, args string) error {
	wildmat, ok := parseReaderWildmat(args)
	if !ok {
		return s.reply(501, "Invalid wildmat")
	}
	creations, err := s.service.controls.GroupCreations(ctx)
	if err != nil {
		return s.reply(403, "Group list temporarily unavailable")
	}
	if err := s.reply(215, "Group creation times follow"); err != nil {
		return err
	}
	output := s.block()
	for _, creation := range creations {
		if !wildmat.match(creation.Name) {
			continue
		}
		if _, visible := view.Group(creation.Name); !visible {
			continue
		}
		if _, err := fmt.Fprintf(output, "%s %d %s\r\n", creation.Name, creation.Created.Unix(), activeTimesCreator(creation)); err != nil {
			return err
		}
	}
	return finishReaderBlock(output)
}

// activeTimesCreator is the creator field of a LIST ACTIVE.TIMES line,
// which must not hold spaces: the address of a newgroup's sender, or
// operator and gonn as stored. Anything else loses its white space and
// control characters.
func activeTimesCreator(creation metadata.GroupCreation) string {
	creator := creation.Creator
	if list, err := articletext.ParseRawAddresses(creator); err == nil && len(list) == 1 {
		creator = list[0].Address
	}
	creator = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return -1
		}
		return r
	}, creator)
	if creator == "" {
		return metadata.CreatorGonn
	}
	return creator
}
