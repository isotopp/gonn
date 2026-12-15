package nntp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math"
	"net/textproto"
	"slices"
	"strconv"
	"strings"

	"gonn/internal/article"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
)

// retrieveArticle answers ARTICLE, HEAD, BODY and STAT of RFC 3977 §6.2
// over the groups of the view. On transit the session has no group, so
// only the Message-ID form finds an article.
func (s *nntpSession) retrieveArticle(ctx context.Context, view readerView, command, args string) error {
	args = strings.Trim(args, " \t")
	history := s.service.history
	id := args
	byID := nntpwire.ValidMessageID(args)
	var number int64
	unavailableCode, unavailableText := 430, "No article with that Message-ID"
	if !byID {
		var valid bool
		if number, valid = parseReaderNumber(args); args != "" && !valid {
			return s.reply(501, "Expected an article number or Message-ID")
		}
		if s.readerGroup == "" {
			return s.reply(412, "No newsgroup selected")
		}
		unavailableCode, unavailableText = 423, "No article with that number"
		if args == "" {
			number = s.readerArticle
			unavailableCode, unavailableText = 420, "Current article number is invalid"
			if number == 0 {
				return s.reply(unavailableCode, unavailableText)
			}
		}
		indexed, err := history.GroupArticles(ctx, s.readerGroup, number, number, 1)
		if err != nil {
			return s.reply(403, "Article temporarily unavailable")
		}
		if len(indexed) == 0 {
			return s.reply(unavailableCode, unavailableText)
		}
		id = indexed[0].MessageID
	}

	indexedArticle, err := history.IndexedArticle(ctx, id)
	if err != nil {
		return s.reply(403, "Article temporarily unavailable")
	}
	visible := slices.DeleteFunc(indexedArticle.Memberships, func(m metadata.GroupMembership) bool {
		return !view.visible(m.Group)
	})
	if len(visible) == 0 || !byID && !slices.Contains(visible, metadata.GroupMembership{Group: s.readerGroup, Number: number}) {
		return s.reply(unavailableCode, unavailableText)
	}
	raw, err := s.service.storage.ReadArticle(indexedArticle.Token)
	if err != nil {
		return s.reply(403, "Article temporarily unavailable")
	}
	if raw == nil {
		return s.reply(unavailableCode, unavailableText)
	}
	headers, body, ok := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !ok {
		return s.reply(403, "Article temporarily unavailable")
	}
	if !byID && args != "" {
		s.readerArticle = number
	}
	result := fmt.Sprintf("%d %s", number, id)
	switch command {
	case "STAT":
		return s.reply(223, result+" Article exists")
	case "BODY":
		return s.replyReaderArticleBlock(222, result+" Body follows", body)
	case "HEAD":
		return s.replyReaderArticleBlock(221, result+" Headers follow", readerArticleHeaders(headers, view.pathIdentity, visible))
	default: // ARTICLE
		return s.replyReaderArticleBlock(220, result+" Article follows", readerArticleHeaders(headers, view.pathIdentity, visible), []byte("\r\n"), body)
	}
}

func (s *nntpSession) replyReaderArticleBlock(code int, result string, first []byte, rest ...[]byte) error {
	if err := s.reply(code, result); err != nil {
		return err
	}
	output := bufio.NewWriter(s.conn)
	if len(first) == 0 && len(rest) == 0 {
		return finishReaderBlock(output)
	}
	dot := textproto.NewWriter(output).DotWriter()
	if _, err := dot.Write(first); err != nil {
		return err
	}
	for _, part := range rest {
		if _, err := dot.Write(part); err != nil {
			return err
		}
	}
	return dot.Close()
}

// readerArticleHeaders preserves encoded header lines, replacing the remote
// Xref and its continuations with group numbers from the reader's view.
func readerArticleHeaders(headers []byte, pathIdentity string, visible []metadata.GroupMembership) []byte {
	crlf := []byte("\r\n")
	result := make([]byte, 0, len(headers)+len(pathIdentity))
	skip := false
	for line := range bytes.SplitSeq(headers, crlf) {
		kind, _ := article.EncodedHeader(line)
		if kind != article.HeaderContinuation {
			skip = kind == article.HeaderXref
		}
		if !skip {
			result = append(result, line...)
			result = append(result, crlf...)
		}
	}

	result = append(result, "Xref: "...)
	result = append(result, pathIdentity...)
	column := len("Xref: ") + len(pathIdentity)
	for _, membership := range visible {
		number := strconv.FormatInt(membership.Number, 10)
		width := len(membership.Group) + 1 + len(number)
		if column+1+width > 78 {
			result = append(result, crlf...)
			column = 0
		}
		result = append(result, ' ')
		result = append(result, membership.Group...)
		result = append(result, ':')
		result = append(result, number...)
		column += 1 + width
	}
	return append(result, crlf...)
}

// date answers DATE of RFC 3977 §7.1 with the time of admission's clock,
// the one arrival times are taken from, in UTC.
func (s *nntpSession) date(_, args string) (bool, error) {
	if strings.Trim(args, " \t") != "" {
		return false, s.reply(501, "DATE takes no arguments")
	}
	return false, s.reply(111, s.service.admission.Now().UTC().Format("20060102150405"))
}

// moveArticle answers NEXT and LAST of RFC 3977 §6.1.3 and §6.1.4: the
// current article moves to the next higher or lower existing article of
// the selected group. A current article withdrawn since it was selected
// is still the place to move from. On an error the group and the current
// article do not change.
func (s *nntpSession) moveArticle(ctx context.Context, _ readerView, command, args string) error {
	if strings.Trim(args, " \t") != "" {
		return s.reply(501, command+" takes no arguments")
	}
	if s.readerGroup == "" {
		return s.reply(412, "No newsgroup selected")
	}
	if s.readerArticle == 0 {
		return s.reply(420, "Current article number is invalid")
	}
	var found metadata.GroupArticle
	var ok bool
	var err error
	if command == "NEXT" {
		var page []metadata.GroupArticle
		page, err = s.service.history.GroupArticles(ctx, s.readerGroup, s.readerArticle+1, math.MaxInt64, 1)
		if ok = len(page) != 0; ok {
			found = page[0]
		}
	} else {
		found, ok, err = s.service.history.PreviousGroupArticle(ctx, s.readerGroup, s.readerArticle)
	}
	switch {
	case err != nil:
		return s.reply(403, "Article temporarily unavailable")
	case !ok && command == "NEXT":
		return s.reply(421, "No next article in this group")
	case !ok:
		return s.reply(422, "No previous article in this group")
	}
	s.readerArticle = found.Number
	return s.reply(223, fmt.Sprintf("%d %s Article found", found.Number, found.MessageID))
}
