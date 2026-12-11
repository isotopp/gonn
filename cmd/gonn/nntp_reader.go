package main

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

type readerView struct {
	policy       groups.Policy
	catalogue    groups.Catalogue
	pathIdentity string
}

func (s *controlServer) readerView(identity readerIdentity) (readerView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	policy, ok := s.readerAccessLocked(identity)
	return readerView{policy: policy, catalogue: s.admission.Groups(), pathIdentity: s.cfg.PathIdentity}, ok
}

func (v readerView) visible(group string) bool {
	_, carried := v.catalogue.Lookup(group)
	return carried && v.policy.Match(group)
}

func (s *nntpSession) readerCommand(command, args string) (bool, error) {
	if command == "MODE" {
		if strings.EqualFold(strings.Trim(args, " \t"), "READER") {
			if _, ok := s.service.control.readerAccess(s.readerIdentity); ok {
				return false, s.reply(200, "Reader mode, posting permitted")
			}
			return false, s.reply(201, "Reader mode, posting prohibited")
		}
		return false, s.reply(501, "Expected MODE READER")
	}
	switch command {
	case "ARTICLE", "BODY", "GROUP", "HDR", "HEAD", "LAST", "LIST", "LISTGROUP",
		"NEWGROUPS", "NEWNEWS", "NEXT", "OVER", "POST", "STAT", "XOVER":
	default:
		return command == "TAKETHIS", s.reply(500, "Command unavailable")
	}
	view, ok := s.service.control.readerView(s.readerIdentity)
	if !ok {
		return s.authenticated(), s.reply(480, "Authentication required")
	}
	if command == "POST" {
		return false, s.readerPost(args)
	}
	if !view.visible(s.readerGroup) {
		s.readerGroup, s.readerArticle = "", 0
	}

	deadline := time.Now().Add(readerBrowseTimeout)
	ctx, cancel := context.WithDeadline(s.ctx, deadline)
	defer cancel()
	if err := s.conn.SetWriteDeadline(deadline); err != nil {
		return true, err
	}
	switch command {
	case "GROUP", "LISTGROUP":
		return false, s.selectReaderGroup(ctx, view, command == "LISTGROUP", args)
	case "LIST":
		return false, s.listReaderGroups(ctx, view, args)
	case "OVER", "XOVER":
		return false, s.readerOverview(ctx, args)
	case "ARTICLE", "HEAD", "BODY", "STAT":
		return false, s.retrieveReaderArticle(ctx, view, command, args)
	default:
		return false, s.reply(500, "Command unavailable")
	}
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

func (s *nntpSession) selectReaderGroup(ctx context.Context, view readerView, list bool, args string) error {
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
	stats, err := s.service.control.history.GroupSummary(ctx, name)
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

func (s *nntpSession) listReaderGroups(ctx context.Context, view readerView, args string) error {
	mode, wildcard := nntpwire.SplitToken(strings.Trim(args, " \t"))
	mode = strings.ToUpper(mode)
	wildcard = strings.Trim(wildcard, " \t")
	switch mode {
	case "OVERVIEW.FMT":
		if wildcard != "" {
			return s.reply(501, "Unexpected overview format argument")
		}
		if err := s.reply(215, "Overview format follows"); err != nil {
			return err
		}
		_, err := io.WriteString(s.conn, overviewFormat+".\r\n")
		return err
	case "", "ACTIVE", "NEWSGROUPS":
	default:
		return s.reply(501, "Unknown LIST keyword")
	}
	wildmat, ok := parseReaderWildmat(wildcard)
	if !ok {
		return s.reply(501, "Invalid wildmat")
	}
	// The carried catalogue has no description field.
	if mode == "NEWSGROUPS" {
		if err := s.reply(215, "Group descriptions follow"); err != nil {
			return err
		}
		_, err := io.WriteString(s.conn, ".\r\n")
		return err
	}

	if err := s.reply(215, "List of newsgroups follows"); err != nil {
		return err
	}
	output := bufio.NewWriter(s.conn)
	for _, group := range view.catalogue.Entries() {
		if !wildmat.match(group.Name) || !view.policy.Match(group.Name) {
			continue
		}
		stats, err := s.service.control.history.GroupWatermarks(ctx, group.Name)
		if err != nil {
			return err
		}
		posting := "y"
		if group.Moderated {
			posting = "n"
		}
		if _, err := fmt.Fprintf(output, "%s %d %d %s\r\n", group.Name, stats.High, stats.Low(), posting); err != nil {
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
		page, err := s.service.control.history.GroupArticles(ctx, s.readerGroup, numbers.first, numbers.last, batch)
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
