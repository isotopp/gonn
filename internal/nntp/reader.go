package nntp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
)

const readerBrowseTimeout = 30 * time.Second

func (v readerView) visible(group string) bool {
	_, carried := v.catalogue.Lookup(group)
	return carried && v.policy.Match(group)
}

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

func (s *nntpSession) selectReaderGroup(ctx context.Context, view readerView, command, args string) error {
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
	if !view.visible(name) {
		return s.reply(411, "No such newsgroup")
	}
	stats, err := s.service.history.GroupSummary(ctx, name)
	if err != nil {
		return s.reply(403, "Group temporarily unavailable")
	}
	s.readerGroup, s.readerArticle = name, stats.First
	if err := s.reply(211, fmt.Sprintf("%d %d %d %s", stats.Count, stats.Low(), stats.High, name)); err != nil || !list {
		return err
	}
	numbers.last = min(numbers.last, stats.High)
	output := bufio.NewWriter(s.conn)
	if err := s.walkReaderNumbers(ctx, numbers, func(entry metadata.GroupArticle) error {
		_, err := fmt.Fprintf(output, "%d\r\n", entry.Number)
		return err
	}); err != nil {
		return err
	}
	return finishReaderBlock(output)
}

const overviewFormat = "Subject:\r\nFrom:\r\nDate:\r\nMessage-ID:\r\nReferences:\r\n:bytes\r\n:lines\r\n"

// listKeyword is one LIST keyword of the reader service (RFC 3977 §7.6).
// To add one, add a line to listKeywords: CAPABILITIES and HELP list it
// from there.
type listKeyword struct {
	keyword string
	usage   string // Arguments after the keyword, for HELP.
	run     func(s *nntpSession, ctx context.Context, view readerView, args string) error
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

func (s *nntpSession) listReaderGroups(ctx context.Context, view readerView, _, args string) error {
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

func (s *nntpSession) listOverviewFormat(_ context.Context, _ readerView, args string) error {
	if args != "" {
		return s.reply(501, "Unexpected overview format argument")
	}
	if err := s.reply(215, "Overview format follows"); err != nil {
		return err
	}
	_, err := io.WriteString(s.conn, overviewFormat+".\r\n")
	return err
}

// listNewsgroups answers LIST NEWSGROUPS (RFC 3977 §7.6.6): the name, a
// TAB and the description of each visible group that has one, with
// " (Moderated)" for a moderated group. Groups without a description are
// left out, as the section allows.
func (s *nntpSession) listNewsgroups(_ context.Context, view readerView, args string) error {
	wildmat, ok := parseReaderWildmat(args)
	if !ok {
		return s.reply(501, "Invalid wildmat")
	}
	if err := s.reply(215, "Group descriptions follow"); err != nil {
		return err
	}
	output := bufio.NewWriter(s.conn)
	for _, group := range view.catalogue.Entries() {
		description := group.NewsgroupsDescription()
		if description == "" || !wildmat.match(group.Name) || !view.policy.Match(group.Name) {
			continue
		}
		if _, err := fmt.Fprintf(output, "%s\t%s\r\n", group.Name, description); err != nil {
			return err
		}
	}
	return finishReaderBlock(output)
}

func (s *nntpSession) listActive(ctx context.Context, view readerView, args string) error {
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
func (s *nntpSession) writeActive(ctx context.Context, view readerView, include func(string) bool) error {
	output := bufio.NewWriter(s.conn)
	for _, group := range view.catalogue.Entries() {
		if !include(group.Name) || !view.policy.Match(group.Name) {
			continue
		}
		stats, err := s.service.history.GroupWatermarks(ctx, group.Name)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(output, "%s %d %d %s\r\n", group.Name, stats.High, stats.Low(), activeStatus(group)); err != nil {
			return err
		}
	}
	return finishReaderBlock(output)
}

// activeStatus is a group's status field in LIST ACTIVE (RFC 3977
// §7.6.3): y, or n for a moderated group, to which readers cannot post.
func activeStatus(group groups.Group) string {
	if group.Moderated {
		return "n"
	}
	return "y"
}

// listCounts answers LIST COUNTS (RFC 6048 §2.2): for each visible group
// the wildmat selects, the high and low water marks and the count that
// GROUP reports, and the status of LIST ACTIVE.
func (s *nntpSession) listCounts(ctx context.Context, view readerView, args string) error {
	wildmat, ok := parseReaderWildmat(args)
	if !ok {
		return s.reply(501, "Invalid wildmat")
	}
	if err := s.reply(215, "List of newsgroups follows"); err != nil {
		return err
	}
	output := bufio.NewWriter(s.conn)
	for _, group := range view.catalogue.Entries() {
		if !wildmat.match(group.Name) || !view.policy.Match(group.Name) {
			continue
		}
		stats, err := s.service.history.GroupSummary(ctx, group.Name)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(output, "%s %d %d %d %s\r\n", group.Name, stats.High, stats.Low(), stats.Count, activeStatus(group)); err != nil {
			return err
		}
	}
	return finishReaderBlock(output)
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

func (s *nntpSession) walkReaderNumbers(ctx context.Context, numbers readerRange, visit func(metadata.GroupArticle) error) error {
	const batch = 128
	for numbers.first <= numbers.last {
		page, err := s.service.history.GroupArticles(ctx, s.readerGroup, numbers.first, numbers.last, batch)
		if err != nil {
			return err
		}
		for _, entry := range page {
			if err := visit(entry); err != nil {
				return err
			}
		}
		if len(page) < batch || page[len(page)-1].Number >= numbers.last {
			return nil
		}
		numbers.first = page[len(page)-1].Number + 1
	}
	return nil
}

func finishReaderBlock(output *bufio.Writer) error {
	if _, err := output.WriteString(".\r\n"); err != nil {
		return err
	}
	return output.Flush()
}
