package nntp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/searchlimit"
)

const readerBrowseTimeout = 30 * time.Second

type readerRange struct {
	first int64
	last  int64
}

func parseReaderRange(value string) (readerRange, bool) {
	first, last, ranged := strings.Cut(value, "-")
	low, ok := parseReaderNumber(first)
	if !ok {
		return readerRange{}, false
	}
	switch {
	case !ranged:
		return readerRange{low, low}, true
	case last == "":
		return readerRange{low, math.MaxInt64}, true
	default:
		high, ok := parseReaderNumber(last)
		return readerRange{low, high}, ok
	}
}

func parseReaderNumber(value string) (int64, bool) {
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
	}
	number, err := strconv.ParseInt(value, 10, 64)
	return number, err == nil && number > 0
}

func (s *nntpSession) selectReaderGroup(ctx context.Context, view *reader.View, command, args string) error {
	list := command == "LISTGROUP"
	name, rest := nntpwire.SplitToken(strings.Trim(args, " \t"))
	rest = strings.Trim(rest, " \t")
	if !list && (name == "" || rest != "") || name != "" && !groups.ValidName(name) {
		return s.reply(501, "Invalid group arguments")
	}
	numbers := readerRange{1, math.MaxInt64}
	if rest != "" {
		var valid bool
		if numbers, valid = parseReaderRange(rest); !valid {
			return s.reply(501, "Invalid article range")
		}
	}
	if name == "" {
		name = s.readerGroup
		if name == "" {
			return s.reply(412, "No newsgroup selected")
		}
	}
	group, visible := view.Group(name)
	if !visible {
		return s.reply(411, "No such newsgroup")
	}
	stats, err := group.Summary(ctx)
	if err != nil {
		return s.reply(403, "Group temporarily unavailable")
	}
	selected := func() error {
		s.readerGroup, s.readerArticle = name, stats.First
		return s.reply(211, fmt.Sprintf("%d %d %d %s", stats.Count, stats.Low(), stats.High, name))
	}
	if !list {
		return selected()
	}
	numbers.last = min(numbers.last, stats.High)
	started, err := s.writeNumbers(ctx, group, numbers, stats.Count, selected)
	switch {
	case started || err == nil:
		return err
	case errors.Is(err, searchlimit.ErrTooMany):
		return s.tooManyLarge()
	default:
		return s.reply(403, "Group temporarily unavailable")
	}
}

const overviewFormat = "Subject:\r\nFrom:\r\nDate:\r\nMessage-ID:\r\nReferences:\r\n:bytes\r\n:lines\r\n"

// listKeyword is one LIST keyword of reader mode (RFC 3977 §7.6).
// To add one, add a line to listKeywords: CAPABILITIES and HELP list it
// from there.
type listKeyword struct {
	keyword string
	usage   string // Arguments after the keyword, for HELP.
	run     func(s *nntpSession, ctx context.Context, view *reader.View, args string) error
}

// listKeywords are the LIST keywords, in the order CAPABILITIES gives
// them. LIST without a keyword is LIST ACTIVE.
var listKeywords = []listKeyword{
	{"ACTIVE", " [wildmat]", (*nntpSession).listActive},
	{"ACTIVE.TIMES", " [wildmat]", (*nntpSession).listActiveTimes},
	{"COUNTS", " [wildmat]", (*nntpSession).listCounts},
	{"NEWSGROUPS", " [wildmat]", (*nntpSession).listNewsgroups},
	{"HEADERS", " [MSGID|RANGE]", (*nntpSession).listHeaders},
	{"OVERVIEW.FMT", "", (*nntpSession).listOverviewFormat},
	{"MODERATORS", "", (*nntpSession).listModerators},
	{"MOTD", "", (*nntpSession).listMotd},
}

// listCapability is the LIST line of CAPABILITIES.
func listCapability() string {
	line := "LIST"
	for _, keyword := range listKeywords {
		line += " " + keyword.keyword
	}
	return line
}

// listUsage is the LIST lines of HELP.
func listUsage() string {
	var lines []string
	for _, keyword := range listKeywords {
		lines = append(lines, "LIST "+keyword.keyword+keyword.usage)
	}
	return strings.Join(lines, "\n")
}

func (s *nntpSession) listReaderGroups(ctx context.Context, view *reader.View, _, args string) error {
	mode, rest := nntpwire.SplitToken(strings.Trim(args, " \t"))
	mode = strings.ToUpper(mode)
	if mode == "" {
		mode = "ACTIVE"
	}
	for _, keyword := range listKeywords {
		if keyword.keyword == mode {
			return keyword.run(s, ctx, view, strings.Trim(rest, " \t"))
		}
	}
	return s.reply(501, "Unknown LIST keyword")
}

func (s *nntpSession) listOverviewFormat(_ context.Context, _ *reader.View, args string) error {
	if args != "" {
		return s.reply(501, "Unexpected overview format argument")
	}
	if err := s.reply(215, "Overview format follows"); err != nil {
		return err
	}
	output := s.block()
	if _, err := output.WriteString(overviewFormat); err != nil {
		return err
	}
	return finishReaderBlock(output)
}

// listNewsgroups answers LIST NEWSGROUPS (RFC 3977 §7.6.6): the name, a
// TAB and the description of each visible group that has one, with
// " (Moderated)" for a moderated group. Groups without a description are
// left out, as the section allows.
func (s *nntpSession) listNewsgroups(_ context.Context, view *reader.View, args string) error {
	wildmat, ok := parseReaderWildmat(args)
	if !ok {
		return s.reply(501, "Invalid wildmat")
	}
	if err := s.reply(215, "Group descriptions follow"); err != nil {
		return err
	}
	output := s.block()
	for group := range view.Groups() {
		description := group.NewsgroupsDescription()
		if description == "" || !wildmat.match(group.Name) {
			continue
		}
		if _, err := fmt.Fprintf(output, "%s\t%s\r\n", group.Name, description); err != nil {
			return err
		}
	}
	return finishReaderBlock(output)
}

func (s *nntpSession) listActive(ctx context.Context, view *reader.View, args string) error {
	wildmat, ok := parseReaderWildmat(args)
	if !ok {
		return s.reply(501, "Invalid wildmat")
	}
	if err := s.reply(215, "List of newsgroups follows"); err != nil {
		return err
	}
	return s.writeActive(ctx, view, func(name string) bool { return wildmat.match(name) })
}

// writeActive writes the LIST ACTIVE lines (RFC 3977 §7.6.3) of the
// visible groups that include selects, and ends the block.
func (s *nntpSession) writeActive(ctx context.Context, view *reader.View, include func(string) bool) error {
	output := s.block()
	for group := range view.Groups() {
		if !include(group.Name) {
			continue
		}
		stats, err := group.Watermarks(ctx)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(output, "%s %d %d %s\r\n", group.Name, stats.High, stats.Low(), groupStatus(group)); err != nil {
			return err
		}
	}
	return finishReaderBlock(output)
}

// listCounts answers LIST COUNTS (RFC 6048 §2.2): for each visible group
// the wildmat selects, the high and low water marks and the count that
// GROUP reports, and the status of LIST ACTIVE.
func (s *nntpSession) listCounts(ctx context.Context, view *reader.View, args string) error {
	wildmat, ok := parseReaderWildmat(args)
	if !ok {
		return s.reply(501, "Invalid wildmat")
	}
	if err := s.reply(215, "List of newsgroups follows"); err != nil {
		return err
	}
	output := s.block()
	for group := range view.Groups() {
		if !wildmat.match(group.Name) {
			continue
		}
		stats, err := group.Summary(ctx)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(output, "%s %d %d %d %s\r\n", group.Name, stats.High, stats.Low(), stats.Count, groupStatus(group)); err != nil {
			return err
		}
	}
	return finishReaderBlock(output)
}

// groupStatus is a group's status field in LIST ACTIVE (RFC 3977 §7.6.3):
// y, m for a moderated group whose posts this site can forward, or n for
// any other moderated group, the control groups, junk and spam, to which
// readers cannot post.
func groupStatus(group reader.Group) string {
	switch group.Posting() {
	case reader.PostingOpen:
		return "y"
	case reader.PostingModerated:
		return "m"
	default:
		return "n"
	}
}

type readerWildmat []string

func parseReaderWildmat(value string) (readerWildmat, bool) {
	if value == "" {
		return nil, true
	}
	if !utf8.ValidString(value) || strings.ContainsAny(value, " \t[]\\") {
		return nil, false
	}
	patterns := strings.Split(value, ",")
	for i, pattern := range patterns {
		if i != 0 {
			pattern, _ = strings.CutPrefix(pattern, "!")
		}
		if pattern == "" || strings.ContainsRune(pattern, '!') {
			return nil, false
		}
	}
	return patterns, true
}

func (patterns readerWildmat) match(name string) bool {
	if len(patterns) == 0 {
		return true
	}
	for i := len(patterns) - 1; i >= 0; i-- {
		pattern, exclude := strings.CutPrefix(patterns[i], "!")
		if matched, _ := path.Match(pattern, name); matched {
			return !exclude
		}
	}
	return false
}

func finishReaderBlock(output *bufio.Writer) error {
	if _, err := output.WriteString(".\r\n"); err != nil {
		return err
	}
	return output.Flush()
}
